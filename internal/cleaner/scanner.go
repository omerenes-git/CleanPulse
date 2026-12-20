package cleaner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"
)

// ScannedFile represents one matched cleanable file for inspection.
type ScannedFile struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

// RuleScanResult is the JSON-serializable summary of a scanned rule.
type RuleScanResult struct {
	ID                 string   `json:"id"`
	Category           string   `json:"category"`
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	Warning            string   `json:"warning,omitempty"`
	Risk               RuleRisk `json:"risk"`
	DefaultChecked     bool     `json:"defaultChecked"`
	RequiresAdmin      bool     `json:"requiresAdmin"`
	RespectRecentGuard bool     `json:"respectRecentGuard"`
	Special            string   `json:"special,omitempty"`
	FileCount          int      `json:"fileCount"`
	TotalBytes         int64    `json:"totalBytes"`
	Running            bool     `json:"running"`
	ProcessNames       []string `json:"processNames,omitempty"`
	NeedsAdminNotice   bool     `json:"needsAdminNotice"`
}

// ScanResponse holds the full cleaner scan output.
type ScanResponse struct {
	Rules            []RuleScanResult `json:"rules"`
	TotalBytes       int64            `json:"totalBytes"`
	TotalFiles       int              `json:"totalFiles"`
	SafeBytes        int64            `json:"safeBytes"`
	SafeFiles        int              `json:"safeFiles"`
	RunningBrowsers  []string         `json:"runningBrowsers"`
	IsAdmin          bool             `json:"isAdmin"`
	DurationMs       int64            `json:"durationMs"`
}

// Engine caches scan results for subsequent Inspect and Clean calls.
type Engine struct {
	appDir  string
	dataDir string

	mu          sync.RWMutex
	lastRules   []Rule
	matchedByID map[string][]ScannedFile
}

// NewEngine creates a new cleaner engine.
func NewEngine(appDir, dataDir string) *Engine {
	return &Engine{
		appDir:      appDir,
		dataDir:     dataDir,
		matchedByID: make(map[string][]ScannedFile),
	}
}

func (e *Engine) buildAllRules(cfg config.Config) []Rule {
	rules := BuildRules(cfg)
	if cfg.EnableWinapp2 && e.dataDir != "" {
		winappPath := filepath.Join(e.dataDir, "winapp2.ini")
		rules = append(rules, LoadWinapp2Rules(winappPath, e.appDir, e.dataDir)...)
	}
	return rules
}

// ListRuleTemplates returns rules metadata without walking the filesystem.
func (e *Engine) ListRuleTemplates(cfg config.Config) []RuleScanResult {
	rules := e.buildAllRules(cfg)
	isAdmin := winapi.IsAdmin()
	running := winapi.FindRunningProcesses()
	out := make([]RuleScanResult, 0, len(rules))
	for _, r := range rules {
		isRunning := false
		for _, proc := range r.ProcessNames {
			if running[strings.ToLower(proc)] {
				isRunning = true
				break
			}
		}
		out = append(out, RuleScanResult{
			ID:                 r.ID,
			Category:           r.Category,
			Name:               r.Name,
			Description:        r.Description,
			Warning:            r.Warning,
			Risk:               r.Risk,
			DefaultChecked:     r.DefaultChecked,
			RequiresAdmin:      r.RequiresAdmin,
			RespectRecentGuard: r.RespectRecentGuard,
			Special:            r.Special,
			Running:            isRunning,
			ProcessNames:       r.ProcessNames,
			NeedsAdminNotice:   r.RequiresAdmin && !isAdmin,
		})
	}
	return out
}

// Scan inspects all discovered rules concurrently without modifying any files.
func (e *Engine) Scan(ctx context.Context, cfg config.Config, progressFn func(pct int, msg string)) (*ScanResponse, error) {
	start := time.Now()
	rules := e.buildAllRules(cfg)
	isAdmin := winapi.IsAdmin()
	runningProcs := winapi.FindRunningProcesses()
	recentCutoff := time.Now().Add(-24 * time.Hour)

	results := make([]RuleScanResult, len(rules))
	matched := make(map[string][]ScannedFile, len(rules))
	var matchedMu sync.Mutex

	type job struct {
		idx  int
		rule Rule
	}
	jobs := make(chan job, len(rules))
	for i, r := range rules {
		jobs <- job{idx: i, rule: r}
	}
	close(jobs)

	var doneCount int64
	var doneMu sync.Mutex
	total := len(rules)
	workers := 4
	if total < workers {
		workers = total
	}
	if workers < 1 {
		workers = 1
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				r := j.rule
				isRunning := false
				for _, proc := range r.ProcessNames {
					if runningProcs[strings.ToLower(proc)] {
						isRunning = true
						break
					}
				}
				var files []ScannedFile
				var totalBytes int64
				var count int

				if r.Special == "recycle_bin" {
					rbBytes, rbItems, err := winapi.QueryRecycleBin()
					if err == nil && rbItems > 0 {
						totalBytes = rbBytes
						count = int(rbItems)
					}
				} else {
					files, totalBytes = e.scanRule(ctx, r, cfg, recentCutoff)
					count = len(files)
				}

				results[j.idx] = RuleScanResult{
					ID:                 r.ID,
					Category:           r.Category,
					Name:               r.Name,
					Description:        r.Description,
					Warning:            r.Warning,
					Risk:               r.Risk,
					DefaultChecked:     r.DefaultChecked,
					RequiresAdmin:      r.RequiresAdmin,
					RespectRecentGuard: r.RespectRecentGuard,
					Special:            r.Special,
					FileCount:          count,
					TotalBytes:         totalBytes,
					Running:            isRunning,
					ProcessNames:       r.ProcessNames,
					NeedsAdminNotice:   r.RequiresAdmin && !isAdmin,
				}

				matchedMu.Lock()
				matched[r.ID] = files
				matchedMu.Unlock()

				if progressFn != nil && total > 0 {
					doneMu.Lock()
					doneCount++
					pct := int(doneCount * 100 / int64(total))
					doneMu.Unlock()
					progressFn(pct, r.Name)
				}
			}
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	e.mu.Lock()
	e.lastRules = rules
	e.matchedByID = matched
	e.mu.Unlock()

	resp := &ScanResponse{
		Rules:      results,
		IsAdmin:    isAdmin,
		DurationMs: time.Since(start).Milliseconds(),
	}
	browserSet := make(map[string]bool)
	for _, r := range results {
		resp.TotalBytes += r.TotalBytes
		resp.TotalFiles += r.FileCount
		if r.Risk == RiskSafe {
			resp.SafeBytes += r.TotalBytes
			resp.SafeFiles += r.FileCount
		}
		if r.Running {
			for _, pn := range r.ProcessNames {
				if !browserSet[pn] {
					browserSet[pn] = true
					resp.RunningBrowsers = append(resp.RunningBrowsers, pn)
				}
			}
		}
	}
	if resp.RunningBrowsers == nil {
		resp.RunningBrowsers = []string{}
	}
	return resp, nil
}

func (e *Engine) scanRule(ctx context.Context, r Rule, cfg config.Config, recentCutoff time.Time) ([]ScannedFile, int64) {
	var files []ScannedFile
	var totalBytes int64
	seen := make(map[string]bool)

	exclusions := cfg.Exclusions
	if len(r.ExcludePatterns) > 0 {
		exclusions = make([]string, 0, len(cfg.Exclusions)+len(r.ExcludePatterns))
		exclusions = append(exclusions, cfg.Exclusions...)
		exclusions = append(exclusions, r.ExcludePatterns...)
	}

	for _, t := range r.Targets {
		if ctx.Err() != nil {
			break
		}
		if safety.IsReparsePoint(t.Dir) {
			continue
		}
		_ = filepath.WalkDir(t.Dir, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if t.NonRecursive && path != t.Dir {
					return filepath.SkipDir
				}
				if path != t.Dir && safety.IsReparsePoint(path) {
					return filepath.SkipDir
				}
				if safety.IsExcluded(path, exclusions) {
					return filepath.SkipDir
				}
				return nil
			}
			if t.Pattern != "*" && t.Pattern != "" {
				ok, _ := filepath.Match(strings.ToLower(t.Pattern), strings.ToLower(d.Name()))
				if !ok {
					return nil
				}
			}
			if err := safety.CanDeleteRulePath(path, r.AllowedRoots, exclusions, e.appDir, e.dataDir); err != nil {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if cfg.SkipRecent24h && r.RespectRecentGuard && info.ModTime().After(recentCutoff) {
				return nil
			}
			norm := safety.NormalizePath(path)
			if seen[norm] {
				return nil
			}
			seen[norm] = true

			sz := info.Size()
			totalBytes += sz
			files = append(files, ScannedFile{
				Path:    path,
				Size:    sz,
				ModTime: info.ModTime().Format(time.RFC3339),
			})
			return nil
		})
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Size > files[j].Size
	})
	return files, totalBytes
}

// ScanSingleRule scans only the requested ruleID and updates the cache for targeted auto-cleans (e.g., browser close).
func (e *Engine) ScanSingleRule(ctx context.Context, ruleID string, cfg config.Config) (int64, int, error) {
	rules := e.buildAllRules(cfg)
	var target *Rule
	for i := range rules {
		if rules[i].ID == ruleID {
			target = &rules[i]
			break
		}
	}
	if target == nil {
		return 0, 0, nil
	}
	var files []ScannedFile
	var totalBytes int64
	var count int
	if target.Special == "recycle_bin" {
		rbBytes, rbItems, err := winapi.QueryRecycleBin()
		if err == nil && rbItems > 0 {
			totalBytes = rbBytes
			count = int(rbItems)
		}
	} else {
		files, totalBytes = e.scanRule(ctx, *target, cfg, time.Now().Add(-24*time.Hour))
		count = len(files)
	}
	if ctx.Err() != nil {
		return 0, 0, ctx.Err()
	}
	e.mu.Lock()
	e.lastRules = rules
	if e.matchedByID == nil {
		e.matchedByID = make(map[string][]ScannedFile)
	}
	e.matchedByID[ruleID] = files
	e.mu.Unlock()
	return totalBytes, count, nil
}

// Inspect returns up to 500 largest matched files from the latest scan for a rule.
func (e *Engine) Inspect(ruleID string) []ScannedFile {
	e.mu.RLock()
	defer e.mu.RUnlock()
	list := e.matchedByID[ruleID]
	if len(list) == 0 {
		return []ScannedFile{}
	}
	limit := len(list)
	if limit > 500 {
		limit = 500
	}
	out := make([]ScannedFile, limit)
	copy(out, list[:limit])
	return out
}

// SafeRuleIDs returns IDs of rules that are RiskSafe and DefaultChecked.
func SafeRuleIDs(results []RuleScanResult) []string {
	var ids []string
	for _, r := range results {
		if r.Risk == RiskSafe && r.DefaultChecked && (r.TotalBytes > 0 || r.FileCount > 0) {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// Unused helper check to ensure os is referenced if needed
var _ = os.PathSeparator
