package duplicates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

var imageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".bmp":  true,
	".gif":  true,
}

// SimilarPhoto represents one image inside a perceptual-similarity cluster.
type SimilarPhoto struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	Dir           string `json:"dir"`
	Size          int64  `json:"size"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	ModTime       string `json:"modTime"`
	SimilarityPct int    `json:"similarityPct"`
	BestQuality   bool   `json:"bestQuality"`
}

// SimilarGroup clusters 2+ visually similar photos.
type SimilarGroup struct {
	ID            string         `json:"id"`
	Photos        []SimilarPhoto `json:"photos"`
	WastedBytes   int64          `json:"wastedBytes"`
	AvgSimilarity int            `json:"avgSimilarity"`
}

// SimilarScanResult summarizes a perceptual dHash photo scan.
type SimilarScanResult struct {
	Groups           []SimilarGroup `json:"groups"`
	TotalGroups      int            `json:"totalGroups"`
	TotalWastedBytes int64          `json:"totalWastedBytes"`
	ScannedImages    int64          `json:"scannedImages"`
	SkippedCloud     int64          `json:"skippedCloud"`
	DurationMs       int64          `json:"durationMs"`
}

// ComputeDHash decodes an image and calculates its 64-bit difference hash (9x8 luminance grid).
func ComputeDHash(path string) (hash uint64, width, height int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return 0, 0, 0, err
	}
	b := img.Bounds()
	width = b.Dx()
	height = b.Dy()
	if width < 2 || height < 2 {
		return 0, width, height, errors.New("görsel çok küçük")
	}

	const gw, gh = 9, 8
	var grid [gh][gw]float64
	for y := 0; y < gh; y++ {
		sy0 := b.Min.Y + (y*height)/gh
		sy1 := b.Min.Y + ((y+1)*height)/gh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < gw; x++ {
			sx0 := b.Min.X + (x*width)/gw
			sx1 := b.Min.X + ((x+1)*width)/gw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			// Stride samples inside the cell so large photos stay very fast
			stepX := max(1, (sx1-sx0)/6)
			stepY := max(1, (sy1-sy0)/6)
			var sum float64
			var cnt int
			for py := sy0; py < sy1; py += stepY {
				for px := sx0; px < sx1; px += stepX {
					r, g, bl, _ := img.At(px, py).RGBA()
					// BT.601 luminance in [0..65535]
					lum := 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)
					sum += lum
					cnt++
				}
			}
			if cnt > 0 {
				grid[y][x] = sum / float64(cnt)
			}
		}
	}

	var bit uint
	for y := 0; y < gh; y++ {
		for x := 0; x < gw-1; x++ {
			if grid[y][x] > grid[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash, width, height, nil
}

type imgItem struct {
	path    string
	name    string
	size    int64
	modTime time.Time
	width   int
	height  int
	hash    uint64
}

// ScanSimilar finds visually similar photos using perceptual dHash + union-find clustering.
func ScanSimilar(
	ctx context.Context,
	roots []string,
	maxDistance int,
	cfg config.Config,
	progressFn func(pct int, msg string),
) (*SimilarScanResult, error) {
	start := time.Now()
	if maxDistance < 1 {
		maxDistance = 6
	}
	if maxDistance > 14 {
		maxDistance = 14
	}

	if progressFn != nil {
		progressFn(5, "Görsel dosyalar listeleniyor...")
	}

	type cand struct {
		path    string
		name    string
		size    int64
		modTime time.Time
	}
	var cands []cand
	seen := make(map[string]bool)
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
			if !imageExts[strings.ToLower(filepath.Ext(d.Name()))] {
				return nil
			}
			if safety.IsExcluded(p, cfg.Exclusions) || safety.IsReparsePoint(p) {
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
			if sz < 4*1024 || sz > 50*1024*1024 {
				return nil
			}
			norm := safety.NormalizePath(p)
			if seen[norm] {
				return nil
			}
			seen[norm] = true
			cands = append(cands, cand{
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
	if len(cands) < 2 {
		return &SimilarScanResult{
			Groups:        []SimilarGroup{},
			ScannedImages: int64(len(cands)),
			SkippedCloud:  skippedCloud,
			DurationMs:    time.Since(start).Milliseconds(),
		}, nil
	}

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}

	if progressFn != nil {
		progressFn(15, fmt.Sprintf("Algısal özet hesaplanıyor (%d görsel)...", len(cands)))
	}

	items := runWorkers(ctx, cands, workers, func(c cand) (imgItem, bool) {
		h, w, ht, err := ComputeDHash(c.path)
		if err != nil {
			return imgItem{}, false
		}
		return imgItem{
			path:    c.path,
			name:    c.name,
			size:    c.size,
			modTime: c.modTime,
			width:   w,
			height:  ht,
			hash:    h,
		}, true
	}, func(done, total int) {
		if progressFn != nil && total > 0 {
			progressFn(15+done*70/total, fmt.Sprintf("Görseller analiz ediliyor (%d/%d)...", done, total))
		}
	})

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if progressFn != nil {
		progressFn(90, "Benzer görseller gruplandırılıyor...")
	}

	n := len(items)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	for i := 0; i < n; i++ {
		if i&255 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for j := i + 1; j < n; j++ {
			dist := bits.OnesCount64(items[i].hash ^ items[j].hash)
			if dist <= maxDistance {
				union(i, j)
			}
		}
	}

	clusters := make(map[int][]imgItem)
	for i := 0; i < n; i++ {
		r := find(i)
		clusters[r] = append(clusters[r], items[i])
	}

	var groups []SimilarGroup
	var totalWasted int64
	gIdx := 0
	for _, list := range clusters {
		if len(list) < 2 {
			continue
		}
		// Highest pixel resolution first, then largest file size
		sort.Slice(list, func(i, j int) bool {
			pi := list[i].width * list[i].height
			pj := list[j].width * list[j].height
			if pi != pj {
				return pi > pj
			}
			return list[i].size > list[j].size
		})
		anchorHash := list[0].hash
		var wasted int64
		simSum := 0
		photos := make([]SimilarPhoto, 0, len(list))
		for i, it := range list {
			dist := bits.OnesCount64(anchorHash ^ it.hash)
			simPct := int(float64(64-dist) / 64.0 * 100.0)
			if simPct < 0 {
				simPct = 0
			}
			if i > 0 {
				wasted += it.size
				simSum += simPct
			}
			photos = append(photos, SimilarPhoto{
				Path:          it.path,
				Name:          it.name,
				Dir:           filepath.Dir(it.path),
				Size:          it.size,
				Width:         it.width,
				Height:        it.height,
				ModTime:       it.modTime.Format(time.RFC3339),
				SimilarityPct: simPct,
				BestQuality:   i == 0,
			})
		}
		avgSim := simSum / (len(list) - 1)
		totalWasted += wasted
		gIdx++
		groups = append(groups, SimilarGroup{
			ID:            fmt.Sprintf("sim_%d", gIdx),
			Photos:        photos,
			WastedBytes:   wasted,
			AvgSimilarity: avgSim,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].WastedBytes > groups[j].WastedBytes
	})
	if groups == nil {
		groups = []SimilarGroup{}
	}

	return &SimilarScanResult{
		Groups:           groups,
		TotalGroups:      len(groups),
		TotalWastedBytes: totalWasted,
		ScannedImages:    int64(len(items)),
		SkippedCloud:     skippedCloud,
		DurationMs:       time.Since(start).Milliseconds(),
	}, nil
}

// DeleteSimilar removes selected similar photos while enforcing the keep-at-least-one-photo safeguard.
func DeleteSimilar(groups []SimilarGroup, paths []string, mode string, shredPasses int, cfg config.Config, appDir, dataDir string) (*cleaner.CleanResult, error) {
	selected := make(map[string]bool, len(paths))
	for _, p := range paths {
		selected[safety.NormalizePath(p)] = true
	}
	if len(selected) == 0 {
		return nil, errors.New("silinecek görsel seçilmedi")
	}

	for _, g := range groups {
		inGroupSelected := 0
		for _, p := range g.Photos {
			if selected[safety.NormalizePath(p.Path)] {
				inGroupSelected++
			}
		}
		if inGroupSelected > 0 && inGroupSelected >= len(g.Photos) {
			return nil, fmt.Errorf("güvenlik kuralı: %q grubundaki tüm fotoğraflar seçilemez, en az 1 görsel korunmalıdır", g.Photos[0].Name)
		}
	}

	return cleaner.DeleteUserPaths(paths, mode, shredPasses, cfg, appDir, dataDir)
}

// RenderThumbnailJPEG decodes an image and renders a compact JPEG thumbnail in memory.
func RenderThumbnailJPEG(path string, maxDim int) ([]byte, error) {
	if maxDim < 32 {
		maxDim = 180
	}
	if maxDim > 480 {
		maxDim = 480
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New("geçersiz görsel boyutu")
	}
	dw, dh := sw, sh
	if sw > sh {
		if sw > maxDim {
			dw = maxDim
			dh = max(1, (sh*maxDim)/sw)
		}
	} else {
		if sh > maxDim {
			dh = maxDim
			dw = max(1, (sw*maxDim)/sh)
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + (y*sh)/dh
		for x := 0; x < dw; x++ {
			sx := b.Min.X + (x*sw)/dw
			dst.Set(x, y, color.RGBAModel.Convert(src.At(sx, sy)))
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 78}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
