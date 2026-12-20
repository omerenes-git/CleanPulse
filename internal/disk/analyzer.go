package disk

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"
)

// TreeNode represents a node in the analyzed filesystem tree (for Treemap + folder table).
type TreeNode struct {
	Name      string      `json:"name"`
	Path      string      `json:"path"`
	Size      int64       `json:"size"`
	FileCount int64       `json:"fileCount"`
	IsDir     bool        `json:"isDir"`
	Category  string      `json:"category,omitempty"`
	Children  []*TreeNode `json:"children,omitempty"`
}

// FileEntry represents a large or old file discovered during disk analysis.
type FileEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	ModTime  string `json:"modTime"`
	AgeDays  int    `json:"ageDays"`
	Category string `json:"category"`
	Ext      string `json:"ext"`
}

// DevFolderEntry represents heavy reproducible developer folders like node_modules or .venv.
type DevFolderEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Size      int64  `json:"size"`
	FileCount int64  `json:"fileCount"`
	ModTime   string `json:"modTime"`
	AgeDays   int    `json:"ageDays"`
}

// CategoryStat aggregates disk usage by file category.
type CategoryStat struct {
	Category  string `json:"category"`
	Size      int64  `json:"size"`
	FileCount int64  `json:"fileCount"`
}

// AnalysisResult holds the complete disk analysis output.
type AnalysisResult struct {
	Root        string           `json:"root"`
	Tree        *TreeNode        `json:"tree"`
	TopFiles    []FileEntry      `json:"topFiles"`
	OldFiles    []FileEntry      `json:"oldFiles"`
	Categories  []CategoryStat   `json:"categories"`
	DevFolders  []DevFolderEntry `json:"devFolders"`
	TotalSize   int64            `json:"totalSize"`
	FileCount   int64            `json:"fileCount"`
	DirCount    int64            `json:"dirCount"`
	SkippedDirs int64            `json:"skippedDirs"`
	DurationMs  int64            `json:"durationMs"`
	Engine      string           `json:"engine"`
}

var devFolderNames = map[string]string{
	"node_modules":  "Node.js Bağımlılıkları",
	".venv":         "Python Sanal Ortam",
	"venv":          "Python Sanal Ortam",
	"__pycache__":   "Python Önbellek",
	"target":        "Rust / Maven Derleme",
	"dist":          "Derleme Çıktısı",
	"build":         "Derleme Çıktısı",
	".next":         "Next.js Önbellek",
	".nuxt":         "Nuxt Önbellek",
	"obj":           ".NET Ara Derleme",
	"bin":           ".NET Çıktısı",
	".cache":        "Yerel Önbellek",
	".pytest_cache": "Pytest Önbellek",
}

// CategorizeExt maps a file extension to a human-readable Turkish category.
func CategorizeExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".flv", ".webm", ".m4v", ".m2ts":
		return "Video"
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg", ".ico", ".heic", ".raw", ".psd", ".tiff":
		return "Görsel"
	case ".zip", ".rar", ".7z", ".tar", ".gz", ".xz", ".bz2", ".iso", ".cab":
		return "Arşiv"
	case ".exe", ".msi", ".msix", ".dll", ".appx", ".bat", ".cmd":
		return "Uygulama"
	case ".go", ".py", ".js", ".ts", ".jsx", ".tsx", ".c", ".cpp", ".h", ".rs", ".java", ".cs", ".html", ".css", ".json", ".yaml", ".yml", ".xml", ".sql":
		return "Kod"
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".txt", ".md", ".csv", ".rtf", ".odt":
		return "Belge"
	case ".mp3", ".wav", ".flac", ".aac", ".ogg", ".m4a", ".wma":
		return "Ses"
	case ".db", ".sqlite", ".sqlite3", ".parquet", ".bin", ".dat", ".vhdx", ".vmdk", ".ova":
		return "Veri"
	case ".sys", ".tmp", ".log", ".dmp", ".etl", ".evtx":
		return "Sistem"
	default:
		return "Diğer"
	}
}

// Analyze walks root concurrently (skipping directory reparse points) and builds Treemap + lists.
func Analyze(ctx context.Context, root string, cfg config.Config, progressFn func(pct int, msg string)) (*AnalysisResult, error) {
	start := time.Now()
	cleanRoot := filepath.Clean(root)
	info, err := os.Stat(cleanRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("seçilen yol bir klasör değil: %s", cleanRoot)
	}

	now := time.Now()
	oldCutoff := now.AddDate(0, 0, -180)

	var fileCount atomic.Int64
	var dirCount atomic.Int64
	var skippedDirs atomic.Int64
	var totalBytes atomic.Int64

	type agg struct {
		mu         sync.Mutex
		topFiles   []FileEntry
		oldFiles   []FileEntry
		categories map[string]*CategoryStat
		devFolders []DevFolderEntry
	}
	a := &agg{
		categories: make(map[string]*CategoryStat),
	}

	recordFile := func(entry FileEntry) {
		a.mu.Lock()
		defer a.mu.Unlock()
		cs, ok := a.categories[entry.Category]
		if !ok {
			cs = &CategoryStat{Category: entry.Category}
			a.categories[entry.Category] = cs
		}
		cs.Size += entry.Size
		cs.FileCount++

		if entry.Size >= 1024*1024 { // >= 1 MB for TopFiles candidate
			a.topFiles = append(a.topFiles, entry)
			if len(a.topFiles) > 800 {
				sort.Slice(a.topFiles, func(i, j int) bool { return a.topFiles[i].Size > a.topFiles[j].Size })
				a.topFiles = a.topFiles[:250]
			}
		}
		if entry.AgeDays >= 180 && entry.Size >= 1024*1024 {
			a.oldFiles = append(a.oldFiles, entry)
			if len(a.oldFiles) > 800 {
				sort.Slice(a.oldFiles, func(i, j int) bool { return a.oldFiles[i].Size > a.oldFiles[j].Size })
				a.oldFiles = a.oldFiles[:250]
			}
		}
	}

	recordDevFolder := func(df DevFolderEntry) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.devFolders = append(a.devFolders, df)
	}

	var lastProgress atomic.Int64

	// Walk using Win32 FindFirstFileExW (FindExInfoBasic + LARGE_FETCH) for speed
	topEntries, err := readDirFast(cleanRoot)
	if err != nil {
		return nil, err
	}

	rootNode := &TreeNode{
		Name:  cleanRoot,
		Path:  cleanRoot,
		IsDir: true,
	}

	var childNodesMu sync.Mutex
	var subdirs []fastEntry
	for _, de := range topEntries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		full := filepath.Join(cleanRoot, de.Name)
		if safety.IsExcluded(full, cfg.Exclusions) {
			continue
		}
		if de.IsDir {
			if de.IsReparse {
				skippedDirs.Add(1)
				continue
			}
			subdirs = append(subdirs, de)
			continue
		}
		sz := de.Size
		ext := strings.ToLower(filepath.Ext(de.Name))
		cat := CategorizeExt(ext)
		ageDays := int(now.Sub(de.ModTime).Hours() / 24)
		if ageDays < 0 {
			ageDays = 0
		}
		fileCount.Add(1)
		totalBytes.Add(sz)
		recordFile(FileEntry{
			Name:     de.Name,
			Path:     full,
			Size:     sz,
			ModTime:  de.ModTime.Format(time.RFC3339),
			AgeDays:  ageDays,
			Category: cat,
			Ext:      ext,
		})
		rootNode.Children = append(rootNode.Children, &TreeNode{
			Name:      de.Name,
			Path:      full,
			Size:      sz,
			FileCount: 1,
			IsDir:     false,
			Category:  cat,
		})
	}

	maxWorkers := runtime.NumCPU() * 2
	if maxWorkers < 4 {
		maxWorkers = 4
	}
	if maxWorkers > 16 {
		maxWorkers = 16
	}
	sem := make(chan struct{}, maxWorkers)

	var doneTopDirs atomic.Int64
	totalTopDirs := int64(len(subdirs))

	var buildDirTree func(dir string, depth int, insideDev bool) (*TreeNode, error)
	buildDirTree = func(dir string, depth int, insideDev bool) (*TreeNode, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dirCount.Add(1)
		node := &TreeNode{
			Name:  filepath.Base(dir),
			Path:  dir,
			IsDir: true,
		}
		baseLower := strings.ToLower(node.Name)
		kind, isDevFolder := devFolderNames[baseLower]
		if baseLower == "bin" && depth < 2 {
			isDevFolder = false
		}
		if baseLower == "bin" && isDevFolder {
			parent := filepath.Dir(dir)
			if _, err := os.Stat(filepath.Join(parent, "obj")); err != nil {
				isDevFolder = false
			}
		}

		entries, err := readDirFast(dir)
		if err != nil {
			skippedDirs.Add(1)
			return node, nil
		}

		var dirEntries []fastEntry
		for _, de := range entries {
			if ctx.Err() != nil {
				return node, ctx.Err()
			}
			full := filepath.Join(dir, de.Name)
			if safety.IsExcluded(full, cfg.Exclusions) {
				continue
			}
			if de.IsDir {
				if de.IsReparse {
					skippedDirs.Add(1)
					continue
				}
				dirEntries = append(dirEntries, de)
			} else {
				sz := de.Size
				ext := strings.ToLower(filepath.Ext(de.Name))
				cat := CategorizeExt(ext)
				ageDays := int(now.Sub(de.ModTime).Hours() / 24)
				if ageDays < 0 {
					ageDays = 0
				}
				node.Size += sz
				node.FileCount++
				fileCount.Add(1)
				totalBytes.Add(sz)

				if de.ModTime.Before(oldCutoff) || sz >= 1024*1024 {
					recordFile(FileEntry{
						Name:     de.Name,
						Path:     full,
						Size:     sz,
						ModTime:  de.ModTime.Format(time.RFC3339),
						AgeDays:  ageDays,
						Category: cat,
						Ext:      ext,
					})
				}

				if depth < 4 && sz > 0 {
					node.Children = append(node.Children, &TreeNode{
						Name:      de.Name,
						Path:      full,
						Size:      sz,
						FileCount: 1,
						IsDir:     false,
						Category:  cat,
					})
				}
			}
		}

		// Fan out subdirectories concurrently up to depth 2 when semaphore has room
		if depth <= 2 && len(dirEntries) > 1 {
			var subMu sync.Mutex
			var subWg sync.WaitGroup
			for _, de := range dirEntries {
				full := filepath.Join(dir, de.Name)
				select {
				case sem <- struct{}{}:
					subWg.Add(1)
					go func(subPath string) {
						defer subWg.Done()
						defer func() { <-sem }()
						childNode, err := buildDirTree(subPath, depth+1, insideDev || isDevFolder)
						if err == nil && childNode != nil {
							subMu.Lock()
							node.Size += childNode.Size
							node.FileCount += childNode.FileCount
							if depth < 4 && childNode.Size > 0 {
								node.Children = append(node.Children, childNode)
							}
							subMu.Unlock()
						}
					}(full)
				default:
					// Semaphore busy: walk inline on current goroutine to prevent deadlock
					childNode, err := buildDirTree(full, depth+1, insideDev || isDevFolder)
					if err != nil {
						subWg.Wait()
						return node, err
					}
					subMu.Lock()
					node.Size += childNode.Size
					node.FileCount += childNode.FileCount
					if depth < 4 && childNode.Size > 0 {
						node.Children = append(node.Children, childNode)
					}
					subMu.Unlock()
				}
			}
			subWg.Wait()
		} else {
			for _, de := range dirEntries {
				full := filepath.Join(dir, de.Name)
				childNode, err := buildDirTree(full, depth+1, insideDev || isDevFolder)
				if err != nil {
					return node, err
				}
				node.Size += childNode.Size
				node.FileCount += childNode.FileCount
				if depth < 4 && childNode.Size > 0 {
					node.Children = append(node.Children, childNode)
				}
			}
		}

		if isDevFolder && !insideDev && node.Size >= 5*1024*1024 {
			if st, err := os.Stat(dir); err == nil {
				age := int(now.Sub(st.ModTime()).Hours() / 24)
				if age < 0 {
					age = 0
				}
				recordDevFolder(DevFolderEntry{
					Name:      node.Name,
					Path:      dir,
					Kind:      kind,
					Size:      node.Size,
					FileCount: node.FileCount,
					ModTime:   st.ModTime().Format(time.RFC3339),
					AgeDays:   age,
				})
			}
		}

		pruneChildren(node, 160)
		return node, nil
	}

	var wg sync.WaitGroup
	for _, de := range subdirs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(entry fastEntry) {
			defer wg.Done()
			defer func() { <-sem }()
			full := filepath.Join(cleanRoot, entry.Name)
			child, err := buildDirTree(full, 1, false)
			if err == nil && child != nil {
				childNodesMu.Lock()
				if child.Size > 0 || child.FileCount > 0 {
					rootNode.Children = append(rootNode.Children, child)
				}
				childNodesMu.Unlock()
			}
			done := doneTopDirs.Add(1)
			if progressFn != nil && totalTopDirs > 0 {
				nowMs := time.Now().UnixMilli()
				prev := lastProgress.Load()
				if nowMs-prev > 140 && lastProgress.CompareAndSwap(prev, nowMs) {
					pct := int(done * 100 / totalTopDirs)
					progressFn(pct, entry.Name)
				}
			}
		}(de)
	}
	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	rootNode.Size = totalBytes.Load()
	rootNode.FileCount = fileCount.Load()
	pruneChildren(rootNode, 300)

	sort.Slice(a.topFiles, func(i, j int) bool { return a.topFiles[i].Size > a.topFiles[j].Size })
	if len(a.topFiles) > 200 {
		a.topFiles = a.topFiles[:200]
	}

	sort.Slice(a.oldFiles, func(i, j int) bool { return a.oldFiles[i].Size > a.oldFiles[j].Size })
	if len(a.oldFiles) > 200 {
		a.oldFiles = a.oldFiles[:200]
	}

	sort.Slice(a.devFolders, func(i, j int) bool { return a.devFolders[i].Size > a.devFolders[j].Size })

	cats := make([]CategoryStat, 0, len(a.categories))
	for _, cs := range a.categories {
		cats = append(cats, *cs)
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].Size > cats[j].Size })

	return &AnalysisResult{
		Root:        cleanRoot,
		Tree:        rootNode,
		TopFiles:    nonNilFiles(a.topFiles),
		OldFiles:    nonNilFiles(a.oldFiles),
		Categories:  cats,
		DevFolders:  nonNilDevFolders(a.devFolders),
		TotalSize:   totalBytes.Load(),
		FileCount:   fileCount.Load(),
		DirCount:    dirCount.Load(),
		SkippedDirs: skippedDirs.Load(),
		DurationMs:  time.Since(start).Milliseconds(),
		Engine:      "Win32 FindFirstFileExW",
	}, nil
}

func pruneChildren(node *TreeNode, maxChildren int) {
	if len(node.Children) <= 1 {
		return
	}
	sort.Slice(node.Children, func(i, j int) bool {
		return node.Children[i].Size > node.Children[j].Size
	})
	if len(node.Children) > maxChildren {
		var otherSize, otherFiles int64
		for _, ch := range node.Children[maxChildren:] {
			otherSize += ch.Size
			otherFiles += ch.FileCount
		}
		node.Children = node.Children[:maxChildren]
		if otherSize > 0 {
			node.Children = append(node.Children, &TreeNode{
				Name:      "Diğer küçük öğeler",
				Path:      node.Path,
				Size:      otherSize,
				FileCount: otherFiles,
				IsDir:     false,
				Category:  "Diğer",
			})
		}
	}
}

func nonNilFiles(s []FileEntry) []FileEntry {
	if s == nil {
		return []FileEntry{}
	}
	return s
}

func nonNilDevFolders(s []DevFolderEntry) []DevFolderEntry {
	if s == nil {
		return []DevFolderEntry{}
	}
	return s
}

// FindEmptyFolders finds genuinely empty leaf directories under root.
func FindEmptyFolders(ctx context.Context, root string, cfg config.Config, appDir, dataDir string) ([]string, error) {
	cleanRoot := filepath.Clean(root)
	var empty []string

	var walk func(dir string) (bool, error)
	walk = func(dir string) (bool, error) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if dir != cleanRoot && safety.IsReparsePoint(dir) {
			return false, nil
		}
		if safety.IsExcluded(dir, cfg.Exclusions) {
			return false, nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false, nil
		}
		if len(entries) == 0 {
			if dir != cleanRoot && safety.CanDeleteUserPath(dir, cfg.Exclusions, appDir, dataDir) == nil {
				empty = append(empty, dir)
				return true, nil
			}
			return false, nil
		}
		allChildrenEmpty := true
		for _, de := range entries {
			if !de.IsDir() {
				allChildrenEmpty = false
				continue
			}
			isChildEmpty, err := walk(filepath.Join(dir, de.Name()))
			if err != nil {
				return false, err
			}
			if !isChildEmpty {
				allChildrenEmpty = false
			}
		}
		if allChildrenEmpty && dir != cleanRoot && safety.CanDeleteUserPath(dir, cfg.Exclusions, appDir, dataDir) == nil {
			empty = append(empty, dir)
			return true, nil
		}
		return allChildrenEmpty, nil
	}

	if _, err := walk(cleanRoot); err != nil {
		return nil, err
	}
	if len(empty) > 500 {
		empty = empty[:500]
	}
	if empty == nil {
		empty = []string{}
	}
	return empty, nil
}

// BrokenShortcut represents a .lnk file pointing to a missing local target.
type BrokenShortcut struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Target string `json:"target"`
}

// FindBrokenShortcuts scans Desktop and Start Menu (or given roots) for broken .lnk files.
func FindBrokenShortcuts(ctx context.Context, roots []string) ([]BrokenShortcut, error) {
	if len(roots) == 0 {
		if up := os.Getenv("USERPROFILE"); up != "" {
			roots = append(roots, filepath.Join(up, "Desktop"))
		}
		if ad := os.Getenv("APPDATA"); ad != "" {
			roots = append(roots, filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs"))
		}
	}

	var lnkFiles []string
	for _, r := range roots {
		if _, err := os.Stat(r); err != nil {
			continue
		}
		_ = filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(filepath.Ext(d.Name()), ".lnk") {
				lnkFiles = append(lnkFiles, p)
			}
			return nil
		})
	}
	if len(lnkFiles) == 0 {
		return []BrokenShortcut{}, nil
	}

	fixed := winapi.GetFixedDriveLetters()
	var fixedLetters []string
	for k := range fixed {
		fixedLetters = append(fixedLetters, fmt.Sprintf("'%c'", k))
	}

	pathsJSON, _ := json.Marshal(lnkFiles)
	// Resolve shortcuts using WScript.Shell in a single batch PowerShell call
	script := fmt.Sprintf(`
$paths = '%s' | ConvertFrom-Json
$sh = New-Object -ComObject WScript.Shell
$fixed = @(%s)
$out = @()
foreach ($p in $paths) {
  try {
    $sc = $sh.CreateShortcut($p)
    $t = [string]$sc.TargetPath
    if ([string]::IsNullOrWhiteSpace($t)) { continue }
    if ($t -match '^[A-Za-z]:\\') {
      $drv = $t.Substring(0,1).ToUpper()
      if ($fixed -contains $drv) {
        if (-not (Test-Path -LiteralPath $t)) {
          $out += [PSCustomObject]@{ name = [System.IO.Path]::GetFileName($p); path = $p; target = $t }
        }
      }
    }
  } catch {}
}
$out | ConvertTo-Json -Compress
`, strings.ReplaceAll(string(pathsJSON), `'`, `''`), strings.Join(fixedLetters, ","))

	raw, err := safety.RunPowerShellJSON(ctx, script)
	if err != nil {
		return nil, err
	}
	return safety.DecodePSArray[BrokenShortcut](raw)
}
