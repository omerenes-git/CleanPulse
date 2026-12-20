package cleaner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cleanpulse/internal/config"
)

func TestScanCleanRespects24hAndExclusions(t *testing.T) {
	tmpRoot := t.TempDir()
	oldFile := filepath.Join(tmpRoot, "old.tmp")
	newFile := filepath.Join(tmpRoot, "new.tmp")
	keepFile := filepath.Join(tmpRoot, "keep.db")

	for _, f := range []string{oldFile, newFile, keepFile} {
		if err := os.WriteFile(f, []byte("hello world"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(oldFile, past, past)
	_ = os.Chtimes(keepFile, past, past)

	cfg := config.DefaultConfig()
	cfg.SkipRecent24h = true
	cfg.Exclusions = []string{"*.db"}

	eng := NewEngine(`C:\DummyApp`, `C:\DummyData`)
	rule := Rule{
		ID:                 "test_rule",
		Category:           "Test",
		Name:               "Test Temp",
		Risk:               RiskSafe,
		DefaultChecked:     true,
		RespectRecentGuard: true,
		Targets:            []RuleTarget{{Dir: tmpRoot, Pattern: "*"}},
		AllowedRoots:       []string{tmpRoot},
	}

	files, totalBytes := eng.scanRule(context.Background(), rule, cfg, time.Now().Add(-24*time.Hour))
	if len(files) != 1 || files[0].Path != oldFile {
		t.Fatalf("expected only oldFile, got %+v", files)
	}
	if totalBytes != 11 {
		t.Fatalf("expected 11 bytes, got %d", totalBytes)
	}

	eng.mu.Lock()
	eng.lastRules = []Rule{rule}
	eng.matchedByID[rule.ID] = files
	eng.mu.Unlock()

	res, err := eng.Clean(context.Background(), []string{rule.ID}, "permanent", 1, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesRemoved != 1 {
		t.Fatalf("expected 1 removed, got %d", res.FilesRemoved)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("expected oldFile to be deleted")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Errorf("expected newFile (24h guard) to remain")
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("expected excluded keepFile to remain")
	}
}

func TestShredFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(target, []byte("top-secret-payload-123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ShredFile(target, 3); err != nil {
		t.Fatalf("ShredFile failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("expected shredded file to be removed")
	}
}
