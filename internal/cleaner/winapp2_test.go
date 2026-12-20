package cleaner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseWinapp2AndSafetyFirewall(t *testing.T) {
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "MyApp", "Cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ini := `
[MyTestApp *]
LangSecRef=3021
DetectFile=` + filepath.Join(tmp, "MyApp") + `
FileKey1=` + cacheDir + `|*.log;*.tmp|RECURSE
ExcludeKey1=FILE|` + cacheDir + `|keep.log
RegKey1=HKCU\Software\MyTestApp\ShouldBeIgnored

[BlockedSystemApp *]
DetectFile=` + filepath.Join(tmp, "MyApp") + `
FileKey1=C:\Windows\System32|*.dll|RECURSE

[BlockedPasswordsApp *]
DetectFile=` + filepath.Join(tmp, "MyApp") + `
FileKey1=` + cacheDir + `|Login Data;Bookmarks

[NotInstalledApp *]
DetectFile=C:\DefinitelyDoesNotExist_XYZ_12345
FileKey1=` + cacheDir + `|*
`

	rules, total := ParseWinapp2(ini, `C:\DummyApp`, `C:\DummyData`)
	if total != 4 {
		t.Fatalf("expected 4 total sections, got %d", total)
	}
	if len(rules) != 1 {
		t.Fatalf("expected only 1 safe detected rule, got %d: %+v", len(rules), rules)
	}
	r := rules[0]
	if r.Name != "MyTestApp" || r.Category != "Topluluk (Winapp2)" {
		t.Errorf("unexpected rule metadata: %+v", r)
	}
	if r.Risk != RiskCaution || r.DefaultChecked {
		t.Errorf("expected community rule to be opt-in caution")
	}
	if len(r.Targets) != 2 {
		t.Fatalf("expected 2 targets (*.log and *.tmp), got %+v", r.Targets)
	}
	if r.Targets[0].NonRecursive {
		t.Errorf("expected RECURSE target to have NonRecursive=false")
	}
	if len(r.ExcludePatterns) != 1 || filepath.Base(r.ExcludePatterns[0]) != "keep.log" {
		t.Fatalf("expected ExcludePatterns to include keep.log, got %+v", r.ExcludePatterns)
	}
}
