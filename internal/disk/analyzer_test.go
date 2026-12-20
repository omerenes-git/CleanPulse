package disk

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"cleanpulse/internal/config"
)

func TestAnalyzeDevFoldersAndEmptyFolders(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "myapp")
	nm := filepath.Join(proj, "node_modules")
	nestedNm := filepath.Join(nm, "pkg", "node_modules")
	emptyDir := filepath.Join(root, "empty_folder")

	_ = os.MkdirAll(nestedNm, 0o755)
	_ = os.MkdirAll(emptyDir, 0o755)

	// Write 6 MB file inside node_modules
	big := make([]byte, 6*1024*1024)
	_ = os.WriteFile(filepath.Join(nm, "bundle.bin"), big, 0o644)
	_ = os.WriteFile(filepath.Join(nestedNm, "sub.bin"), big, 0o644)

	cfg := config.DefaultConfig()
	res, err := Analyze(context.Background(), root, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalSize < 12*1024*1024 {
		t.Fatalf("expected at least 12 MB total size, got %d", res.TotalSize)
	}
	// Should detect outer node_modules once, not double-report nested node_modules
	if len(res.DevFolders) != 1 || res.DevFolders[0].Path != nm {
		t.Fatalf("expected 1 DevFolder (%s), got %+v", nm, res.DevFolders)
	}

	empties, err := FindEmptyFolders(context.Background(), root, cfg, `C:\App`, `C:\Data`)
	if err != nil {
		t.Fatal(err)
	}
	if len(empties) != 1 || empties[0] != emptyDir {
		t.Fatalf("expected 1 empty folder (%s), got %+v", emptyDir, empties)
	}
}
