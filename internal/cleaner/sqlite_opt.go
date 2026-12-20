package cleaner

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"

	_ "modernc.org/sqlite"
)

// SQLiteTarget describes one safe-to-VACUUM browser SQLite database.
type SQLiteTarget struct {
	ID          string `json:"id"`
	App         string `json:"app"`
	Profile     string `json:"profile"`
	FileName    string `json:"fileName"`
	Path        string `json:"path"`
	SizeBytes   int64  `json:"sizeBytes"`
	Locked      bool   `json:"locked"`
	ProcessName string `json:"processName"`
}

// SQLiteDetail reports per-database vacuum outcome.
type SQLiteDetail struct {
	Path    string `json:"path"`
	App     string `json:"app"`
	Before  int64  `json:"before"`
	After   int64  `json:"after"`
	Saved   int64  `json:"saved"`
	Status  string `json:"status"` // "optimized", "skipped"
	Message string `json:"message,omitempty"`
}

// SQLiteOptResult summarizes a batch SQLite VACUUM run.
type SQLiteOptResult struct {
	OptimizedCount  int            `json:"optimizedCount"`
	SkippedCount    int            `json:"skippedCount"`
	TotalSavedBytes int64          `json:"totalSavedBytes"`
	Details         []SQLiteDetail `json:"details"`
}

// DiscoverSQLiteTargets locates installed Chromium and Firefox SQLite databases (NEVER Login Data or Cookies).
func DiscoverSQLiteTargets() []SQLiteTarget {
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")
	running := winapi.FindRunningProcesses()

	var out []SQLiteTarget
	addTarget := func(app, proc, profileName, fullPath string) {
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() || info.Size() == 0 {
			return
		}
		if safety.IsReparsePoint(fullPath) {
			return
		}
		h := sha1.Sum([]byte(strings.ToLower(fullPath)))
		out = append(out, SQLiteTarget{
			ID:          "sql_" + hex.EncodeToString(h[:5]),
			App:         app,
			Profile:     profileName,
			FileName:    filepath.Base(fullPath),
			Path:        fullPath,
			SizeBytes:   info.Size(),
			Locked:      running[strings.ToLower(proc)],
			ProcessName: proc,
		})
	}

	type chromiumSpec struct {
		name     string
		proc     string
		baseDirs []string
	}
	chromiumDBs := []string{
		"History",
		"Favicons",
		"Top Sites",
		"Shortcuts",
		"Network Action Predictor",
		"Media History",
	}
	browsers := []chromiumSpec{
		{"Google Chrome", "chrome.exe", []string{filepath.Join(localAppData, "Google", "Chrome", "User Data")}},
		{"Microsoft Edge", "msedge.exe", []string{filepath.Join(localAppData, "Microsoft", "Edge", "User Data")}},
		{"Brave", "brave.exe", []string{filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data")}},
		{"Vivaldi", "vivaldi.exe", []string{filepath.Join(localAppData, "Vivaldi", "User Data")}},
		{"Opera", "opera.exe", []string{filepath.Join(appData, "Opera Software", "Opera Stable")}},
		{"Opera GX", "opera.exe", []string{filepath.Join(appData, "Opera Software", "Opera GX Stable")}},
		{"Perplexity Comet", "comet.exe", []string{filepath.Join(localAppData, "Perplexity", "Comet", "User Data")}},
	}
	for _, b := range browsers {
		profiles := discoverChromiumProfiles(b.baseDirs)
		for _, prof := range profiles {
			pName := filepath.Base(prof)
			for _, dbName := range chromiumDBs {
				addTarget(b.name, b.proc, pName, filepath.Join(prof, dbName))
			}
		}
	}

	// Firefox roaming profiles
	ffDBs := []string{
		"places.sqlite",
		"favicons.sqlite",
		"content-prefs.sqlite",
		"formhistory.sqlite",
		"permissions.sqlite",
	}
	for _, prof := range discoverSubdirs(filepath.Join(appData, "Mozilla", "Firefox", "Profiles")) {
		pName := filepath.Base(prof)
		for _, dbName := range ffDBs {
			addTarget("Mozilla Firefox", "firefox.exe", pName, filepath.Join(prof, dbName))
		}
	}

	if out == nil {
		out = []SQLiteTarget{}
	}
	return out
}

// OptimizeDatabase safely checks integrity, backs up, runs WAL checkpoint + VACUUM, and rolls back on error.
func OptimizeDatabase(ctx context.Context, dbPath string) (before, after int64, err error) {
	info, err := os.Stat(dbPath)
	if err != nil {
		return 0, 0, err
	}
	if info.IsDir() || safety.IsReparsePoint(dbPath) {
		return 0, 0, errors.New("geçersiz veritabanı yolu")
	}
	before = info.Size()

	bakPath := dbPath + ".cpbak"
	if err := copyFileSimple(dbPath, bakPath); err != nil {
		return before, before, fmt.Errorf("yedek kopya oluşturulamadı: %w", err)
	}
	defer func() {
		// Remove backup on success; on failure, restore was already attempted below.
		_ = os.Remove(bakPath)
	}()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return before, before, err
	}
	_, _ = db.ExecContext(ctx, "PRAGMA busy_timeout = 2000;")

	var checkRes string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check;").Scan(&checkRes); err != nil {
		_ = db.Close()
		return before, before, fmt.Errorf("veritabanı kilitli veya okunamadı: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(checkRes), "ok") {
		_ = db.Close()
		return before, before, fmt.Errorf("bütünlük kontrolü başarısız (%s); işlem iptal edildi", checkRes)
	}

	_, _ = db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);")
	if _, err := db.ExecContext(ctx, "VACUUM;"); err != nil {
		_ = db.Close()
		// Restore original backup immediately if VACUUM failed midway
		_ = copyFileSimple(bakPath, dbPath)
		return before, before, fmt.Errorf("VACUUM hatası (orijinal korundu): %w", err)
	}
	if err := db.Close(); err != nil {
		return before, before, err
	}

	afterInfo, err := os.Stat(dbPath)
	if err != nil {
		return before, before, err
	}
	return before, afterInfo.Size(), nil
}

// OptimizeTargets runs VACUUM on the selected target IDs from DiscoverSQLiteTargets.
func OptimizeTargets(ctx context.Context, targetIDs []string, progressFn func(pct int, msg string)) (*SQLiteOptResult, error) {
	all := DiscoverSQLiteTargets()
	byID := make(map[string]SQLiteTarget, len(all))
	for _, t := range all {
		byID[t.ID] = t
	}

	res := &SQLiteOptResult{Details: []SQLiteDetail{}}
	total := len(targetIDs)
	for i, id := range targetIDs {
		if ctx.Err() != nil {
			break
		}
		t, ok := byID[id]
		if !ok {
			continue
		}
		if t.Locked {
			res.SkippedCount++
			res.Details = append(res.Details, SQLiteDetail{
				Path:    t.Path,
				App:     t.App,
				Before:  t.SizeBytes,
				After:   t.SizeBytes,
				Status:  "skipped",
				Message: fmt.Sprintf("%s açık olduğu için atlandı", t.ProcessName),
			})
			continue
		}
		if progressFn != nil && total > 0 {
			progressFn((i*100)/total, fmt.Sprintf("%s (%s) sıkıştırılıyor...", t.App, t.FileName))
		}
		before, after, err := OptimizeDatabase(ctx, t.Path)
		if err != nil {
			res.SkippedCount++
			res.Details = append(res.Details, SQLiteDetail{
				Path:    t.Path,
				App:     t.App,
				Before:  before,
				After:   before,
				Status:  "skipped",
				Message: err.Error(),
			})
			continue
		}
		var saved int64
		if before > after {
			saved = before - after
		}
		res.OptimizedCount++
		res.TotalSavedBytes += saved
		res.Details = append(res.Details, SQLiteDetail{
			Path:   t.Path,
			App:    t.App,
			Before: before,
			After:  after,
			Saved:  saved,
			Status: "optimized",
		})
	}
	return res, nil
}

func copyFileSimple(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
