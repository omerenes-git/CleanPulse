package safety

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAndProtectedPaths(t *testing.T) {
	if got := NormalizePath(`C:\Windows\System32\`); got != `c:\windows\system32` {
		t.Fatalf("unexpected normalize: %q", got)
	}
	if got := NormalizePath(`C:\`); got != `c:\` {
		t.Fatalf("unexpected drive root normalize: %q", got)
	}

	appDir := `C:\Tools\CleanPulse`
	dataDir := `C:\Users\Test\AppData\Local\CleanPulse`

	protected := []string{
		`C:\`,
		`D:\`,
		`C:\Windows`,
		`C:\Windows\System32`,
		`C:\Program Files`,
		os.Getenv("USERPROFILE"),
		appDir,
		filepath.Join(dataDir, "backups"),
	}
	for _, p := range protected {
		if p == "" {
			continue
		}
		if err := CanDeleteUserPath(p, nil, appDir, dataDir); err == nil {
			t.Errorf("expected protected error for %q, got nil", p)
		}
	}

	if err := CanDeleteUserPath(`relative\file.txt`, nil, appDir, dataDir); err == nil {
		t.Errorf("expected relative path rejection")
	}
}

func TestExclusions(t *testing.T) {
	excls := []string{`*.sqlite`, `C:\Work\Important`}
	if !IsExcluded(`C:\Users\Test\AppData\data.SQLITE`, excls) {
		t.Errorf("expected glob exclusion to match")
	}
	if !IsExcluded(`C:\Work\Important\doc.txt`, excls) {
		t.Errorf("expected folder prefix exclusion to match")
	}
	if IsExcluded(`C:\Work\Temp\cache.tmp`, excls) {
		t.Errorf("did not expect non-matching path to be excluded")
	}
}

func TestDecodePSArray(t *testing.T) {
	type item struct {
		Name string `json:"Name"`
	}

	empty, err := DecodePSArray[item]([]byte("  \r\n "))
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice, got %v, err=%v", empty, err)
	}

	single, err := DecodePSArray[item]([]byte("\xEF\xBB\xBF{\"Name\":\"One\"}"))
	if err != nil || len(single) != 1 || single[0].Name != "One" {
		t.Fatalf("expected 1 item, got %v, err=%v", single, err)
	}

	multi, err := DecodePSArray[item]([]byte(`[{"Name":"A"},{"Name":"B"}]`))
	if err != nil || len(multi) != 2 || multi[1].Name != "B" {
		t.Fatalf("expected 2 items, got %v, err=%v", multi, err)
	}
}

func TestIsCriticalProcess(t *testing.T) {
	for _, p := range []string{"lsass.exe", "CSRSS.EXE", "svchost.exe", "CleanPulse.exe", "explorer.exe"} {
		if !IsCriticalProcess(p) {
			t.Errorf("expected %q to be critical", p)
		}
	}
	if IsCriticalProcess("discord.exe") {
		t.Errorf("discord.exe should not be critical")
	}
}
