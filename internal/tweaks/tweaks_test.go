package tweaks

import (
	"context"
	"testing"
)

func TestTweaksAndAppxAllowlistSafety(t *testing.T) {
	items := ListTweaks()
	if len(items) < 8 {
		t.Fatalf("expected at least 8 tweaks, got %d", len(items))
	}

	// Critical Store apps MUST NEVER be allowed to be uninstalled
	for _, critical := range []string{
		"Microsoft.WindowsStore",
		"Microsoft.DesktopAppInstaller",
		"Microsoft.Windows.Photos",
		"Microsoft.WindowsTerminal",
		"Microsoft.WindowsCalculator",
		"Microsoft.WindowsNotepad",
		"Microsoft.SecHealthUI",
	} {
		if IsRemovableAppxAllowed(critical) {
			t.Errorf("critical app %q must NOT be removable", critical)
		}
		if err := RemoveAppx(context.Background(), "FakePkg_1.0", critical); err == nil {
			t.Errorf("expected RemoveAppx to refuse %q", critical)
		}
	}

	if !IsRemovableAppxAllowed("Microsoft.BingNews") {
		t.Errorf("expected optional app Microsoft.BingNews to be allowlisted")
	}
}
