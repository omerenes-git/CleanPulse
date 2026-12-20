package duplicates

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"

	"github.com/zeebo/blake3"
)

const partialSampleSize = 4096

// DuplicateFile represents one file inside a duplicate group.
type DuplicateFile struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	ModTime string `json:"modTime"`
}

// DuplicateGroup represents 2+ identical files sharing the same SHA-256 hash and size.
type DuplicateGroup struct {
	ID          string          `json:"id"`
	Hash        string          `json:"hash"`
	Size        int64           `json:"size"`
	WastedBytes int64           `json:"wastedBytes"`
	Files       []DuplicateFile `json:"files"`
}

// ScanResult summarizes the 3-stage duplicate detection run.
type ScanResult struct {
	Groups           []DuplicateGroup `json:"groups"`
	TotalWastedBytes int64            `json:"totalWastedBytes"`
	TotalGroups      int              `json:"totalGroups"`
	ScannedFiles     int64            `json:"scannedFiles"`
	SkippedCloud     int64            `json:"skippedCloud"`
	DurationMs       int64            `json:"durationMs"`
}

type fileCand struct {
	path    string
	name    string
	size    int64
	modTime time.Time
}

// Scan runs the 3-stage duplicate pipeline: size -> partial SHA-256 -> full SHA-256.
func Scan(
	ctx context.Context,
	roots []string,
	minSizeBytes int64,
	exts []string,
	cfg config.Config,
	progressFn func(pct int, msg string),
) (*ScanResult, error) {
	start := time.Now()
	if minSizeBytes < 1 {
		minSizeBytes = 1024 // default 1 KB minimum to skip empty/tiny markers
	}
	extSet := make(map[string]bool)
	for _, e := range exts {
		e = strings.TrimSpace(strings.ToLower(e))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		extSet[e] = true
	}

	// Stage 1: Walk & group by exact file size
	if progressFn != nil {
		progressFn(5, "Dosya boyutları taranıyor...")
	}

	bySize := make(map[int64][]fileCand)
	seenPaths := make(map[string]bool)
	var scannedFiles int64
	var skippedCloud int64

	for _, root := range roots {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		cleanRoot := filepath.Clean(root)
		_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != cleanRoot && safety.IsReparsePoint(p) {
					return filepath.SkipDir
				}
				if safety.IsExcluded(p, cfg.Exclusions) {
					return filepath.SkipDir
				}
				return nil
			}
			if safety.IsExcluded(p, cfg.Exclusions) {
				return nil
			}
			if len(extSet) > 0 && !extSet[strings.ToLower(filepath.Ext(d.Name()))] {
				return nil
			}
			if safety.IsReparsePoint(p) {
				return nil
			}
			if safety.IsCloudPlaceholder(p) {
				skippedCloud++
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			sz := info.Size()
			if sz < minSizeBytes {
				return nil
			}
			norm := safety.NormalizePath(p)
			if seenPaths[norm] {
				return nil
			}
			seenPaths[norm] = true
			scannedFiles++
			bySize[sz] = append(bySize[sz], fileCand{
				path:    p,
				name:    d.Name(),
				size:    sz,
				modTime: info.ModTime(),
			})
			return nil
		})
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	var sameSizeCands []fileCand
	for _, list := range bySize {
		if len(list) >= 2 {
			sameSizeCands = append(sameSizeCands, list...)
		}
	}

	if len(sameSizeCands) == 0 {
		return &ScanResult{
			Groups:       []DuplicateGroup{},
			ScannedFiles: scannedFiles,
			SkippedCloud: skippedCloud,
			DurationMs:   time.Since(start).Milliseconds(),
		}, nil
	}

	// Stage 2: Partial SHA-256 (first 4KB + last 4KB)
	if progressFn != nil {
		progressFn(30, fmt.Sprintf("Hızlı özet hesaplanıyor (%d aday)...", len(sameSizeCands)))
	}

	type partialItem struct {
		cand fileCand
		key  string
	}
	partialRes := runWorkers(ctx, sameSizeCands, 4, func(c fileCand) (partialItem, bool) {
		h, err := hashPartial(c.path, c.size)
		if err != nil {
			return partialItem{}, false
		}
		return partialItem{cand: c, key: fmt.Sprintf("%d:%s", c.size, h)}, true
	}, func(done, total int) {
		if progressFn != nil && total > 0 {
			progressFn(30+done*30/total, "Ön karşılaştırma yapılıyor...")
		}
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	byPartial := make(map[string][]fileCand)
	for _, item := range partialRes {
		byPartial[item.key] = append(byPartial[item.key], item.cand)
	}

	var fullCands []fileCand
	for _, list := range byPartial {
		if len(list) >= 2 {
			fullCands = append(fullCands, list...)
		}
	}

	if len(fullCands) == 0 {
		return &ScanResult{
			Groups:       []DuplicateGroup{},
			ScannedFiles: scannedFiles,
			SkippedCloud: skippedCloud,
			DurationMs:   time.Since(start).Milliseconds(),
		}, nil
	}

	// Stage 3: Full streamed SHA-256
	if progressFn != nil {
		progressFn(65, fmt.Sprintf("Tam SHA-256 doğrulaması (%d dosya)...", len(fullCands)))
	}

	type fullItem struct {
		cand fileCand
		hash string
	}
	fullRes := runWorkers(ctx, fullCands, 4, func(c fileCand) (fullItem, bool) {
		h, err := hashFull(ctx, c.path)
		if err != nil {
			return fullItem{}, false
		}
		return fullItem{cand: c, hash: h}, true
	}, func(done, total int) {
		if progressFn != nil && total > 0 {
			progressFn(65+done*34/total, "Tam dosya doğrulaması...")
		}
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	byFull := make(map[string][]fileCand)
	for _, item := range fullRes {
		k := fmt.Sprintf("%d:%s", item.cand.size, item.hash)
		byFull[k] = append(byFull[k], item.cand)
	}

	var groups []DuplicateGroup
	var totalWasted int64
	idx := 0
	for k, list := range byFull {
		if len(list) < 2 {
			continue
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i].modTime.Before(list[j].modTime)
		})
		parts := strings.SplitN(k, ":", 2)
		hashStr := parts[1]
		sz := list[0].size
		wasted := sz * int64(len(list)-1)
		totalWasted += wasted

		files := make([]DuplicateFile, 0, len(list))
		for _, c := range list {
			files = append(files, DuplicateFile{
				Path:    c.path,
				Name:    c.name,
				Dir:     filepath.Dir(c.path),
				ModTime: c.modTime.Format(time.RFC3339),
			})
		}
		idx++
		groups = append(groups, DuplicateGroup{
			ID:          fmt.Sprintf("dup_%d", idx),
			Hash:        hashStr,
			Size:        sz,
			WastedBytes: wasted,
			Files:       files,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].WastedBytes > groups[j].WastedBytes
	})
	if groups == nil {
		groups = []DuplicateGroup{}
	}

	return &ScanResult{
		Groups:           groups,
		TotalWastedBytes: totalWasted,
		TotalGroups:      len(groups),
		ScannedFiles:     scannedFiles,
		SkippedCloud:     skippedCloud,
		DurationMs:       time.Since(start).Milliseconds(),
	}, nil
}

// Delete removes selected duplicate paths while enforcing the keep-at-least-one-copy safeguard.
func Delete(groups []DuplicateGroup, paths []string, mode string, shredPasses int, cfg config.Config, appDir, dataDir string) (*cleaner.CleanResult, error) {
	selected := make(map[string]bool, len(paths))
	for _, p := range paths {
		selected[safety.NormalizePath(p)] = true
	}
	if len(selected) == 0 {
		return nil, errors.New("silinecek dosya seçilmedi")
	}

	// Enforce keep-at-least-1 copy per group
	for _, g := range groups {
		inGroupSelected := 0
		for _, f := range g.Files {
			if selected[safety.NormalizePath(f.Path)] {
				inGroupSelected++
			}
		}
		if inGroupSelected > 0 && inGroupSelected >= len(g.Files) {
			return nil, fmt.Errorf("güvenlik kuralı: %q grubundaki tüm kopyalar seçilemez, en az 1 kopya korunmalıdır", g.Files[0].Name)
		}
	}

	return cleaner.DeleteUserPaths(paths, mode, shredPasses, cfg, appDir, dataDir)
}

func hashPartial(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := blake3.New()
	buf := make([]byte, partialSampleSize)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	h.Write(buf[:n])

	if size > partialSampleSize*2 {
		if _, err := f.Seek(-partialSampleSize, io.SeekEnd); err == nil {
			n2, err := io.ReadFull(f, buf)
			if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
				h.Write(buf[:n2])
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFull(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := blake3.New()
	buf := make([]byte, 256*1024)
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func runWorkers[In any, Out any](
	ctx context.Context,
	items []In,
	workers int,
	fn func(In) (Out, bool),
	onProgress func(done, total int),
) []Out {
	jobs := make(chan In, len(items))
	for _, it := range items {
		jobs <- it
	}
	close(jobs)

	var mu sync.Mutex
	results := make([]Out, 0, len(items))
	var done atomic.Int64
	var lastEmit atomic.Int64
	total := len(items)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if ctx.Err() != nil {
					return
				}
				if out, ok := fn(it); ok {
					mu.Lock()
					results = append(results, out)
					mu.Unlock()
				}
				d := int(done.Add(1))
				if onProgress != nil {
					nowMs := time.Now().UnixMilli()
					prev := lastEmit.Load()
					if nowMs-prev > 140 && lastEmit.CompareAndSwap(prev, nowMs) {
						onProgress(d, total)
					}
				}
			}
		}()
	}
	wg.Wait()
	return results
}
