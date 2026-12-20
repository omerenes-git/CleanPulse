package perf

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"
)

// Telemetry holds live CPU, RAM, and Drive snapshots.
type Telemetry struct {
	CPUPercent  float64            `json:"cpuPercent"`
	RAMTotal    uint64             `json:"ramTotal"`
	RAMUsed     uint64             `json:"ramUsed"`
	RAMPercent  float64            `json:"ramPercent"`
	Drives      []winapi.DriveInfo `json:"drives"`
	IsAdmin     bool               `json:"isAdmin"`
	EcoCount    int                `json:"ecoCount"`
	Timestamp   string             `json:"timestamp"`
}

// ProcessGroup aggregates running processes by executable name.
type ProcessGroup struct {
	ExeName   string   `json:"exeName"`
	Count     int      `json:"count"`
	RAMBytes  uint64   `json:"ramBytes"`
	PIDs      []uint32 `json:"pids"`
	CanManage bool     `json:"canManage"`
	EcoMode   bool     `json:"ecoMode"`
}

// TrimResult reports memory working-set trim results.
type TrimResult struct {
	TrimmedCount int     `json:"trimmedCount"`
	FreedBytes   int64   `json:"freedBytes"`
	BeforeUsed   uint64  `json:"beforeUsed"`
	AfterUsed    uint64  `json:"afterUsed"`
}

// ScheduleStatus describes the CleanPulse-AutoClean Windows scheduled task.
type ScheduleStatus struct {
	Enabled   bool   `json:"enabled"`
	Frequency string `json:"frequency"` // "DAILY" or "WEEKLY"
	Time      string `json:"time"`      // "HH:MM"
	Day       string `json:"day"`       // "MON", "TUE", ...
	NextRun   string `json:"nextRun,omitempty"`
}

// Monitor collects live telemetry and runs optional Smart Clean + Browser Close watchers.
type Monitor struct {
	cfgStore *config.Store
	cleaner  *cleaner.Engine
	emitFn   func(event string, payload any)

	mu            sync.RWMutex
	lastTelemetry Telemetry
	ecoExes       map[string]bool
	prevIdle      uint64
	prevKernel    uint64
	prevUser      uint64
	lastDrivesAt  time.Time
	cachedDrives  []winapi.DriveInfo
}

// NewMonitor initializes a performance and smart monitor.
func NewMonitor(cfgStore *config.Store, cl *cleaner.Engine, emitFn func(event string, payload any)) *Monitor {
	m := &Monitor{
		cfgStore: cfgStore,
		cleaner:  cl,
		emitFn:   emitFn,
		ecoExes:  make(map[string]bool),
	}
	m.prevIdle, m.prevKernel, m.prevUser, _ = winapi.GetSystemTimes()
	m.sampleOnce()
	return m
}

// Start runs background telemetry, smart clean, and browser-close watchers until ctx is cancelled.
func (m *Monitor) Start(ctx context.Context) {
	// Telemetry ticker (2s)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				t := m.sampleOnce()
				if m.emitFn != nil {
					m.emitFn("telemetry", t)
				}
			}
		}
	}()

	// Browser close + smart clean ticker (5s check, smart clean gated by SmartCleanIntervalMin)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		prevRunning := map[string]bool{}
		lastSmartCheck := time.Time{}

		browserProcMap := map[string]struct {
			proc   string
			ruleID string
			label  string
		}{
			"chrome":  {proc: "chrome.exe", ruleID: "browser_chrome_cache", label: "Google Chrome"},
			"edge":    {proc: "msedge.exe", ruleID: "browser_edge_cache", label: "Microsoft Edge"},
			"firefox": {proc: "firefox.exe", ruleID: "browser_firefox_cache", label: "Mozilla Firefox"},
			"brave":   {proc: "brave.exe", ruleID: "browser_brave_cache", label: "Brave"},
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfg := m.cfgStore.Get()

				// Browser-close watcher
				if cfg.BrowserCloseClean && len(cfg.BrowserCloseTargets) > 0 {
					nowRunning := winapi.FindRunningProcesses()
					for _, targetID := range cfg.BrowserCloseTargets {
						spec, ok := browserProcMap[targetID]
						if !ok {
							continue
						}
						wasUp := prevRunning[spec.proc]
						isUp := nowRunning[spec.proc]
						prevRunning[spec.proc] = isUp
						if wasUp && !isUp {
							// Wait briefly for browser file locks to release
							time.Sleep(1500 * time.Millisecond)
							if ctx.Err() != nil {
								return
							}
							bytesFound, _, err := m.cleaner.ScanSingleRule(ctx, spec.ruleID, cfg)
							if err != nil || bytesFound == 0 {
								continue
							}
							res, err := m.cleaner.Clean(ctx, []string{spec.ruleID}, "recycle", 1, cfg, nil)
							if err == nil && res.BytesFreed > 0 {
								_ = m.cfgStore.AddHistory(config.HistoryEntry{
									Type:         "Tarayıcı Kapanışı",
									FilesRemoved: res.FilesRemoved,
									BytesFreed:   res.BytesFreed,
									ItemsSkipped: res.ItemsSkipped,
									DurationMs:   res.DurationMs,
									Summary:      spec.label + " kapandıktan sonra önbellek temizlendi",
								})
								if m.emitFn != nil {
									m.emitFn("smart_alert", map[string]any{
										"title":   spec.label + " temizlendi",
										"message": fmt.Sprintf("%d dosya (%s) geri dönüşüme taşındı.", res.FilesRemoved, formatBytes(res.BytesFreed)),
										"auto":    true,
									})
								}
							}
						}
					}
				} else {
					prevRunning = winapi.FindRunningProcesses()
				}

				// Smart Clean interval watcher
				if cfg.SmartCleanEnabled {
					interval := time.Duration(cfg.SmartCleanIntervalMin) * time.Minute
					if lastSmartCheck.IsZero() || time.Since(lastSmartCheck) >= interval {
						lastSmartCheck = time.Now()
						scanResp, err := m.cleaner.Scan(ctx, cfg, nil)
						if err == nil && scanResp.SafeBytes >= cfg.SmartCleanThresholdMB*1024*1024 {
							if cfg.SmartCleanAutoRun {
								ids := cleaner.SafeRuleIDs(scanResp.Rules)
								if len(ids) > 0 {
									res, err := m.cleaner.Clean(ctx, ids, cfg.DeleteMode, cfg.ShredPasses, cfg, nil)
									if err == nil && res.BytesFreed > 0 {
										_ = m.cfgStore.AddHistory(config.HistoryEntry{
											Type:         "Akıllı Temizlik",
											FilesRemoved: res.FilesRemoved,
											BytesFreed:   res.BytesFreed,
											ItemsSkipped: res.ItemsSkipped,
											DurationMs:   res.DurationMs,
											Summary:      "Eşik aşıldığı için otomatik güvenli temizlik yapıldı",
										})
										if m.emitFn != nil {
											m.emitFn("smart_alert", map[string]any{
												"title":   "Akıllı Temizlik tamamlandı",
												"message": fmt.Sprintf("%s gereksiz dosya otomatik temizlendi.", formatBytes(res.BytesFreed)),
												"auto":    true,
											})
										}
									}
								}
							} else if m.emitFn != nil {
								m.emitFn("smart_alert", map[string]any{
									"title":   "Temizlik eşiği aşıldı",
									"message": fmt.Sprintf("%s güvenli temizlenebilir gereksiz dosya birikti.", formatBytes(scanResp.SafeBytes)),
									"auto":    false,
									"bytes":   scanResp.SafeBytes,
								})
							}
						}
					}
				}
			}
		}
	}()
}

func (m *Monitor) sampleOnce() Telemetry {
	idle, kernel, user, err := winapi.GetSystemTimes()
	var cpuPct float64
	m.mu.Lock()
	if err == nil && m.prevKernel+m.prevUser > 0 {
		dIdle := idle - m.prevIdle
		dKernel := kernel - m.prevKernel
		dUser := user - m.prevUser
		total := dKernel + dUser
		if total > 0 && total >= dIdle {
			cpuPct = float64(total-dIdle) / float64(total) * 100.0
		}
	}
	if err == nil {
		m.prevIdle, m.prevKernel, m.prevUser = idle, kernel, user
	}
	if time.Since(m.lastDrivesAt) > 15*time.Second || len(m.cachedDrives) == 0 {
		m.cachedDrives = winapi.GetDiskDrives()
		m.lastDrivesAt = time.Now()
	}
	drives := append([]winapi.DriveInfo(nil), m.cachedDrives...)
	ecoCnt := len(m.ecoExes)
	m.mu.Unlock()

	ramTotal, ramUsed, ramPct := winapi.GetMemoryStatus()
	t := Telemetry{
		CPUPercent: cpuPct,
		RAMTotal:   ramTotal,
		RAMUsed:    ramUsed,
		RAMPercent: ramPct,
		Drives:     drives,
		IsAdmin:    winapi.IsAdmin(),
		EcoCount:   ecoCnt,
		Timestamp:  time.Now().Format(time.RFC3339),
	}
	m.mu.Lock()
	m.lastTelemetry = t
	m.mu.Unlock()
	return t
}

// GetTelemetry returns the latest telemetry snapshot.
func (m *Monitor) GetTelemetry() Telemetry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastTelemetry
}

// ListProcesses returns running user/app processes grouped by executable name sorted by RAM usage.
func (m *Monitor) ListProcesses() []ProcessGroup {
	entries := winapi.ListProcessEntries()
	grouped := make(map[string]*ProcessGroup)

	m.mu.RLock()
	ecoSnapshot := make(map[string]bool, len(m.ecoExes))
	for k, v := range m.ecoExes {
		ecoSnapshot[k] = v
	}
	m.mu.RUnlock()

	for _, e := range entries {
		key := strings.ToLower(e.Name)
		g, ok := grouped[key]
		if !ok {
			g = &ProcessGroup{
				ExeName:   e.Name,
				CanManage: !safety.IsCriticalProcess(e.Name),
				EcoMode:   ecoSnapshot[key],
			}
			grouped[key] = g
		}
		g.Count++
		g.PIDs = append(g.PIDs, e.PID)
		if ws, ok := winapi.GetProcessWorkingSet(e.PID); ok {
			g.RAMBytes += ws
		}
	}

	out := make([]ProcessGroup, 0, len(grouped))
	for _, g := range grouped {
		if g.RAMBytes == 0 && !g.CanManage {
			continue
		}
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].RAMBytes > out[j].RAMBytes
	})
	if len(out) > 120 {
		out = out[:120]
	}
	return out
}

// SetAppEcoMode toggles Windows 11 Efficiency Mode (EcoQoS) on all PIDs of an executable.
func (m *Monitor) SetAppEcoMode(exeName string, pids []uint32, enable bool) (int, error) {
	if safety.IsCriticalProcess(exeName) {
		return 0, safety.ErrCriticalProc
	}
	applied := 0
	for _, pid := range pids {
		if err := winapi.SetProcessEcoMode(pid, enable); err == nil {
			applied++
		}
	}
	if applied == 0 {
		return 0, fmt.Errorf("%s için Eco Mode uygulanamadı (sistem koruması veya izin yetersiz)", exeName)
	}
	m.mu.Lock()
	if enable {
		m.ecoExes[strings.ToLower(exeName)] = true
	} else {
		delete(m.ecoExes, strings.ToLower(exeName))
	}
	m.mu.Unlock()
	return applied, nil
}

// KillApp gracefully requests process termination or closes non-critical apps.
func (m *Monitor) KillApp(ctx context.Context, exeName string) error {
	if safety.IsCriticalProcess(exeName) {
		return safety.ErrCriticalProc
	}
	cmd := safety.NewHiddenCmd(ctx, "taskkill", "/IM", exeName, "/F")
	return cmd.Run()
}

// TrimAllWorkingSets trims unused working set memory pages on accessible non-critical processes.
func (m *Monitor) TrimAllWorkingSets() TrimResult {
	_, beforeUsed, _ := winapi.GetMemoryStatus()
	entries := winapi.ListProcessEntries()
	trimmed := 0
	for _, e := range entries {
		if safety.IsCriticalProcess(e.Name) {
			continue
		}
		if err := winapi.TrimWorkingSet(e.PID); err == nil {
			trimmed++
		}
	}
	time.Sleep(250 * time.Millisecond)
	_, afterUsed, _ := winapi.GetMemoryStatus()
	var freed int64
	if beforeUsed > afterUsed {
		freed = int64(beforeUsed - afterUsed)
	}
	return TrimResult{
		TrimmedCount: trimmed,
		FreedBytes:   freed,
		BeforeUsed:   beforeUsed,
		AfterUsed:    afterUsed,
	}
}

const taskName = "CleanPulse-AutoClean"

// GetSchedule queries Windows Task Scheduler for CleanPulse-AutoClean.
func (m *Monitor) GetSchedule(ctx context.Context) ScheduleStatus {
	st := ScheduleStatus{
		Enabled:   false,
		Frequency: "WEEKLY",
		Time:      "03:00",
		Day:       "SUN",
	}
	script := fmt.Sprintf(`$t = Get-ScheduledTask -TaskName '%s' -ErrorAction SilentlyContinue
if ($t) {
  $info = $t | Get-ScheduledTaskInfo -ErrorAction SilentlyContinue
  [PSCustomObject]@{ Enabled = ($t.State -ne 'Disabled'); NextRun = [string]$info.NextRunTime } | ConvertTo-Json -Compress
}`, taskName)
	raw, err := safety.RunPowerShellJSON(ctx, script)
	if err != nil {
		return st
	}
	type taskRes struct {
		Enabled bool   `json:"Enabled"`
		NextRun string `json:"NextRun"`
	}
	items, err := safety.DecodePSArray[taskRes](raw)
	if err == nil && len(items) > 0 {
		st.Enabled = items[0].Enabled
		st.NextRun = items[0].NextRun
	}
	return st
}

// SetSchedule creates, updates, or deletes the CleanPulse-AutoClean scheduled task.
func (m *Monitor) SetSchedule(ctx context.Context, enabled bool, freq, timeHHMM, day string) error {
	if !enabled {
		cmd := safety.NewHiddenCmd(ctx, "schtasks", "/Delete", "/TN", taskName, "/F")
		_ = cmd.Run()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if freq != "DAILY" && freq != "WEEKLY" {
		freq = "WEEKLY"
	}
	if len(timeHHMM) != 5 || timeHHMM[2] != ':' {
		timeHHMM = "03:00"
	}
	if day == "" {
		day = "SUN"
	}
	tr := fmt.Sprintf(`"%s" --auto-clean`, exe)
	args := []string{"/Create", "/TN", taskName, "/TR", tr, "/SC", freq, "/ST", timeHHMM, "/F"}
	if freq == "WEEKLY" {
		args = append(args, "/D", strings.ToUpper(day))
	}
	cmd := safety.NewHiddenCmd(ctx, "schtasks", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("görev zamanlanamadı: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
