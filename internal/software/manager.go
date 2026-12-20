package software

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"

	winreg "golang.org/x/sys/windows/registry"
)

// WingetUpdate represents an available software update parsed from winget upgrade.
type WingetUpdate struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Version   string `json:"version"`
	Available string `json:"available"`
	Source    string `json:"source"`
}

// DriverItem represents an installed PnP signed hardware driver.
type DriverItem struct {
	DeviceName  string `json:"deviceName"`
	Class       string `json:"class"`
	Version     string `json:"version"`
	Date        string `json:"date"`
	Provider    string `json:"provider"`
	AgeDays     int    `json:"ageDays"`
	IsOld       bool   `json:"isOld"`
}

// InstalledApp represents a program found in Windows Uninstall registry keys.
type InstalledApp struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Publisher       string `json:"publisher"`
	InstallDate     string `json:"installDate"`
	EstimatedBytes  int64  `json:"estimatedBytes"`
	UninstallString      string `json:"uninstallString"`
	QuietUninstallString string `json:"-"`
	QuietAvailable       bool   `json:"quietAvailable"`
	InstallLocation      string `json:"installLocation"`
}

// LeftoverFolder represents a candidate leftover folder for an uninstalled app.
type LeftoverFolder struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// DeepLeftovers aggregates candidate leftover folders, shortcuts, and registry keys.
type DeepLeftovers struct {
	Folders      []LeftoverFolder `json:"folders"`
	Shortcuts    []string         `json:"shortcuts"`
	RegistryKeys []string         `json:"registryKeys"`
}

// BatchUpdateResult summarizes a sequential batch winget upgrade.
type BatchUpdateResult struct {
	Updated []string          `json:"updated"`
	Failed  map[string]string `json:"failed"`
}

// Manager handles winget updates, installed apps, leftovers, and hardware drivers.
type Manager struct {
	mu           sync.RWMutex
	cachedUpdates []WingetUpdate
	lastCheckAt  time.Time
	appsByID     map[string]InstalledApp
}

// NewManager creates a software and driver manager.
func NewManager() *Manager {
	return &Manager{
		appsByID: make(map[string]InstalledApp),
	}
}

// CachedUpdatesCount returns the number of cached winget updates (-1 if never checked).
func (m *Manager) CachedUpdatesCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.lastCheckAt.IsZero() {
		return -1
	}
	return len(m.cachedUpdates)
}

// CachedUpdatesCountFiltered returns cached winget updates excluding ignored IDs (-1 if never checked).
func (m *Manager) CachedUpdatesCountFiltered(ignored []string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.lastCheckAt.IsZero() {
		return -1
	}
	ign := make(map[string]bool, len(ignored))
	for _, id := range ignored {
		ign[strings.ToLower(id)] = true
	}
	count := 0
	for _, u := range m.cachedUpdates {
		if !ign[strings.ToLower(u.ID)] {
			count++
		}
	}
	return count
}

// UpdateBatch sequentially updates multiple winget package IDs streaming logs and progress.
func (m *Manager) UpdateBatch(ctx context.Context, ids []string, progressFn func(pct int, msg string), logFn func(line string)) (*BatchUpdateResult, error) {
	res := &BatchUpdateResult{
		Updated: []string{},
		Failed:  make(map[string]string),
	}
	total := len(ids)
	for i, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if progressFn != nil && total > 0 {
			progressFn((i*100)/total, fmt.Sprintf("%s güncelleniyor (%d/%d)...", id, i+1, total))
		}
		if logFn != nil {
			logFn(fmt.Sprintf("=== %s güncelleniyor ===", id))
		}
		if err := m.UpdateApp(ctx, id, logFn); err != nil {
			res.Failed[id] = err.Error()
		} else {
			res.Updated = append(res.Updated, id)
		}
	}
	if len(res.Updated) > 0 {
		doneSet := make(map[string]bool, len(res.Updated))
		for _, id := range res.Updated {
			doneSet[strings.ToLower(id)] = true
		}
		m.mu.Lock()
		var kept []WingetUpdate
		for _, u := range m.cachedUpdates {
			if !doneSet[strings.ToLower(u.ID)] {
				kept = append(kept, u)
			}
		}
		m.cachedUpdates = kept
		m.mu.Unlock()
	}
	return res, nil
}

// ParseWingetUpgradeOutput parses locale-independent winget upgrade table output using rune column offsets.
func ParseWingetUpgradeOutput(raw string) []WingetUpdate {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	rawLines := strings.Split(norm, "\n")

	// Clean spinner updates separated by \r within a single line
	var lines []string
	for _, l := range rawLines {
		if idx := strings.LastIndex(l, "\r"); idx >= 0 {
			l = l[idx+1:]
		}
		lines = append(lines, l)
	}

	// Find the dashed separator line ("---------...") and the header line immediately above it
	sepIdx := -1
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if len(trimmed) >= 20 && strings.Count(trimmed, "-") >= 20 && strings.Trim(trimmed, "-") == "" {
			sepIdx = i
			break
		}
	}
	if sepIdx <= 0 {
		return []WingetUpdate{}
	}

	headerRunes := []rune(lines[sepIdx-1])
	// Detect column start positions: transitions from space (or index 0) to non-space in header
	var colStarts []int
	for i := 0; i < len(headerRunes); i++ {
		if headerRunes[i] != ' ' && (i == 0 || headerRunes[i-1] == ' ') {
			// Ensure at least 2 spaces before a new column (except col 0), or merge multi-word headers if single space
			if len(colStarts) == 0 || (i >= 2 && headerRunes[i-1] == ' ' && headerRunes[i-2] == ' ') {
				colStarts = append(colStarts, i)
			}
		}
	}
	if len(colStarts) < 4 {
		return []WingetUpdate{}
	}

	var updates []WingetUpdate
	for i := sepIdx + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Footer lines (e.g. "12 upgrades available." or "12 yükseltme kullanılabilir.")
		if !strings.Contains(trimmed, "  ") {
			break
		}
		r := []rune(line)
		if len(r) <= colStarts[1] {
			continue
		}
		sliceCol := func(col int) string {
			start := colStarts[col]
			if start >= len(r) {
				return ""
			}
			end := len(r)
			if col+1 < len(colStarts) && colStarts[col+1] < end {
				end = colStarts[col+1]
			}
			return strings.TrimSpace(string(r[start:end]))
		}

		name := sliceCol(0)
		id := sliceCol(1)
		ver := sliceCol(2)
		avail := sliceCol(3)
		src := ""
		if len(colStarts) >= 5 {
			src = sliceCol(4)
		} else if fields := strings.Fields(avail); len(fields) >= 2 {
			avail = fields[0]
			src = fields[1]
		}
		// Skip truncated header/footer lines or empty IDs
		if name == "" || id == "" || avail == "" || strings.Contains(id, " ") {
			continue
		}
		updates = append(updates, WingetUpdate{
			Name:      name,
			ID:        id,
			Version:   ver,
			Available: avail,
			Source:    src,
		})
	}
	if updates == nil {
		updates = []WingetUpdate{}
	}
	return updates
}

// CheckUpdates runs winget upgrade and returns available package updates.
func (m *Manager) CheckUpdates(ctx context.Context) ([]WingetUpdate, error) {
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	// Force UTF-8 codepage so winget outputs clean UTF-8
	cmd := safety.NewHiddenCmd(cctx, "cmd.exe", "/C", "chcp 65001 >nul && winget upgrade --disable-interactivity --accept-source-agreements")
	out, err := cmd.CombinedOutput()
	text := string(out)
	if !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	parsed := ParseWingetUpgradeOutput(text)
	// Note: winget returns non-zero when no upgrades or partial source warnings; only error if winget binary missing
	if err != nil && len(parsed) == 0 && strings.Contains(strings.ToLower(text), "not recognized") {
		return nil, errors.New("winget sistemde bulunamadı")
	}

	m.mu.Lock()
	m.cachedUpdates = parsed
	m.lastCheckAt = time.Now()
	m.mu.Unlock()
	return parsed, nil
}

// UpdateApp runs winget upgrade for a single package ID, streaming progress lines.
func (m *Manager) UpdateApp(ctx context.Context, id string, logFn func(line string)) error {
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, " &|;<>") {
		return errors.New("geçersiz paket kimliği")
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(cctx, "winget", "upgrade", "--id", id, "--exact", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && logFn != nil {
			logFn(line)
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("güncelleme tamamlanamadı: %w", err)
	}
	return nil
}

// ListDrivers queries signed hardware drivers for key device classes via PowerShell CIM.
func (m *Manager) ListDrivers(ctx context.Context) ([]DriverItem, error) {
	cctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	script := `Get-CimInstance Win32_PnPSignedDriver | Where-Object {
		$_.DeviceName -and $_.DeviceClass -in @('DISPLAY','MEDIA','NET','SCSIADAPTER','DISKDRIVE','USB','BLUETOOTH','HIDCLASS')
	} | Select-Object DeviceName, DeviceClass, DriverVersion, DriverProviderName, @{N='DateStr';E={ if ($_.DriverDate) { $_.DriverDate.ToString('yyyy-MM-dd') } else { '' } }} | ConvertTo-Json -Compress`

	raw, err := safety.RunPowerShellJSON(cctx, script)
	if err != nil {
		return nil, err
	}
	type psDriver struct {
		DeviceName         string `json:"DeviceName"`
		DeviceClass        string `json:"DeviceClass"`
		DriverVersion      string `json:"DriverVersion"`
		DriverProviderName string `json:"DriverProviderName"`
		DateStr            string `json:"DateStr"`
	}
	rows, err := safety.DecodePSArray[psDriver](raw)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	var out []DriverItem
	now := time.Now()
	for _, r := range rows {
		key := r.DeviceName + "|" + r.DriverVersion
		if seen[key] {
			continue
		}
		seen[key] = true
		ageDays := 0
		if r.DateStr != "" {
			if t, err := time.Parse("2006-01-02", r.DateStr); err == nil {
				ageDays = int(now.Sub(t).Hours() / 24)
			}
		}
		out = append(out, DriverItem{
			DeviceName: r.DeviceName,
			Class:      r.DeviceClass,
			Version:    r.DriverVersion,
			Date:       r.DateStr,
			Provider:   r.DriverProviderName,
			AgeDays:    ageDays,
			IsOld:      ageDays > 730,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsOld != out[j].IsOld {
			return out[i].IsOld
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	if out == nil {
		out = []DriverItem{}
	}
	return out, nil
}

// CheckWindowsUpdateDrivers searches Windows Update COM API for pending driver updates (read-only).
func (m *Manager) CheckWindowsUpdateDrivers(ctx context.Context) ([]map[string]string, error) {
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	script := `
$session = New-Object -ComObject Microsoft.Update.Session
$searcher = $session.CreateUpdateSearcher()
$res = $searcher.Search("IsInstalled=0 and Type='Driver'")
$res.Updates | ForEach-Object {
  [PSCustomObject]@{ title = $_.Title; driverClass = [string]$_.DriverClass; ver = [string]$_.DriverVerDate }
} | ConvertTo-Json -Compress`
	raw, err := safety.RunPowerShellJSON(cctx, script)
	if err != nil {
		return nil, err
	}
	return safety.DecodePSArray[map[string]string](raw)
}

// ListInstalledApps reads installed desktop apps from Windows Uninstall registry keys instantaneously.
func (m *Manager) ListInstalledApps() []InstalledApp {
	roots := []struct {
		root winreg.Key
		path string
	}{
		{winreg.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{winreg.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{winreg.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
	}

	seen := make(map[string]bool)
	var apps []InstalledApp

	for _, r := range roots {
		k, err := winreg.OpenKey(r.root, r.path, winreg.READ)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		for _, sub := range subs {
			sk, err := winreg.OpenKey(k, sub, winreg.READ)
			if err != nil {
				continue
			}
			sysComp, _, _ := sk.GetIntegerValue("SystemComponent")
			parent, _, _ := sk.GetStringValue("ParentKeyName")
			name, _, _ := sk.GetStringValue("DisplayName")
			ver, _, _ := sk.GetStringValue("DisplayVersion")
			pub, _, _ := sk.GetStringValue("Publisher")
			date, _, _ := sk.GetStringValue("InstallDate")
			sizeKB, _, _ := sk.GetIntegerValue("EstimatedSize")
			uninst, _, _ := sk.GetStringValue("UninstallString")
			quiet, _, _ := sk.GetStringValue("QuietUninstallString")
			loc, _, _ := sk.GetStringValue("InstallLocation")
			sk.Close()

			name = strings.TrimSpace(name)
			if sysComp == 1 || parent != "" || name == "" || (uninst == "" && quiet == "") {
				continue
			}
			dedupKey := strings.ToLower(name + "|" + ver)
			if seen[dedupKey] {
				continue
			}
			seen[dedupKey] = true

			h := sha1.Sum([]byte(r.path + "\\" + sub))
			id := "app_" + hex.EncodeToString(h[:6])
			cmdStr := uninst
			if cmdStr == "" {
				cmdStr = quiet
			}
			apps = append(apps, InstalledApp{
				ID:              id,
				Name:            name,
				Version:         ver,
				Publisher:       pub,
				InstallDate:     date,
				EstimatedBytes:  int64(sizeKB) * 1024,
				UninstallString:      cmdStr,
				QuietUninstallString: quiet,
				QuietAvailable:       quiet != "",
				InstallLocation:      loc,
			})
		}
		k.Close()
	}

	sort.Slice(apps, func(i, j int) bool {
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})

	m.mu.Lock()
	m.appsByID = make(map[string]InstalledApp, len(apps))
	for _, a := range apps {
		m.appsByID[a.ID] = a
	}
	m.mu.Unlock()
	if apps == nil {
		apps = []InstalledApp{}
	}
	return apps
}

// SplitCommandLine separates an executable path from arguments safely without cmd.exe shell parsing.
func SplitCommandLine(cmdStr string) (exe, args string) {
	s := strings.TrimSpace(cmdStr)
	if s == "" {
		return "", ""
	}
	if strings.HasPrefix(s, `"`) {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			exe = s[1 : 1+end]
			args = strings.TrimSpace(s[2+end:])
			return exe, args
		}
		return strings.Trim(s, `"`), ""
	}
	// Handle unquoted paths with spaces ending in .exe/.msi/.bat/.cmd
	lower := strings.ToLower(s)
	for _, ext := range []string{".exe", ".msi", ".bat", ".cmd"} {
		if idx := strings.Index(lower, ext); idx > 0 {
			after := idx + len(ext)
			if after == len(s) || s[after] == ' ' || s[after] == '\t' {
				return strings.TrimSpace(s[:after]), strings.TrimSpace(s[after:])
			}
		}
	}
	if sp := strings.IndexAny(s, " \t"); sp > 0 {
		return strings.TrimSpace(s[:sp]), strings.TrimSpace(s[sp+1:])
	}
	return s, ""
}

// UninstallApp launches the official Windows uninstaller directly via ShellExecute (quietly if requested and supported).
func (m *Manager) UninstallApp(id string, quiet bool) (InstalledApp, error) {
	m.mu.RLock()
	app, ok := m.appsByID[id]
	m.mu.RUnlock()
	if !ok {
		return InstalledApp{}, errors.New("uygulama bulunamadı; listeyi yenileyin")
	}
	cmdStr := app.UninstallString
	if quiet && strings.TrimSpace(app.QuietUninstallString) != "" {
		cmdStr = app.QuietUninstallString
	}
	exe, args := SplitCommandLine(cmdStr)
	if exe == "" {
		return app, errors.New("kaldırma komutu ayrıştırılamadı")
	}
	if err := winapi.LaunchProcess(exe, args); err != nil {
		return app, err
	}
	return app, nil
}

// ScanDeepLeftovers searches folders, Desktop/Start Menu shortcuts, and exact HKCU\Software keys.
func (m *Manager) ScanDeepLeftovers(appName, publisher string) DeepLeftovers {
	folders := m.ScanLeftovers(appName, publisher)
	res := DeepLeftovers{
		Folders:      folders,
		Shortcuts:    []string{},
		RegistryKeys: []string{},
	}

	tok := strings.ToLower(strings.TrimSpace(appName))
	for _, drop := range []string{"(64-bit)", "(32-bit)", "x64", "x86", "inc.", "llc", "corp.", "corporation", "ltd."} {
		tok = strings.ReplaceAll(tok, drop, "")
	}
	tok = strings.TrimSpace(tok)
	if len(tok) < 4 {
		return res
	}

	// Scan matching .lnk shortcuts on Desktop & Start Menu
	var lnkRoots []string
	if up := os.Getenv("USERPROFILE"); up != "" {
		lnkRoots = append(lnkRoots, filepath.Join(up, "Desktop"))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		lnkRoots = append(lnkRoots, filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	for _, root := range lnkRoots {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			low := strings.ToLower(d.Name())
			if strings.HasSuffix(low, ".lnk") && strings.Contains(low, tok) {
				res.Shortcuts = append(res.Shortcuts, p)
			}
			return nil
		})
	}

	// Check exact HKCU\Software\<Name> key (never delete automatically; inspect-only)
	blockedKeys := map[string]bool{
		"microsoft": true, "windows": true, "classes": true, "policies": true,
		"cleanpulse": true, "google": true, "mozilla": true,
	}
	if k, err := winreg.OpenKey(winreg.CURRENT_USER, `Software`, winreg.READ); err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		for _, sub := range subs {
			low := strings.ToLower(strings.TrimSpace(sub))
			if len(low) < 5 || blockedKeys[low] {
				continue
			}
			if low == tok {
				res.RegistryKeys = append(res.RegistryKeys, `HKCU\Software\`+sub)
			}
		}
		_ = k.Close()
	}
	return res
}

// ScanLeftovers searches %APPDATA%, %LOCALAPPDATA%, and %ProgramData% for likely leftover folders of an app.
func (m *Manager) ScanLeftovers(appName, publisher string) []LeftoverFolder {
	cleanToken := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		for _, drop := range []string{"(64-bit)", "(32-bit)", "x64", "x86", "inc.", "llc", "corp.", "corporation", "ltd."} {
			s = strings.ReplaceAll(s, drop, "")
		}
		return strings.TrimSpace(s)
	}
	appTok := cleanToken(appName)
	if len(appTok) < 4 {
		return []LeftoverFolder{}
	}
	firstWord := strings.Fields(appTok)[0]

	roots := []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramData")}
	blocked := map[string]bool{
		"microsoft": true, "windows": true, "packages": true, "temp": true,
		"cleanpulse": true, "programs": true, "common": true, "google": true,
	}

	var out []LeftoverFolder
	for _, root := range roots {
		if root == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if blocked[low] || len(low) < 4 {
				continue
			}
			if low == appTok || strings.Contains(low, appTok) || (len(firstWord) >= 5 && low == firstWord) {
				full := filepath.Join(root, e.Name())
				if !safety.IsReparsePoint(full) {
					sz := quickDirSize(full)
					out = append(out, LeftoverFolder{Path: full, Size: sz})
				}
			}
		}
	}
	if out == nil {
		out = []LeftoverFolder{}
	}
	return out
}

func quickDirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && safety.IsReparsePoint(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}
