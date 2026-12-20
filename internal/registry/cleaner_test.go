package registry

import (
	"context"
	"testing"
	"unicode/utf16"
)

func TestExtractExecutablePath(t *testing.T) {
	fixed := map[byte]bool{'C': true, 'D': true}
	cases := []struct {
		in   string
		want string
	}{
		{`"C:\Program Files\App\app.exe" --silent`, `C:\Program Files\App\app.exe`},
		{`D:\Tools\helper.exe /tray`, `D:\Tools\helper.exe`},
		{`@shell32.dll,-1234`, ``},
		{`E:\UsbApp\run.exe`, ``}, // E is not fixed
		{`just-a-word`, ``},
	}
	for _, tc := range cases {
		if got := ExtractExecutablePath(tc.in, fixed); got != tc.want {
			t.Errorf("ExtractExecutablePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStripRegHeaderAndRestoreValidation(t *testing.T) {
	txt := "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Test]\r\n"
	u16 := utf16.Encode([]rune(txt))
	raw := []byte{0xFF, 0xFE}
	for _, v := range u16 {
		raw = append(raw, byte(v), byte(v>>8))
	}

	stripped := StripRegHeaderUTF16LE(raw)
	if len(stripped) >= 2 && stripped[0] == 0xFF && stripped[1] == 0xFE {
		t.Errorf("expected BOM to be stripped")
	}

	c := NewCleaner(t.TempDir())
	if err := c.RestoreBackup(context.Background(), `..\..\evil.reg`); err == nil {
		t.Errorf("expected path traversal rejection")
	}
	if err := c.RestoreBackup(context.Background(), `not-a-reg.txt`); err == nil {
		t.Errorf("expected non-.reg extension rejection")
	}
}
