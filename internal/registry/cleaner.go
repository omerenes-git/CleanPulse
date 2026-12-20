package registry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"

	winreg "golang.org/x/sys/windows/registry"
)

// Issue represents one conservative orphaned Windows Registry entry.
type Issue struct {
	ID            string `json:"id"`
	Category      string `json:"category"`
	Hive          string `json:"hive"`      // "HKCU" or "HKLM"
	KeyPath       string `json:"keyPath"`   // relative path under Hive
	ValueName     string `json:"valueName"` // empty if deleting the whole subkey
	DeleteKey     bool   `json:"deleteKey"` // true -> delete KeyPath itself; false -> delete ValueName
	TargetMissing string `json:"targetMissing"`
	Reason        string `json:"reason"`
	RequiresAdmin bool   `json:"requiresAdmin"`
}

// BackupInfo describes a saved .reg backup file.
type BackupInfo struct {
	Filename  string `json:"filename"`
	Timestamp string `json:"timestamp"`
	Size      int64  `json:"size"`
}

// CleanResult summarizes a registry cleaning run.
type CleanResult struct {
	RemovedCount int      `json:"removedCount"`
	SkippedCount int      `json:"skippedCount"`
	BackupFile   string   `json:"backupFile"`
	Errors       []string `json:"errors"`
}

// Cleaner scans and safely cleans conservative registry orphans with mandatory .reg backups.
type Cleaner struct {
	backupsDir string

	mu     sync.RWMutex
	issues map[string]Issue
}

// NewCleaner creates a registry cleaner storing backups in backupsDir.
func NewCleaner(backupsDir string) *Cleaner {
	_ = os.MkdirAll(backupsDir, 0o755)
	return &Cleaner{
		backupsDir: backupsDir,
		issues:     make(map[string]Issue),
	}
}

// ExtractExecutablePath extracts a local fixed-drive executable/file path from a command string.
func ExtractExecutablePath(raw string, fixedDrives map[byte]bool) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "@") {
		return ""
	}
	s = winapi.ExpandEnv(s)
	s = strings.TrimSpace(s)

	var candidate string
	if strings.HasPrefix(s, `"`) {
		end := strings.Index(s[1:], `"`)
		if end <= 0 {
			return ""
		}
		candidate = s[1 : 1+end]
	} else {
		// Look for first occurrence of .exe/.dll/.bat/.cmd/.msi/.lnk or space split
		lower := strings.ToLower(s)
		found := false
		for _, ext := range []string{".exe", ".dll", ".bat", ".cmd", ".msi", ".cpl"} {
			if idx := strings.Index(lower, ext); idx > 0 {
				after := idx + len(ext)
				if after == len(s) || s[after] == ' ' || s[after] == '\t' || s[after] == ',' {
					candidate = s[:after]
					found = true
					break
				}
			}
		}
		if !found {
			fields := strings.Fields(s)
			if len(fields) > 0 {
				candidate = fields[0]
			}
		}
	}

	candidate = strings.TrimSpace(candidate)
	if len(candidate) < 4 || candidate[1] != ':' || (candidate[2] != '\\' && candidate[2] != '/') {
		return ""
	}
	drv := byte(strings.ToUpper(candidate[:1])[0])
	if !fixedDrives[drv] {
		return ""
	}
	return filepath.Clean(candidate)
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Scan inspects conservative registry locations for entries referencing missing local executables/files.
func (c *Cleaner) Scan(ctx context.Context) ([]Issue, error) {
	fixed := winapi.GetFixedDriveLetters()
	var found []Issue
	seq := 0
	nextID := func() string {
		seq++
		return fmt.Sprintf("reg_%d", seq)
	}

	// 1. HKCU App Paths
	if k, err := winreg.OpenKey(winreg.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\App Paths`, winreg.READ); err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		for _, sub := range names {
			if ctx.Err() != nil {
				break
			}
			sk, err := winreg.OpenKey(k, sub, winreg.READ)
			if err != nil {
				continue
			}
			val, _, err := sk.GetStringValue("")
			sk.Close()
			if err != nil {
				continue
			}
			exe := ExtractExecutablePath(val, fixed)
			if exe != "" && !pathExists(exe) {
				found = append(found, Issue{
					ID:            nextID(),
					Category:      "Uygulama Yolları (App Paths)",
					Hive:          "HKCU",
					KeyPath:       `Software\Microsoft\Windows\CurrentVersion\App Paths\` + sub,
					DeleteKey:     true,
					TargetMissing: exe,
					Reason:        "Kayıtlı uygulama dosyası artık diskte bulunmuyor.",
				})
			}
		}
		k.Close()
	}

	// 2. HKCU Run & RunOnce
	for _, runKey := range []string{
		`Software\Microsoft\Windows\CurrentVersion\Run`,
		`Software\Microsoft\Windows\CurrentVersion\RunOnce`,
	} {
		if k, err := winreg.OpenKey(winreg.CURRENT_USER, runKey, winreg.READ); err == nil {
			vals, _ := k.ReadValueNames(-1)
			for _, vn := range vals {
				if ctx.Err() != nil {
					break
				}
				val, _, err := k.GetStringValue(vn)
				if err != nil {
					continue
				}
				exe := ExtractExecutablePath(val, fixed)
				if exe != "" && !pathExists(exe) {
					found = append(found, Issue{
						ID:            nextID(),
						Category:      "Eski Başlangıç Girdisi",
						Hive:          "HKCU",
						KeyPath:       runKey,
						ValueName:     vn,
						DeleteKey:     false,
						TargetMissing: exe,
						Reason:        "Başlangıç girdisinin işaret ettiği program dosyası mevcut değil.",
					})
				}
			}
			k.Close()
		}
	}

	// 3. HKCU Compatibility Assistant Store (value names are full exe paths)
	compatPath := `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Compatibility Assistant\Store`
	if k, err := winreg.OpenKey(winreg.CURRENT_USER, compatPath, winreg.READ); err == nil {
		vals, _ := k.ReadValueNames(-1)
		for _, vn := range vals {
			if ctx.Err() != nil {
				break
			}
			exe := ExtractExecutablePath(vn, fixed)
			if exe != "" && strings.EqualFold(filepath.Ext(exe), ".exe") && !pathExists(exe) {
				found = append(found, Issue{
					ID:            nextID(),
					Category:      "Uyumluluk Önbelleği",
					Hive:          "HKCU",
					KeyPath:       compatPath,
					ValueName:     vn,
					DeleteKey:     false,
					TargetMissing: exe,
					Reason:        "Silinmiş bir yürütülebilir dosya için uyumluluk önbellek girdisi.",
				})
			}
		}
		k.Close()
	}

	// 4. HKCU MuiCache (skip @resource entries and LanguageFile)
	muiPath := `Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`
	if k, err := winreg.OpenKey(winreg.CURRENT_USER, muiPath, winreg.READ); err == nil {
		vals, _ := k.ReadValueNames(-1)
		for _, vn := range vals {
			if ctx.Err() != nil {
				break
			}
			if vn == "LangID" || strings.HasPrefix(vn, "@") {
				continue
			}
			// Value names often end with .FriendlyAppName or .ApplicationCompany
			cleanVN := vn
			for _, suffix := range []string{".FriendlyAppName", ".ApplicationCompany"} {
				cleanVN = strings.TrimSuffix(cleanVN, suffix)
			}
			exe := ExtractExecutablePath(cleanVN, fixed)
			if exe != "" && strings.EqualFold(filepath.Ext(exe), ".exe") && !pathExists(exe) {
				found = append(found, Issue{
					ID:            nextID(),
					Category:      "MuiCache Önbelleği",
					Hive:          "HKCU",
					KeyPath:       muiPath,
					ValueName:     vn,
					DeleteKey:     false,
					TargetMissing: exe,
					Reason:        "Kaldırılmış uygulamaya ait eski arayüz önbelleği.",
				})
			}
		}
		k.Close()
	}

	// 5. HKLM SharedDLLs (requires admin to delete)
	sharedPath := `SOFTWARE\Microsoft\Windows\CurrentVersion\SharedDLLs`
	if k, err := winreg.OpenKey(winreg.LOCAL_MACHINE, sharedPath, winreg.READ); err == nil {
		vals, _ := k.ReadValueNames(-1)
		for _, vn := range vals {
			if ctx.Err() != nil {
				break
			}
			exe := ExtractExecutablePath(vn, fixed)
			if exe != "" && !pathExists(exe) {
				found = append(found, Issue{
					ID:            nextID(),
					Category:      "Paylaşılan DLL Referansı",
					Hive:          "HKLM",
					KeyPath:       sharedPath,
					ValueName:     vn,
					DeleteKey:     false,
					TargetMissing: exe,
					Reason:        "Diskte bulunmayan DLL dosyasına ait sayaç girdisi.",
					RequiresAdmin: true,
				})
			}
		}
		k.Close()
	}

	// 6. Orphaned Uninstall keys (only when BOTH InstallLocation & UninstallString exe are missing)
	uninstallRoots := []struct {
		hive      string
		root      winreg.Key
		path      string
		needAdmin bool
	}{
		{"HKCU", winreg.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, false},
		{"HKLM", winreg.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, true},
		{"HKLM", winreg.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, true},
	}
	for _, ur := range uninstallRoots {
		k, err := winreg.OpenKey(ur.root, ur.path, winreg.READ)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		for _, sub := range subs {
			if ctx.Err() != nil {
				break
			}
			sk, err := winreg.OpenKey(k, sub, winreg.READ)
			if err != nil {
				continue
			}
			sysComp, _, _ := sk.GetIntegerValue("SystemComponent")
			winInst, _, _ := sk.GetIntegerValue("WindowsInstaller")
			parent, _, _ := sk.GetStringValue("ParentKeyName")
			instLoc, _, _ := sk.GetStringValue("InstallLocation")
			uninst, _, _ := sk.GetStringValue("UninstallString")
			dispName, _, _ := sk.GetStringValue("DisplayName")
			sk.Close()

			if sysComp == 1 || winInst == 1 || parent != "" || dispName == "" {
				continue
			}
			if strings.Contains(strings.ToLower(uninst), "msiexec") {
				continue
			}
			instLocClean := ExtractExecutablePath(instLoc, fixed)
			uninstExe := ExtractExecutablePath(uninst, fixed)
			if instLocClean != "" && uninstExe != "" && !pathExists(instLocClean) && !pathExists(uninstExe) {
				found = append(found, Issue{
					ID:            nextID(),
					Category:      "Artık Kaldırma Girdisi",
					Hive:          ur.hive,
					KeyPath:       ur.path + `\` + sub,
					DeleteKey:     true,
					TargetMissing: uninstExe,
					Reason:        fmt.Sprintf("%s kurulum klasörü ve kaldırıcısı bulunamadı.", dispName),
					RequiresAdmin: ur.needAdmin,
				})
			}
		}
		k.Close()
	}

	if found == nil {
		found = []Issue{}
	}

	c.mu.Lock()
	c.issues = make(map[string]Issue, len(found))
	for _, it := range found {
		c.issues[it.ID] = it
	}
	c.mu.Unlock()

	return found, nil
}

// Clean backs up all affected registry keys to a merged UTF-16LE .reg file, then deletes selected entries.
func (c *Cleaner) Clean(ctx context.Context, ids []string) (*CleanResult, error) {
	c.mu.RLock()
	var selected []Issue
	for _, id := range ids {
		if it, ok := c.issues[id]; ok {
			selected = append(selected, it)
		}
	}
	c.mu.RUnlock()

	if len(selected) == 0 {
		return nil, errors.New("temizlenecek kayıt defteri girdisi bulunamadı; önce tarama yapın")
	}

	// Collect unique parent keys to export
	exportKeys := make(map[string]bool)
	for _, it := range selected {
		fullKey := it.Hive + `\` + it.KeyPath
		exportKeys[fullKey] = true
	}

	backupName := fmt.Sprintf("reg-%s.reg", time.Now().Format("20060102-150405"))
	backupPath := filepath.Join(c.backupsDir, backupName)

	backedUpKeys, err := exportMergedReg(ctx, exportKeys, backupPath)
	if err != nil {
		return nil, fmt.Errorf("kayıt defteri yedeği alınamadı, işlem güvenlik nedeniyle durduruldu: %w", err)
	}

	res := &CleanResult{
		BackupFile: backupName,
		Errors:     []string{},
	}

	for _, it := range selected {
		fullKey := it.Hive + `\` + it.KeyPath
		if !backedUpKeys[fullKey] {
			res.SkippedCount++
			res.Errors = append(res.Errors, fmt.Sprintf("%s yedeklenemediği için atlandı", fullKey))
			continue
		}
		rootKey := winreg.CURRENT_USER
		if it.Hive == "HKLM" {
			rootKey = winreg.LOCAL_MACHINE
		}
		var delErr error
		if it.DeleteKey {
			delErr = winreg.DeleteKey(rootKey, it.KeyPath)
		} else {
			k, err := winreg.OpenKey(rootKey, it.KeyPath, winreg.SET_VALUE)
			if err != nil {
				delErr = err
			} else {
				delErr = k.DeleteValue(it.ValueName)
				k.Close()
			}
		}
		if delErr != nil {
			res.SkippedCount++
			res.Errors = append(res.Errors, fmt.Sprintf("%s silinemedi: %v", it.ValueName, delErr))
		} else {
			res.RemovedCount++
			c.mu.Lock()
			delete(c.issues, it.ID)
			c.mu.Unlock()
		}
	}

	return res, nil
}

func exportMergedReg(ctx context.Context, fullKeys map[string]bool, outPath string) (map[string]bool, error) {
	keys := make([]string, 0, len(fullKeys))
	for k := range fullKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var combined []byte
	succeeded := make(map[string]bool, len(keys))
	tmpDir, err := os.MkdirTemp("", "cleanpulse-reg-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	for i, k := range keys {
		partPath := filepath.Join(tmpDir, fmt.Sprintf("part_%d.reg", i))
		cmd := safety.NewHiddenCmd(ctx, "reg.exe", "export", k, partPath, "/y")
		if err := cmd.Run(); err != nil {
			continue
		}
		raw, err := os.ReadFile(partPath)
		if err != nil || len(raw) < 4 {
			continue
		}
		if len(combined) == 0 {
			combined = append(combined, raw...)
		} else {
			combined = append(combined, stripRegHeaderUTF16LE(raw)...)
		}
		succeeded[k] = true
	}

	if len(succeeded) == 0 {
		return nil, errors.New("hiçbir anahtar reg.exe ile dışa aktarılamadı")
	}
	if err := os.WriteFile(outPath, combined, 0o644); err != nil {
		return nil, err
	}
	return succeeded, nil
}

// StripRegHeaderUTF16LE removes the UTF-16LE BOM and "Windows Registry Editor Version 5.00" line when merging .reg exports.
func StripRegHeaderUTF16LE(raw []byte) []byte {
	return stripRegHeaderUTF16LE(raw)
}

func stripRegHeaderUTF16LE(raw []byte) []byte {
	data := raw
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		data = data[2:]
	}
	// Decode UTF-16LE to string, strip header line if present, re-encode without BOM.
	if len(data)%2 != 0 {
		data = data[:len(data)-1]
	}
	u16 := make([]uint16, len(data)/2)
	for i := 0; i < len(u16); i++ {
		u16[i] = uint16(data[2*i]) | (uint16(data[2*i+1]) << 8)
	}
	txt := string(utf16.Decode(u16))
	const hdr = "Windows Registry Editor Version 5.00"
	if idx := strings.Index(txt, hdr); idx >= 0 {
		txt = txt[idx+len(hdr):]
	}
	txt = strings.TrimLeft(txt, "\r\n")
	if txt == "" {
		return nil
	}
	txt = "\r\n" + txt
	enc := utf16.Encode([]rune(txt))
	out := make([]byte, len(enc)*2)
	for i, v := range enc {
		out[2*i] = byte(v)
		out[2*i+1] = byte(v >> 8)
	}
	return out
}

// ListBackups returns all saved .reg backup files newest first.
func (c *Cleaner) ListBackups() ([]BackupInfo, error) {
	entries, err := os.ReadDir(c.backupsDir)
	if err != nil {
		return []BackupInfo{}, nil
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".reg") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{
			Filename:  e.Name(),
			Timestamp: info.ModTime().Format(time.RFC3339),
			Size:      info.Size(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Filename > out[j].Filename
	})
	if out == nil {
		out = []BackupInfo{}
	}
	return out, nil
}

// RestoreBackup imports a previously saved .reg backup using reg.exe import.
func (c *Cleaner) RestoreBackup(ctx context.Context, filename string) error {
	clean := filepath.Base(strings.TrimSpace(filename))
	if clean == "" || clean == "." || clean != filename || !strings.EqualFold(filepath.Ext(clean), ".reg") {
		return errors.New("geçersiz yedek dosya adı")
	}
	full := filepath.Join(c.backupsDir, clean)
	if _, err := os.Stat(full); err != nil {
		return err
	}
	cmd := safety.NewHiddenCmd(ctx, "reg.exe", "import", full)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("geri yükleme hatası: %s", msg)
		}
		return err
	}
	return nil
}
