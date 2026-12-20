package cleaner

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"

	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"
)

const shredChunkSize = 1024 * 1024 // 1 MB chunks

// ShredFile overwrites a regular file with 1 or 3 passes, renames it randomly, and deletes it.
// Note: On modern SSDs with wear-leveling and TRIM, physical block overwrite cannot be guaranteed.
func ShredFile(path string, passes int) error {
	if passes < 1 {
		passes = 1
	}
	if passes > 3 {
		passes = 3
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("klasör doğrudan dosya parçalayıcı ile açılamaz: %s", path)
	}
	if info.Mode()&os.ModeSymlink != 0 || safety.IsReparsePoint(path) {
		return safety.ErrReparsePoint
	}

	size := info.Size()
	if size > 0 {
		// Ensure file is writable if marked read-only
		if info.Mode()&0o200 == 0 {
			_ = os.Chmod(path, info.Mode()|0o200)
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		buf := make([]byte, minInt64(size, shredChunkSize))
		for pass := 0; pass < passes; pass++ {
			if _, err := f.Seek(0, 0); err != nil {
				_ = f.Close()
				return err
			}
			useRandom := (passes == 3 && pass < 2) || (passes == 1)
			if !useRandom {
				clear(buf)
			}
			var written int64
			for written < size {
				chunk := len(buf)
				if rem := size - written; rem < int64(chunk) {
					chunk = int(rem)
				}
				if useRandom {
					_, _ = rand.Read(buf[:chunk])
				}
				n, wErr := f.Write(buf[:chunk])
				if wErr != nil {
					_ = f.Close()
					return wErr
				}
				written += int64(n)
			}
			_ = f.Sync()
		}
		_ = f.Close()
	}

	// Obfuscate file name before final unlink
	dir := filepath.Dir(path)
	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)
	tmpName := filepath.Join(dir, fmt.Sprintf("~cp%x.tmp", rnd))
	if err := os.Rename(path, tmpName); err == nil {
		return os.Remove(tmpName)
	}
	return os.Remove(path)
}

func shredDir(root string, passes int, cfg config.Config, appDir, dataDir string) error {
	var files []string
	var dirs []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if err := safety.CanDeleteUserPath(p, cfg.Exclusions, appDir, dataDir); err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && safety.IsReparsePoint(p) {
				return filepath.SkipDir
			}
			dirs = append(dirs, p)
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := ShredFile(f, passes); err != nil {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

// ShredPaths safely shreds user-selected files or directories.
func ShredPaths(paths []string, passes int, cfg config.Config, appDir, dataDir string) (*CleanResult, error) {
	return DeleteUserPaths(paths, "shred", passes, cfg, appDir, dataDir)
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
