package safety

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	fileAttributeOffline            = 0x1000
	fileAttributeRecallOnOpen       = 0x00040000
	fileAttributeRecallOnDataAccess = 0x00400000
)

var (
	ErrEmptyPath      = errors.New("boş dosya yolu")
	ErrRelativePath   = errors.New("yalnızca mutlak dosya yollarına izin verilir")
	ErrProtectedPath  = errors.New("sistem açısından kritik korumalı konum silinemez")
	ErrExcludedPath   = errors.New("konum kullanıcı hariç tutma listesinde")
	ErrOutsideRoot    = errors.New("dosya izin verilen temizlik kök dizini dışında")
	ErrReparsePoint   = errors.New("sembolik bağlantı veya birleşim noktası (reparse point) atlandı")
	ErrCriticalProc   = errors.New("kritik Windows sistem işlemi sonlandırılamaz")
)

// NormalizePath cleans a Windows path for case-insensitive comparison.
func NormalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = filepath.Clean(p)
	p = strings.ToLower(p)
	// Keep trailing backslash only on drive root like "c:\"
	if len(p) > 3 {
		p = strings.TrimRight(p, `\/`)
	} else if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return p
}

// IsUnderDir returns true if child == parent or child is nested inside parent.
func IsUnderDir(child, parent string) bool {
	c := NormalizePath(child)
	p := NormalizePath(parent)
	if c == "" || p == "" {
		return false
	}
	if c == p {
		return true
	}
	if strings.HasSuffix(p, `\`) {
		return strings.HasPrefix(c, p)
	}
	return strings.HasPrefix(c, p+`\`)
}

// IsStrictlyUnderDir returns true if child is strictly inside parent (never equal to parent).
func IsStrictlyUnderDir(child, parent string) bool {
	c := NormalizePath(child)
	p := NormalizePath(parent)
	if c == "" || p == "" || c == p {
		return false
	}
	if strings.HasSuffix(p, `\`) {
		return strings.HasPrefix(c, p)
	}
	return strings.HasPrefix(c, p+`\`)
}

func protectedExactPaths(appDir, dataDir string) []string {
	var list []string
	add := func(p string) {
		if n := NormalizePath(p); n != "" {
			list = append(list, n)
		}
	}

	sysDrive := os.Getenv("SystemDrive")
	if sysDrive == "" {
		sysDrive = "C:"
	}
	winDir := os.Getenv("SystemRoot")
	if winDir == "" {
		winDir = sysDrive + `\Windows`
	}

	add(sysDrive + `\`)
	add(winDir)
	add(filepath.Join(winDir, "System32"))
	add(filepath.Join(winDir, "SysWOW64"))
	add(filepath.Join(winDir, "WinSxS"))
	add(filepath.Join(winDir, "Boot"))
	add(filepath.Join(winDir, "Fonts"))
	add(sysDrive + `\Program Files`)
	add(sysDrive + `\Program Files (x86)`)
	add(sysDrive + `\ProgramData`)
	add(sysDrive + `\Users`)
	add(sysDrive + `\Recovery`)
	add(sysDrive + `\$Recycle.Bin`)
	add(sysDrive + `\System Volume Information`)

	if up := os.Getenv("USERPROFILE"); up != "" {
		add(up)
		add(filepath.Join(up, "Desktop"))
		add(filepath.Join(up, "Documents"))
		add(filepath.Join(up, "Downloads"))
		add(filepath.Join(up, "Pictures"))
		add(filepath.Join(up, "Videos"))
		add(filepath.Join(up, "Music"))
		add(filepath.Join(up, "OneDrive"))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		add(ad)
	}
	if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
		add(lad)
	}
	if appDir != "" {
		add(appDir)
	}
	if dataDir != "" {
		add(dataDir)
	}
	return list
}

func criticalSystemSubtrees() []string {
	sysDrive := os.Getenv("SystemDrive")
	if sysDrive == "" {
		sysDrive = "C:"
	}
	winDir := os.Getenv("SystemRoot")
	if winDir == "" {
		winDir = sysDrive + `\Windows`
	}
	return []string{
		filepath.Join(winDir, "System32"),
		filepath.Join(winDir, "SysWOW64"),
		filepath.Join(winDir, "WinSxS"),
		filepath.Join(winDir, "Boot"),
		filepath.Join(winDir, "SystemApps"),
		sysDrive + `\Recovery`,
		sysDrive + `\$Recycle.Bin`,
		sysDrive + `\System Volume Information`,
		sysDrive + `\Program Files`,
		sysDrive + `\Program Files (x86)`,
	}
}

// IsProtectedPath reports whether p is an exact protected OS, profile, or app directory.
func IsProtectedPath(p, appDir, dataDir string) bool {
	np := NormalizePath(p)
	if np == "" {
		return true
	}
	// Any drive root like "d:\" is protected
	if len(np) == 3 && np[1] == ':' && np[2] == '\\' {
		return true
	}
	for _, prot := range protectedExactPaths(appDir, dataDir) {
		if np == prot {
			return true
		}
	}
	if appDir != "" && IsUnderDir(np, appDir) {
		return true
	}
	if dataDir != "" && IsUnderDir(np, dataDir) {
		return true
	}
	return false
}

// IsExcluded checks whether path matches any exact path, directory prefix, or glob exclusion.
func IsExcluded(p string, exclusions []string) bool {
	np := NormalizePath(p)
	if np == "" {
		return true
	}
	base := strings.ToLower(filepath.Base(np))
	for _, raw := range exclusions {
		ex := strings.TrimSpace(raw)
		if ex == "" {
			continue
		}
		exLower := strings.ToLower(ex)
		// Glob pattern like "*.db" or "important*"
		if strings.ContainsAny(exLower, "*?") {
			if ok, _ := filepath.Match(exLower, base); ok {
				return true
			}
			if ok, _ := filepath.Match(NormalizePath(exLower), np); ok {
				return true
			}
			continue
		}
		if IsUnderDir(np, exLower) {
			return true
		}
	}
	return false
}

// IsReparsePoint returns true if path is a Windows symlink, junction, or reparse point.
func IsReparsePoint(p string) bool {
	ptr, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// IsCloudPlaceholder returns true if the file is a cloud-only placeholder (OneDrive/Google Drive)
// so scanning/hashing does not trigger a network download.
func IsCloudPlaceholder(p string) bool {
	ptr, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	mask := uint32(fileAttributeOffline | fileAttributeRecallOnOpen | fileAttributeRecallOnDataAccess)
	return attrs&mask != 0
}

// CanDeleteUserPath validates a user-initiated deletion (Disk Analyzer, Duplicates, Shredder).
func CanDeleteUserPath(p string, exclusions []string, appDir, dataDir string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return ErrEmptyPath
	}
	if !filepath.IsAbs(p) {
		return ErrRelativePath
	}
	if IsProtectedPath(p, appDir, dataDir) {
		return ErrProtectedPath
	}
	for _, tree := range criticalSystemSubtrees() {
		if IsUnderDir(p, tree) {
			return ErrProtectedPath
		}
	}
	if IsExcluded(p, exclusions) {
		return ErrExcludedPath
	}
	return nil
}

// CanDeleteRulePath validates an automated rule-based deletion.
func CanDeleteRulePath(p string, allowedRoots, exclusions []string, appDir, dataDir string) error {
	if err := CanDeleteUserPath(p, exclusions, appDir, dataDir); err != nil {
		return err
	}
	if IsReparsePoint(p) {
		return ErrReparsePoint
	}
	if len(allowedRoots) == 0 {
		return ErrOutsideRoot
	}
	inside := false
	for _, root := range allowedRoots {
		if IsStrictlyUnderDir(p, root) {
			inside = true
			break
		}
	}
	if !inside {
		return ErrOutsideRoot
	}
	return nil
}

var criticalProcesses = map[string]bool{
	"system":                    true,
	"registry":                  true,
	"memory compression":        true,
	"smss.exe":                  true,
	"csrss.exe":                 true,
	"wininit.exe":               true,
	"services.exe":              true,
	"lsass.exe":                 true,
	"lsaiso.exe":                true,
	"winlogon.exe":              true,
	"dwm.exe":                   true,
	"svchost.exe":               true,
	"msmpeng.exe":               true,
	"nissrv.exe":                true,
	"securityhealthservice.exe": true,
	"securityhealthsystray.exe": true,
	"audiodg.exe":               true,
	"fontdrvhost.exe":           true,
	"explorer.exe":              true,
	"sihost.exe":                true,
	"ctfmon.exe":                true,
	"taskhostw.exe":             true,
	"runtimebroker.exe":         true,
	"cleanpulse.exe":            true,
	"idle":                      true,
	"system idle process":       true,
}

// IsCriticalProcess prevents killing or throttling core Windows processes or CleanPulse itself.
func IsCriticalProcess(exeName string) bool {
	name := strings.ToLower(strings.TrimSpace(exeName))
	if name == "" {
		return true
	}
	return criticalProcesses[name]
}

// DecodePSArray decodes PowerShell ConvertTo-Json output which may be empty, a single object {...}, or an array [...].
func DecodePSArray[T any](raw []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []T{}, nil
	}
	if trimmed[0] == '[' {
		var items []T
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		if items == nil {
			items = []T{}
		}
		return items, nil
	}
	if trimmed[0] == '{' {
		var single T
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, err
		}
		return []T{single}, nil
	}
	return nil, fmt.Errorf("beklenmeyen JSON çıktısı: %s", string(trimmed[:min(len(trimmed), 64)]))
}

// NewHiddenCmd creates an exec.Cmd with no visible console window.
func NewHiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// RunPowerShellJSON executes a PowerShell snippet silently with UTF-8 output encoding.
func RunPowerShellJSON(ctx context.Context, script string) ([]byte, error) {
	wrapped := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $ProgressPreference = 'SilentlyContinue'; " + script
	cmd := NewHiddenCmd(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", wrapped)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, errMsg)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}
