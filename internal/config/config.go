package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CustomPath represents a user-defined folder or glob rule for custom cleaning.
type CustomPath struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Pattern string `json:"pattern"` // e.g. "*" or "*.log" or "*.tmp"
	Enabled bool   `json:"enabled"`
}

// Config holds persisted user settings for CleanPulse.
type Config struct {
	Theme                 string       `json:"theme"`                 // "dark" or "light"
	Language              string       `json:"language"`              // "tr" or "en"
	DeleteMode            string       `json:"deleteMode"`            // "recycle", "permanent", "shred"
	ShredPasses           int          `json:"shredPasses"`           // 1 or 3
	SkipRecent24h         bool         `json:"skipRecent24h"`         // protect files modified in last 24h
	MinimizeToTray        bool         `json:"minimizeToTray"`        // hide to tray on window close
	SmartCleanEnabled     bool         `json:"smartCleanEnabled"`     // background junk watcher
	SmartCleanIntervalMin int          `json:"smartCleanIntervalMin"` // check interval in minutes
	SmartCleanThresholdMB int64        `json:"smartCleanThresholdMB"` // alert/auto-clean threshold in MB
	SmartCleanAutoRun     bool         `json:"smartCleanAutoRun"`     // auto-clean safe rules when threshold hit
	BrowserCloseClean     bool         `json:"browserCloseClean"`     // clean browser cache on browser close
	BrowserCloseTargets   []string     `json:"browserCloseTargets"`   // browser IDs: "chrome", "edge", "firefox", "brave"
	Exclusions            []string     `json:"exclusions"`            // protected paths or *.ext globs
	CustomCleanPaths      []CustomPath `json:"customCleanPaths"`      // user-defined extra cleaning folders
	DisabledRules         []string     `json:"disabledRules"`         // rule IDs unchecked by user
	EnabledOptionalRules  []string     `json:"enabledOptionalRules"`  // caution/optional rule IDs checked by user
	EnableWinapp2         bool         `json:"enableWinapp2"`         // enable community Winapp2.ini rules
	IgnoredWingetIDs      []string     `json:"ignoredWingetIds"`      // pinned/ignored winget package IDs
}

// HistoryEntry records a completed cleaning or maintenance operation.
type HistoryEntry struct {
	ID           string `json:"id"`
	Timestamp    string `json:"timestamp"`
	Type         string `json:"type"` // "Temizlik", "Sağlık Kontrolü", "Kopya Dosyalar", "Kayıt Defteri", "Parçalama", "Otomatik"
	FilesRemoved int    `json:"filesRemoved"`
	BytesFreed   int64  `json:"bytesFreed"`
	ItemsSkipped int    `json:"itemsSkipped"`
	DurationMs   int64  `json:"durationMs"`
	Summary      string `json:"summary"`
}

// Store manages thread-safe access to Config and History in %LOCALAPPDATA%\CleanPulse.
type Store struct {
	mu          sync.RWMutex
	dataDir      string
	configPath   string
	historyPath  string
	backupsDir   string
	snapshotsDir string
	cfg          Config
	history      []HistoryEntry
}

// DefaultConfig returns safe defaults for first run.
func DefaultConfig() Config {
	return Config{
		Theme:                 "dark",
		Language:              "tr",
		DeleteMode:            "recycle",
		ShredPasses:           1,
		SkipRecent24h:         true,
		MinimizeToTray:        true,
		SmartCleanEnabled:     false,
		SmartCleanIntervalMin: 60,
		SmartCleanThresholdMB: 1024,
		SmartCleanAutoRun:     false,
		BrowserCloseClean:     false,
		BrowserCloseTargets:   []string{"chrome", "edge", "firefox", "brave"},
		Exclusions:            []string{},
		CustomCleanPaths:      []CustomPath{},
		DisabledRules:         []string{},
		EnabledOptionalRules:  []string{},
		EnableWinapp2:         false,
		IgnoredWingetIDs:      []string{},
	}
}

// DataDir returns %LOCALAPPDATA%\CleanPulse (or fallback under UserConfigDir).
func DataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if d, err := os.UserConfigDir(); err == nil && d != "" {
			base = d
		} else {
			base = os.TempDir()
		}
	}
	return filepath.Join(base, "CleanPulse")
}

// NewStore initializes the config store at the default LocalAppData path.
func NewStore() (*Store, error) {
	return NewStoreAt(DataDir())
}

// NewStoreAt initializes the config store at a custom directory (useful for tests).
func NewStoreAt(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	backupsDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		return nil, err
	}
	snapshotsDir := filepath.Join(dir, "snapshots")
	if err := os.MkdirAll(snapshotsDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dataDir:      dir,
		configPath:   filepath.Join(dir, "config.json"),
		historyPath:  filepath.Join(dir, "history.json"),
		backupsDir:   backupsDir,
		snapshotsDir: snapshotsDir,
		cfg:          DefaultConfig(),
		history:      []HistoryEntry{},
	}
	_ = s.load()
	return s, nil
}

func (s *Store) DataDir() string      { return s.dataDir }
func (s *Store) BackupsDir() string   { return s.backupsDir }
func (s *Store) SnapshotsDir() string { return s.snapshotsDir }
func (s *Store) Winapp2Path() string  { return filepath.Join(s.dataDir, "winapp2.ini") }

func (s *Store) WebViewDataDir() string {
	return filepath.Join(s.dataDir, "WebView2")
}

func (s *Store) load() error {
	if raw, err := os.ReadFile(s.configPath); err == nil {
		var loaded Config
		if json.Unmarshal(raw, &loaded) == nil {
			s.cfg = normalizeConfig(loaded)
		}
	} else {
		_ = s.saveConfigLocked()
	}

	if raw, err := os.ReadFile(s.historyPath); err == nil {
		var hist []HistoryEntry
		if json.Unmarshal(raw, &hist) == nil && hist != nil {
			s.history = hist
		}
	}
	return nil
}

func normalizeConfig(c Config) Config {
	def := DefaultConfig()
	if c.Theme != "dark" && c.Theme != "light" {
		c.Theme = def.Theme
	}
	if c.Language != "en" {
		c.Language = "tr"
	}
	if c.DeleteMode != "recycle" && c.DeleteMode != "permanent" && c.DeleteMode != "shred" {
		c.DeleteMode = def.DeleteMode
	}
	if c.ShredPasses != 1 && c.ShredPasses != 3 {
		c.ShredPasses = def.ShredPasses
	}
	if c.SmartCleanIntervalMin < 5 {
		c.SmartCleanIntervalMin = def.SmartCleanIntervalMin
	}
	if c.SmartCleanThresholdMB < 100 {
		c.SmartCleanThresholdMB = def.SmartCleanThresholdMB
	}
	if c.BrowserCloseTargets == nil {
		c.BrowserCloseTargets = def.BrowserCloseTargets
	}
	if c.Exclusions == nil {
		c.Exclusions = []string{}
	}
	if c.CustomCleanPaths == nil {
		c.CustomCleanPaths = []CustomPath{}
	}
	if c.DisabledRules == nil {
		c.DisabledRules = []string{}
	}
	if c.EnabledOptionalRules == nil {
		c.EnabledOptionalRules = []string{}
	}
	if c.IgnoredWingetIDs == nil {
		c.IgnoredWingetIDs = []string{}
	}
	return c
}

// Get returns a copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.BrowserCloseTargets = append([]string(nil), s.cfg.BrowserCloseTargets...)
	cp.Exclusions = append([]string(nil), s.cfg.Exclusions...)
	cp.CustomCleanPaths = append([]CustomPath(nil), s.cfg.CustomCleanPaths...)
	cp.DisabledRules = append([]string(nil), s.cfg.DisabledRules...)
	cp.EnabledOptionalRules = append([]string(nil), s.cfg.EnabledOptionalRules...)
	cp.IgnoredWingetIDs = append([]string(nil), s.cfg.IgnoredWingetIDs...)
	return cp
}

// Update replaces and persists the configuration atomically.
func (s *Store) Update(next Config) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = normalizeConfig(next)
	if err := s.saveConfigLocked(); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *Store) saveConfigLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.configPath, data)
}

// AddHistory appends a history entry (keeping latest 300 entries) and persists it.
func (s *Store) AddHistory(entry HistoryEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = time.Now().UTC().Format("20060102150405.000000")
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().Format(time.RFC3339)
	}
	s.history = append([]HistoryEntry{entry}, s.history...)
	if len(s.history) > 300 {
		s.history = s.history[:300]
	}
	data, err := json.MarshalIndent(s.history, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.historyPath, data)
}

// GetHistory returns a copy of history entries (newest first).
func (s *Store) GetHistory() []HistoryEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]HistoryEntry, len(s.history))
	copy(out, s.history)
	return out
}

// ClearHistory empties the history log.
func (s *Store) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = []HistoryEntry{}
	return writeAtomic(s.historyPath, []byte("[]"))
}

// TotalBytesFreed returns cumulative bytes freed across recorded history.
func (s *Store) TotalBytesFreed() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var total int64
	for _, h := range s.history {
		total += h.BytesFreed
	}
	return total
}

func writeAtomic(target string, data []byte) error {
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
