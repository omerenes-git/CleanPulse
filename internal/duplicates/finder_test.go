package duplicates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cleanpulse/internal/config"
)

func TestDuplicateScanAndKeepOneGuard(t *testing.T) {
	dir := t.TempDir()
	payload := strings.Repeat("ABCD1234", 2000) // 16 KB
	dup1 := filepath.Join(dir, "a.bin")
	dup2 := filepath.Join(dir, "b.bin")
	uniq := filepath.Join(dir, "c.bin")
	tiny := filepath.Join(dir, "tiny.bin")

	_ = os.WriteFile(dup1, []byte(payload), 0o644)
	_ = os.WriteFile(dup2, []byte(payload), 0o644)
	_ = os.WriteFile(uniq, []byte(strings.Repeat("WXYZ9876", 2000)), 0o644)
	_ = os.WriteFile(tiny, []byte("hi"), 0o644)

	cfg := config.DefaultConfig()
	res, err := Scan(context.Background(), []string{dir}, 1024, nil, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalGroups != 1 || len(res.Groups[0].Files) != 2 {
		t.Fatalf("expected 1 duplicate group with 2 files, got %+v", res)
	}

	// Attempt to delete BOTH copies -> must be rejected
	if _, err := Delete(res.Groups, []string{dup1, dup2}, "permanent", 1, cfg, `C:\App`, `C:\Data`); err == nil {
		t.Fatalf("expected keep-at-least-1-copy guard to fail")
	}

	// Delete 1 copy -> succeeds
	dRes, err := Delete(res.Groups, []string{dup2}, "permanent", 1, cfg, `C:\App`, `C:\Data`)
	if err != nil {
		t.Fatalf("expected delete of 1 copy to succeed, got %v", err)
	}
	if dRes.FilesRemoved != 1 {
		t.Fatalf("expected 1 file removed, got %d", dRes.FilesRemoved)
	}
	if _, err := os.Stat(dup1); err != nil {
		t.Errorf("expected dup1 to be preserved")
	}
	if _, err := os.Stat(dup2); !os.IsNotExist(err) {
		t.Errorf("expected dup2 to be deleted")
	}
}
