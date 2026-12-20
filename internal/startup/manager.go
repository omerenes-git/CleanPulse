package startup

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"

	winreg "golang.org/x/sys/windows/registry"
)

// Item represents a Windows startup application or scheduled logon task.
type Item struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Command       string `json:"command"`
	Location      string `json:"location"` // "HKCU Run", "HKLM Run", "HKLM WOW64 Run", "Startup Klasörü", "Görev Zamanlayıcı"
	Scope         string `json:"scope"`    // "Kullanıcı" or "Sistem"
	Enabled       bool   `json:"enabled"`
	Impact        string `json:"impact"` // "Düşük", "Orta", "Yüksek"
	RequiresAdmin bool   `json:"requiresAdmin"`

	hive         winreg.Key
	approvedPath string
	approvedName string
	taskName     string
	taskPath     string
	isTask       bool
}

// Manager lists and toggles startup items safely via StartupApproved / Task Scheduler.
type Manager struct {
	mu    sync.RWMutex
	items map[string]Item
}

// NewManager creates a startup manager.
func NewManager() *Manager {
	return &Manager{items: make(map[string]Item)}
}

func makeID(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return "st_" + hex.EncodeToString(h[:6])
}

func isStartupApprovedEnabled(root winreg.Key, approvedPath, valueName string) bool {
	k, err := winreg.OpenKey(root, approvedPath, winreg.READ)
	if err != nil {
		return true
	}
	defer k.Close()
	data, _, err := k.GetBinaryValue(valueName)
	if err != nil || len(data) == 0 {
		return true
	}
	// Windows StartupApproved: even byte[0] (0x02, 0x06) = enabled; odd byte[0] (0x03, 0x07) = disabled
	return data[0]&1 == 0
}

func estimateImpact(cmd string) string {
	l := strings.ToLower(cmd)
	switch {
	case strings.Contains(l, "steam") || strings.Contains(l, "epic") || strings.Contains(l, "discord") ||
		strings.Contains(l, "teams") || strings.Contains(l, "adobe") || strings.Contains(l, "onedrive") ||
		strings.Contains(l, "spotify") || strings.Contains(l, "docker"):
		return "Yüksek"
	case strings.Contains(l, "updater") || strings.Contains(l, "helper") || strings.Contains(l, "tray") ||
		strings.Contains(l, "chrome") || strings.Contains(l, "edge") || strings.Contains(l, "logi"):
		return "Orta"
	default:
		return "Düşük"
	}
}

// List returns Run keys, Startup folder items, and non-Microsoft Logon scheduled tasks.
func (m *Manager) List(ctx context.Context) ([]Item, error) {
	isAdmin := winapi.IsAdmin()
	var list []Item

	regSources := []struct {
		hive         winreg.Key
		runPath      string
		approvedPath string
		location     string
		scope        string
		needAdmin    bool
	}{
		{
			winreg.CURRENT_USER,
			`Software\Microsoft\Windows\CurrentVersion\Run`,
			`Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`,
			"HKCU Run", "Kullanıcı", false,
		},
		{
			winreg.LOCAL_MACHINE,
			`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
			`SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`,
			"HKLM Run", "Sistem", true,
		},
		{
			winreg.LOCAL_MACHINE,
			`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`,
			`SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`,
			"HKLM WOW64 Run", "Sistem", true,
		},
	}

	for _, src := range regSources {
		k, err := winreg.OpenKey(src.hive, src.runPath, winreg.READ)
		if err != nil {
			continue
		}
		vals, _ := k.ReadValueNames(-1)
		for _, vn := range vals {
			cmd, _, err := k.GetStringValue(vn)
			if err != nil || strings.TrimSpace(cmd) == "" {
				continue
			}
			it := Item{
				ID:            makeID(src.location, vn),
				Name:          vn,
				Command:       cmd,
				Location:      src.location,
				Scope:         src.scope,
				Enabled:       isStartupApprovedEnabled(src.hive, src.approvedPath, vn),
				Impact:        estimateImpact(cmd),
				RequiresAdmin: src.needAdmin && !isAdmin,
				hive:          src.hive,
				approvedPath:  src.approvedPath,
				approvedName:  vn,
			}
			list = append(list, it)
		}
		k.Close()
	}

	// Startup folders
	folderSources := []struct {
		dir          string
		hive         winreg.Key
		approvedPath string
		location     string
		scope        string
		needAdmin    bool
	}{
		{
			filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			winreg.CURRENT_USER,
			`Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`,
			"Başlangıç Klasörü", "Kullanıcı", false,
		},
		{
			filepath.Join(os.Getenv("ProgramData"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			winreg.LOCAL_MACHINE,
			`Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`,
			"Ortak Başlangıç Klasörü", "Sistem", true,
		},
	}
	for _, fs := range folderSources {
		entries, err := os.ReadDir(fs.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.EqualFold(e.Name(), "desktop.ini") {
				continue
			}
			full := filepath.Join(fs.dir, e.Name())
			list = append(list, Item{
				ID:            makeID(fs.location, e.Name()),
				Name:          strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())),
				Command:       full,
				Location:      fs.location,
				Scope:         fs.scope,
				Enabled:       isStartupApprovedEnabled(fs.hive, fs.approvedPath, e.Name()),
				Impact:        estimateImpact(e.Name()),
				RequiresAdmin: fs.needAdmin && !isAdmin,
				hive:          fs.hive,
				approvedPath:  fs.approvedPath,
				approvedName:  e.Name(),
			})
		}
	}

	// Non-Microsoft Logon scheduled tasks
	type psTask struct {
		TaskName string `json:"TaskName"`
		TaskPath string `json:"TaskPath"`
		State    string `json:"State"`
		Execute  string `json:"Execute"`
	}
	script := `Get-ScheduledTask | Where-Object {
		$_.TaskPath -notlike '\Microsoft*' -and
		($_.Triggers | Where-Object { $_.CimClass.CimClassName -eq 'MSFT_TaskLogonTrigger' })
	} | ForEach-Object {
		$act = ($_.Actions | Select-Object -First 1).Execute
		[PSCustomObject]@{ TaskName = $_.TaskName; TaskPath = $_.TaskPath; State = [string]$_.State; Execute = [string]$act }
	} | ConvertTo-Json -Compress`
	if raw, err := safety.RunPowerShellJSON(ctx, script); err == nil {
		if tasks, err := safety.DecodePSArray[psTask](raw); err == nil {
			for _, t := range tasks {
				if strings.EqualFold(t.TaskName, "CleanPulse-AutoClean") {
					continue
				}
				enabled := !strings.EqualFold(t.State, "Disabled")
				list = append(list, Item{
					ID:            makeID("task", t.TaskPath, t.TaskName),
					Name:          t.TaskName,
					Command:       t.Execute,
					Location:      "Görev Zamanlayıcı",
					Scope:         "Sistem",
					Enabled:       enabled,
					Impact:        estimateImpact(t.TaskName + " " + t.Execute),
					RequiresAdmin: !isAdmin,
					isTask:        true,
					taskName:      t.TaskName,
					taskPath:      t.TaskPath,
				})
			}
		}
	}

	if list == nil {
		list = []Item{}
	}

	m.mu.Lock()
	m.items = make(map[string]Item, len(list))
	for _, it := range list {
		m.items[it.ID] = it
	}
	m.mu.Unlock()

	return list, nil
}

// Toggle enables or disables a startup item non-destructively.
func (m *Manager) Toggle(ctx context.Context, id string, enable bool) error {
	m.mu.RLock()
	it, ok := m.items[id]
	m.mu.RUnlock()
	if !ok {
		return errors.New("başlangıç öğesi bulunamadı; listeyi yenileyin")
	}

	if it.isTask {
		verb := "Disable-ScheduledTask"
		if enable {
			verb = "Enable-ScheduledTask"
		}
		tp := strings.ReplaceAll(it.taskPath, `'`, `''`)
		tn := strings.ReplaceAll(it.taskName, `'`, `''`)
		script := fmt.Sprintf(`%s -TaskPath '%s' -TaskName '%s' | Out-Null`, verb, tp, tn)
		_, err := safety.RunPowerShellJSON(ctx, script)
		if err != nil {
			return fmt.Errorf("zamanlanmış görev değiştirilemedi (Yönetici izni gerekebilir): %w", err)
		}
		return nil
	}

	k, _, err := winreg.CreateKey(it.hive, it.approvedPath, winreg.SET_VALUE|winreg.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("kayıt defteri erişimi reddedildi (Yönetici izni gerekebilir): %w", err)
	}
	defer k.Close()

	val := make([]byte, 12)
	if enable {
		val[0] = 0x02 // Enabled
	} else {
		val[0] = 0x03 // Disabled
		// Windows FILETIME (100ns intervals since 1601-01-01)
		ft := uint64(time.Now().UnixNano()/100) + 116444736000000000
		binary.LittleEndian.PutUint64(val[4:12], ft)
	}
	if err := k.SetBinaryValue(it.approvedName, val); err != nil {
		return err
	}

	m.mu.Lock()
	it.Enabled = enable
	m.items[id] = it
	m.mu.Unlock()
	return nil
}
