package software

import "testing"

func TestParseWingetUpgradeOutput(t *testing.T) {
	sample := "   - \r   \\ \rName                           Id                        Version   Available Source\r\n" +
		"-------------------------------------------------------------------------------------------\r\n" +
		"Google Chrome                  Google.Chrome             120.0.1   121.0.2   winget\r\n" +
		"Microsoft Visual Studio Code…  Microsoft.VisualStudioCo… 1.85.0    1.86.1    winget\r\n" +
		"2 upgrades available.\r\n"

	got := ParseWingetUpgradeOutput(sample)
	if len(got) != 2 {
		t.Fatalf("expected 2 updates, got %d: %+v", len(got), got)
	}
	if got[0].ID != "Google.Chrome" || got[0].Available != "121.0.2" {
		t.Errorf("unexpected row 0: %+v", got[0])
	}
	if got[1].Name != "Microsoft Visual Studio Code…" || got[1].Available != "1.86.1" {
		t.Errorf("unexpected row 1 (UTF-8 ellipsis): %+v", got[1])
	}

	turkishSample := "Ad                             Kimlik                    Sürüm     Kullanılabilir Kaynak\r\n" +
		"-------------------------------------------------------------------------------------------\r\n" +
		"Mozilla Firefox (x64 tr)       Mozilla.Firefox.tr        143.0.1   162.0.1        winget\r\n" +
		"1 yükseltme kullanılabilir.\r\n"

	gotTR := ParseWingetUpgradeOutput(turkishSample)
	if len(gotTR) != 1 || gotTR[0].ID != "Mozilla.Firefox.tr" || gotTR[0].Available != "162.0.1" {
		t.Fatalf("unexpected Turkish winget parse: %+v", gotTR)
	}
}

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		in       string
		wantExe  string
		wantArgs string
	}{
		{`"C:\Program Files\Smith & Co\uninst.exe" /S`, `C:\Program Files\Smith & Co\uninst.exe`, `/S`},
		{`MsiExec.exe /X{1234-5678}`, `MsiExec.exe`, `/X{1234-5678}`},
		{`C:\My Tools\uninstall.exe --quiet`, `C:\My Tools\uninstall.exe`, `--quiet`},
		{`"C:\App\uninst.exe"`, `C:\App\uninst.exe`, ``},
	}
	for _, tc := range cases {
		exe, args := SplitCommandLine(tc.in)
		if exe != tc.wantExe || args != tc.wantArgs {
			t.Errorf("SplitCommandLine(%q) = (%q, %q), want (%q, %q)", tc.in, exe, args, tc.wantExe, tc.wantArgs)
		}
	}
}
