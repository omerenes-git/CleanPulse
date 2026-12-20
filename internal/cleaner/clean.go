package cleaner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"
)

// CleanResult summarizes a completed cleaning run.
type CleanResult struct {
	FilesRemoved int      `json:"filesRemoved"`
	BytesFreed   int64    `json:"bytesFreed"`
	ItemsSkipped int      `json:"itemsSkipped"`
	SkippedPaths []string `json:"skippedPaths"`
	DurationMs   int64    `json:"durationMs"`
	Mode         string   `json:"mode"`
}

// Clean deletes matched files for the requested ruleIDs using the configured deleteMode ("recycle", "permanent", "shred").
func (e *Engine) Clean(
	ctx context.Context,
	ruleIDs []string,
	deleteMode string,
	shredPasses int,
	cfg config.Config,
	progressFn func(pct int, msg string),
) (*CleanResult, error) {
	start := time.Now()
	if deleteMode == "" {
		deleteMode = cfg.DeleteMode
	}
	if deleteMode == "" {
		deleteMode = "recycle"
	}
	if shredPasses != 3 {
		shredPasses = 1
	}

	e.mu.RLock()
	rules := append([]Rule(nil), e.lastRules...)
	matched := make(map[string][]ScannedFile, len(e.matchedByID))
	for k, v := range e.matchedByID {
		matched[k] = append([]ScannedFile(nil), v...)
	}
	e.mu.RUnlock()

	// If no cached scan exists (e.g., --auto-clean headless), perform a fresh scan first.
	if len(rules) == 0 {
		if _, err := e.Scan(ctx, cfg, nil); err != nil {
			return nil, err
		}
		e.mu.RLock()
		rules = append([]Rule(nil), e.lastRules...)
		for k, v := range e.matchedByID {
			matched[k] = append([]ScannedFile(nil), v...)
		}
		e.mu.RUnlock()
	}

	ruleByID := make(map[string]Rule, len(rules))
	for _, r := range rules {
		ruleByID[r.ID] = r
	}

	res := &CleanResult{
		Mode:         deleteMode,
		SkippedPaths: []string{},
	}

	var totalWork int
	for _, id := range ruleIDs {
		if r, ok := ruleByID[id]; ok {
			if r.Special == "recycle_bin" {
				totalWork++
			} else {
				totalWork += len(matched[id])
			}
		}
	}
	processed := 0
	lastEmit := time.Now()

	for _, id := range ruleIDs {
		if ctx.Err() != nil {
			break
		}
		r, ok := ruleByID[id]
		if !ok {
			continue
		}
		if r.Special == "recycle_bin" {
			rbBytes, rbItems, _ := winapi.QueryRecycleBin()
			if rbItems > 0 {
				if err := winapi.EmptyRecycleBin(); err != nil {
					res.ItemsSkipped++
					if len(res.SkippedPaths) < 50 {
						res.SkippedPaths = append(res.SkippedPaths, "Geri Dönüşüm Kutusu: "+err.Error())
					}
				} else {
					res.FilesRemoved += int(rbItems)
					res.BytesFreed += rbBytes
				}
			}
			processed++
			if progressFn != nil && totalWork > 0 {
				progressFn(processed*100/totalWork, r.Name)
			}
			continue
		}

		files := matched[id]
		exclusions := cfg.Exclusions
		if len(r.ExcludePatterns) > 0 {
			exclusions = make([]string, 0, len(cfg.Exclusions)+len(r.ExcludePatterns))
			exclusions = append(exclusions, cfg.Exclusions...)
			exclusions = append(exclusions, r.ExcludePatterns...)
		}
		touchedDirs := make(map[string]bool)
		for _, f := range files {
			if ctx.Err() != nil {
				break
			}
			if err := safety.CanDeleteRulePath(f.Path, r.AllowedRoots, exclusions, e.appDir, e.dataDir); err != nil {
				res.ItemsSkipped++
				continue
			}
			if err := DeleteSingleFile(f.Path, deleteMode, shredPasses); err != nil {
				res.ItemsSkipped++
				if len(res.SkippedPaths) < 50 {
					res.SkippedPaths = append(res.SkippedPaths, fmt.Sprintf("%s (%v)", filepath.Base(f.Path), err))
				}
			} else {
				res.FilesRemoved++
				res.BytesFreed += f.Size
				touchedDirs[filepath.Dir(f.Path)] = true
			}
			processed++
			if progressFn != nil && totalWork > 0 && time.Since(lastEmit) > 120*time.Millisecond {
				lastEmit = time.Now()
				progressFn(processed*100/totalWork, r.Name)
			}
		}

		// Prune empty subdirectories inside AllowedRoots (never the AllowedRoot itself)
		for dir := range touchedDirs {
			pruneEmptyParents(dir, r.AllowedRoots)
		}
	}

	// Clear cleaned rules from cache
	e.mu.Lock()
	for _, id := range ruleIDs {
		delete(e.matchedByID, id)
	}
	e.mu.Unlock()

	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

// DeleteSingleFile removes a single file according to mode ("recycle", "permanent", "shred").
func DeleteSingleFile(path, mode string, shredPasses int) error {
	switch mode {
	case "shred":
		return ShredFile(path, shredPasses)
	case "permanent":
		return os.Remove(path)
	default:
		return winapi.MoveToRecycleBin(path)
	}
}

// DeleteUserPaths removes user-chosen files or directories (used by Disk Analyzer / Duplicate Finder).
func DeleteUserPaths(paths []string, mode string, shredPasses int, cfg config.Config, appDir, dataDir string) (*CleanResult, error) {
	start := time.Now()
	if mode == "" {
		mode = cfg.DeleteMode
	}
	if mode == "" {
		mode = "recycle"
	}
	if shredPasses != 3 {
		shredPasses = 1
	}

	res := &CleanResult{
		Mode:         mode,
		SkippedPaths: []string{},
	}

	for _, p := range paths {
		if err := safety.CanDeleteUserPath(p, cfg.Exclusions, appDir, dataDir); err != nil {
			res.ItemsSkipped++
			if len(res.SkippedPaths) < 50 {
				res.SkippedPaths = append(res.SkippedPaths, fmt.Sprintf("%s (%v)", p, err))
			}
			continue
		}
		info, err := os.Lstat(p)
		if err != nil {
			res.ItemsSkipped++
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || safety.IsReparsePoint(p) {
			res.ItemsSkipped++
			if len(res.SkippedPaths) < 50 {
				res.SkippedPaths = append(res.SkippedPaths, p+" (sembolik bağlantı atlandı)")
			}
			continue
		}

		sz := info.Size()
		var cnt int
		if info.IsDir() {
			sz, cnt = dirSizeAndCount(p)
			if mode == "recycle" {
				err = winapi.MoveToRecycleBin(p)
			} else if mode == "shred" {
				err = shredDir(p, shredPasses, cfg, appDir, dataDir)
			} else {
				err = os.RemoveAll(p)
			}
		} else {
			cnt = 1
			err = DeleteSingleFile(p, mode, shredPasses)
		}

		if err != nil {
			res.ItemsSkipped++
			if len(res.SkippedPaths) < 50 {
				res.SkippedPaths = append(res.SkippedPaths, fmt.Sprintf("%s (%v)", filepath.Base(p), err))
			}
		} else {
			if cnt == 0 {
				cnt = 1
			}
			res.FilesRemoved += cnt
			res.BytesFreed += sz
		}
	}

	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

func dirSizeAndCount(root string) (int64, int) {
	var sz int64
	var cnt int
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && safety.IsReparsePoint(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil {
			sz += info.Size()
			cnt++
		}
		return nil
	})
	return sz, cnt
}

func pruneEmptyParents(dir string, allowedRoots []string) {
	for i := 0; i < 6; i++ {
		inside := false
		for _, root := range allowedRoots {
			if safety.IsStrictlyUnderDir(dir, root) {
				inside = true
				break
			}
		}
		if !inside {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// CloseBrowsers gracefully asks running browser processes to exit so locked caches can be cleaned.
func CloseBrowsers(ctx context.Context, procNames []string) []string {
	var closed []string
	seen := make(map[string]bool)
	for _, p := range procNames {
		low := strings.ToLower(strings.TrimSpace(p))
		if low == "" || seen[low] || safety.IsCriticalProcess(low) {
			continue
		}
		seen[low] = true
		cmd := safety.NewHiddenCmd(ctx, "taskkill", "/IM", low)
		if err := cmd.Run(); err == nil {
			closed = append(closed, low)
		}
	}
	return closed
}
