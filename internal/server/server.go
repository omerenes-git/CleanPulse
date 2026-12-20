package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/disk"
	"cleanpulse/internal/duplicates"
	"cleanpulse/internal/perf"
	"cleanpulse/internal/registry"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/software"
	"cleanpulse/internal/startup"
	"cleanpulse/internal/tools"
	"cleanpulse/internal/winapi"
)

// ThemeSetter updates native window DWM theme when UI theme changes.
type ThemeSetter func(theme string)

// Server exposes the embedded UI and token-authenticated local JSON/SSE API.
type Server struct {
	token      string
	uiFS       fs.FS
	appDir     string
	cfgStore   *config.Store
	hub        *SSEHub
	cleaner    *cleaner.Engine
	regCleaner *registry.Cleaner
	startupMgr *startup.Manager
	perfMon    *perf.Monitor
	softMgr    *software.Manager
	onTheme    ThemeSetter
	onQuit     func()

	httpServer *http.Server
	baseURL    string

	mu            sync.Mutex
	tasks         map[string]context.CancelFunc
	lastDiskRes   *disk.AnalysisResult
	lastDupRes    *duplicates.ScanResult
	lastSimRes    *duplicates.SimilarScanResult
	allowedThumbs map[string]bool
	lastHealthRes *HealthScanResult
}

// HealthScanResult summarizes the 4-pillar PC Health Check.
type HealthScanResult struct {
	Score           int                     `json:"score"`
	Verdict         string                  `json:"verdict"`
	Summary         string                  `json:"summary"`
	SafeJunkBytes   int64                   `json:"safeJunkBytes"`
	SafeJunkFiles   int                     `json:"safeJunkFiles"`
	PrivacyItems    int                     `json:"privacyItems"`
	PrivacyBytes    int64                   `json:"privacyBytes"`
	StartupTotal    int                     `json:"startupTotal"`
	StartupHigh     int                     `json:"startupHigh"`
	UpdatesAvail    int                     `json:"updatesAvail"`
	RegIssues       int                     `json:"regIssues"`
	SafeRuleIDs     []string                `json:"safeRuleIds"`
	PrivacyRuleIDs  []string                `json:"privacyRuleIds"`
	RunningBrowsers []string                `json:"runningBrowsers"`
	Drives          []winapi.DriveInfo      `json:"drives"`
	ScannedAt       string                  `json:"scannedAt"`
}

// NewServer creates and wires all backend services.
func NewServer(uiFS fs.FS, appDir string, cfgStore *config.Store, onTheme ThemeSetter) *Server {
	tokBytes := make([]byte, 24)
	_, _ = rand.Read(tokBytes)
	token := hex.EncodeToString(tokBytes)

	hub := NewSSEHub()
	cl := cleaner.NewEngine(appDir, cfgStore.DataDir())
	perfMon := perf.NewMonitor(cfgStore, cl, hub.Emit)

	return &Server{
		token:      token,
		uiFS:       uiFS,
		appDir:     appDir,
		cfgStore:   cfgStore,
		hub:        hub,
		cleaner:    cl,
		regCleaner: registry.NewCleaner(cfgStore.BackupsDir()),
		startupMgr: startup.NewManager(),
		perfMon:    perfMon,
		softMgr:    software.NewManager(),
		onTheme:    onTheme,
		tasks:      make(map[string]context.CancelFunc),
	}
}

func (s *Server) Token() string      { return s.token }
func (s *Server) BaseURL() string    { return s.baseURL }
func (s *Server) Hub() *SSEHub       { return s.hub }
func (s *Server) Perf() *perf.Monitor { return s.perfMon }
func (s *Server) Cleaner() *cleaner.Engine { return s.cleaner }
func (s *Server) SetQuitFunc(fn func())     { s.onQuit = fn }

// Start binds 127.0.0.1:<port> (0 for ephemeral) and starts serving HTTP + background monitors.
func (s *Server) Start(ctx context.Context, port int) (string, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", err
	}
	s.baseURL = "http://" + ln.Addr().String()
	s.httpServer = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.perfMon.Start(ctx)

	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return s.baseURL, nil
}

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.cancelAllTasks()
	if s.httpServer != nil {
		return s.httpServer.Shutdown(ctx)
	}
	return nil
}

func (s *Server) startTask(parent context.Context, name string) (context.Context, context.CancelFunc) {
	s.mu.Lock()
	if prev, ok := s.tasks[name]; ok {
		prev()
	}
	ctx, cancel := context.WithCancel(parent)
	s.tasks[name] = cancel
	s.mu.Unlock()
	return ctx, func() {
		cancel()
		s.mu.Lock()
		delete(s.tasks, name)
		s.mu.Unlock()
	}
}

func (s *Server) cancelTask(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" || name == "all" {
		for k, fn := range s.tasks {
			fn()
			delete(s.tasks, k)
		}
		return true
	}
	if fn, ok := s.tasks[name]; ok {
		fn()
		delete(s.tasks, name)
		return true
	}
	return false
}

func (s *Server) cancelAllTasks() {
	s.cancelTask("all")
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Public static UI routes
	mux.HandleFunc("/", s.handleStatic)

	// Token-protected API routes
	api := http.NewServeMux()
	api.Handle("/api/events", s.hub)
	api.HandleFunc("/api/cancel", s.handleCancel)
	api.HandleFunc("/api/app/status", s.handleAppStatus)
	api.HandleFunc("/api/app/relaunch-admin", s.handleRelaunchAdmin)
	api.HandleFunc("/api/window/theme", s.handleWindowTheme)
	api.HandleFunc("/api/pick-folder", s.handlePickFolder)
	api.HandleFunc("/api/pick-files", s.handlePickFiles)
	api.HandleFunc("/api/open-explorer", s.handleOpenExplorer)
	api.HandleFunc("/api/open-url", s.handleOpenURL)

	// Config & History
	api.HandleFunc("/api/config", s.handleConfig)
	api.HandleFunc("/api/history", s.handleHistory)
	api.HandleFunc("/api/history/export", s.handleHistoryExport)

	// Health Check
	api.HandleFunc("/api/health/scan", s.handleHealthScan)
	api.HandleFunc("/api/health/fix", s.handleHealthFix)

	// Cleaner
	api.HandleFunc("/api/cleaner/rules", s.handleCleanerRules)
	api.HandleFunc("/api/cleaner/scan", s.handleCleanerScan)
	api.HandleFunc("/api/cleaner/inspect", s.handleCleanerInspect)
	api.HandleFunc("/api/cleaner/clean", s.handleCleanerClean)
	api.HandleFunc("/api/cleaner/close-browsers", s.handleCloseBrowsers)
	api.HandleFunc("/api/cleaner/winapp2/status", s.handleWinapp2Status)
	api.HandleFunc("/api/cleaner/winapp2/sync", s.handleWinapp2Sync)
	api.HandleFunc("/api/cleaner/winapp2", s.handleWinapp2Remove)
	api.HandleFunc("/api/cleaner/sqlite/scan", s.handleSQLiteScan)
	api.HandleFunc("/api/cleaner/sqlite/optimize", s.handleSQLiteOptimize)

	// Disk Analyzer
	api.HandleFunc("/api/disk/drives", s.handleDiskDrives)
	api.HandleFunc("/api/disk/analyze", s.handleDiskAnalyze)
	api.HandleFunc("/api/disk/delete", s.handleUserDelete)
	api.HandleFunc("/api/disk/empty-folders", s.handleEmptyFolders)
	api.HandleFunc("/api/disk/broken-shortcuts", s.handleBrokenShortcuts)
	api.HandleFunc("/api/disk/snapshots", s.handleDiskSnapshots)
	api.HandleFunc("/api/disk/snapshots/diff", s.handleDiskSnapshotDiff)

	// Duplicate Finder & Similar Photos
	api.HandleFunc("/api/duplicates/scan", s.handleDuplicatesScan)
	api.HandleFunc("/api/duplicates/delete", s.handleDuplicatesDelete)
	api.HandleFunc("/api/duplicates/similar/scan", s.handleSimilarScan)
	api.HandleFunc("/api/duplicates/similar/delete", s.handleSimilarDelete)
	api.HandleFunc("/api/image-thumb", s.handleImageThumb)

	// Registry Cleaner
	api.HandleFunc("/api/registry/scan", s.handleRegistryScan)
	api.HandleFunc("/api/registry/clean", s.handleRegistryClean)
	api.HandleFunc("/api/registry/backups", s.handleRegistryBackups)
	api.HandleFunc("/api/registry/restore", s.handleRegistryRestore)

	// Startup & Performance
	api.HandleFunc("/api/startup", s.handleStartupList)
	api.HandleFunc("/api/startup/toggle", s.handleStartupToggle)
	api.HandleFunc("/api/perf/telemetry", s.handlePerfTelemetry)
	api.HandleFunc("/api/perf/processes", s.handlePerfProcesses)
	api.HandleFunc("/api/perf/eco", s.handlePerfEco)
	api.HandleFunc("/api/perf/kill", s.handlePerfKill)
	api.HandleFunc("/api/perf/trim", s.handlePerfTrim)
	api.HandleFunc("/api/perf/schedule", s.handlePerfSchedule)

	// Software & Drivers
	api.HandleFunc("/api/software/updates", s.handleSoftwareUpdates)
	api.HandleFunc("/api/software/update", s.handleSoftwareUpdateOne)
	api.HandleFunc("/api/software/update-batch", s.handleSoftwareUpdateBatch)
	api.HandleFunc("/api/software/ignore", s.handleSoftwareIgnore)
	api.HandleFunc("/api/software/drivers", s.handleDriversList)
	api.HandleFunc("/api/software/drivers/check-wu", s.handleDriversCheckWU)
	api.HandleFunc("/api/software/installed", s.handleInstalledApps)
	api.HandleFunc("/api/software/uninstall", s.handleUninstallApp)
	api.HandleFunc("/api/software/leftovers", s.handleScanLeftovers)

	// Privacy Tweaks & Appx
	api.HandleFunc("/api/tweaks", s.handleTweaksList)
	api.HandleFunc("/api/tweaks/apply", s.handleTweaksApply)
	api.HandleFunc("/api/tweaks/appx", s.handleAppxList)
	api.HandleFunc("/api/tweaks/appx/remove", s.handleAppxRemove)

	// Tools & Shredder
	api.HandleFunc("/api/tools/shred", s.handleShred)
	api.HandleFunc("/api/tools/maintenance", s.handleMaintenance)
	api.HandleFunc("/api/tools/restore-points", s.handleRestorePoints)
	api.HandleFunc("/api/tools/sysinfo", s.handleSysInfo)
	api.HandleFunc("/api/tools/cloud", s.handleCloudDrives)

	mux.Handle("/api/", s.authMiddleware(api))
	return mux
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && s.baseURL != "" && origin != s.baseURL {
			writeJSONError(w, http.StatusForbidden, "geçersiz kaynak (Origin)")
			return
		}
		tok := r.Header.Get("X-App-Token")
		if tok == "" && (r.URL.Path == "/api/events" || r.URL.Path == "/api/image-thumb") {
			tok = r.URL.Query().Get("token")
		}
		if len(tok) != len(s.token) || subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "yetkisiz API isteği")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	p = filepath.ToSlash(filepath.Clean(p))
	if strings.HasPrefix(p, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.uiFS, p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if p == "index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		html := strings.ReplaceAll(string(data), "__APP_TOKEN__", s.token)
		_, _ = io.WriteString(w, html)
		return
	}
	ext := filepath.Ext(p)
	if ct := mime.TypeByExtension(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else if ext == ".js" {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	} else if ext == ".css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	_, _ = w.Write(data)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Task string `json:"task"`
	}
	_ = decodeJSON(r, &req)
	ok := s.cancelTask(req.Task)
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": ok})
}

func (s *Server) handleAppStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"isAdmin":    winapi.IsAdmin(),
		"dataDir":    s.cfgStore.DataDir(),
		"backupsDir": s.cfgStore.BackupsDir(),
		"totalFreed": s.cfgStore.TotalBytesFreed(),
	})
}

func (s *Server) handleRelaunchAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	if winapi.IsAdmin() {
		writeJSON(w, http.StatusOK, map[string]any{"alreadyAdmin": true})
		return
	}
	if err := winapi.RelaunchAsAdmin(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"launched": true})
	if s.onQuit != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.onQuit()
		}()
	}
}

func (s *Server) handleWindowTheme(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Theme string `json:"theme"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.onTheme != nil {
		s.onTheme(req.Theme)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	_ = decodeJSON(r, &req)
	if req.Title == "" {
		req.Title = "Klasör seçin"
	}
	path, err := winapi.PickFolder(r.Context(), req.Title)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (s *Server) handlePickFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	_ = decodeJSON(r, &req)
	if req.Title == "" {
		req.Title = "Dosya seçin"
	}
	files, err := winapi.PickFiles(r.Context(), req.Title)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleOpenExplorer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSONError(w, http.StatusBadRequest, "yol gerekli")
		return
	}
	if err := winapi.OpenInExplorer(req.Path); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		URI string `json:"uri"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	if req.URI != "ms-settings:windowsupdate" && !strings.HasPrefix(req.URI, "https://") {
		writeJSONError(w, http.StatusBadRequest, "yalnızca güvenli adresler açılabilir")
		return
	}
	if err := winapi.OpenURL(req.URI); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.cfgStore.Get())
	case http.MethodPut:
		var next config.Config
		if err := decodeJSON(r, &next); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		saved, err := s.cfgStore.Update(next)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.onTheme != nil {
			s.onTheme(saved.Theme)
		}
		writeJSON(w, http.StatusOK, saved)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "GET veya PUT gerekli")
	}
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"entries":    s.cfgStore.GetHistory(),
			"totalFreed": s.cfgStore.TotalBytesFreed(),
		})
	case http.MethodDelete:
		if err := s.cfgStore.ClearHistory(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "GET veya DELETE gerekli")
	}
}

func (s *Server) handleHistoryExport(w http.ResponseWriter, r *http.Request) {
	entries := s.cfgStore.GetHistory()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="cleanpulse-gecmis.csv"`)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Turkish Excel compatibility
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Tarih", "İşlem Türü", "Silinen Dosya", "Kazanılan Alan (Bayt)", "Atlanan", "Süre (ms)", "Özet"})
	for _, e := range entries {
		_ = cw.Write([]string{
			e.Timestamp,
			e.Type,
			fmt.Sprintf("%d", e.FilesRemoved),
			fmt.Sprintf("%d", e.BytesFreed),
			fmt.Sprintf("%d", e.ItemsSkipped),
			fmt.Sprintf("%d", e.DurationMs),
			e.Summary,
		})
	}
	cw.Flush()
}

func (s *Server) handleHealthScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "health")
	defer cancel()

	s.hub.Emit("progress", map[string]any{"task": "health", "pct": 10, "msg": "Sistem ve tarayıcı önbellekleri taranıyor..."})
	cfg := s.cfgStore.Get()
	scanRes, err := s.cleaner.Scan(ctx, cfg, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "health", "pct": 10 + pct/2, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.hub.Emit("progress", map[string]any{"task": "health", "pct": 68, "msg": "Başlangıç öğeleri ve kayıt defteri kontrol ediliyor..."})
	startupItems, _ := s.startupMgr.List(ctx)
	startupHigh := 0
	for _, it := range startupItems {
		if it.Enabled && it.Impact == "Yüksek" {
			startupHigh++
		}
	}

	regIssues, _ := s.regCleaner.Scan(ctx)
	updatesCount := s.softMgr.CachedUpdatesCountFiltered(cfg.IgnoredWingetIDs)
	if updatesCount < 0 {
		s.hub.Emit("progress", map[string]any{"task": "health", "pct": 82, "msg": "Winget ile uygulama güncellemeleri kontrol ediliyor..."})
		if ups, err := s.softMgr.CheckUpdates(ctx); err == nil {
			ign := make(map[string]bool, len(cfg.IgnoredWingetIDs))
			for _, id := range cfg.IgnoredWingetIDs {
				ign[strings.ToLower(id)] = true
			}
			updatesCount = 0
			for _, u := range ups {
				if !ign[strings.ToLower(u.ID)] {
					updatesCount++
				}
			}
		} else {
			updatesCount = 0
		}
	}

	var privacyItems int
	var privacyBytes int64
	var privacyIDs []string
	for _, rule := range scanRes.Rules {
		if rule.Category == "Tarayıcılar" && rule.FileCount > 0 {
			privacyItems += rule.FileCount
			privacyBytes += rule.TotalBytes
			if rule.Risk == cleaner.RiskSafe {
				privacyIDs = append(privacyIDs, rule.ID)
			}
		}
	}

	// Score calculation (realistic, honest 0-100 scale)
	score := 100
	junkGB := float64(scanRes.SafeBytes) / (1024 * 1024 * 1024)
	junkPenalty := int(junkGB * 8)
	if junkPenalty > 30 {
		junkPenalty = 30
	}
	if scanRes.SafeBytes > 50*1024*1024 && junkPenalty < 5 {
		junkPenalty = 5
	}
	score -= junkPenalty

	if startupHigh > 2 {
		score -= minInt(15, (startupHigh-2)*4)
	}
	if updatesCount > 0 {
		score -= minInt(18, updatesCount*3)
	}
	if len(regIssues) > 0 {
		score -= minInt(10, len(regIssues))
	}
	if score < 15 {
		score = 15
	}

	verdict := "Sisteminiz çok iyi durumda"
	if score < 60 {
		verdict = "Bakım öneriliyor"
	} else if score < 85 {
		verdict = "İyileştirilebilir alanlar var"
	}

	res := &HealthScanResult{
		Score:           score,
		Verdict:         verdict,
		Summary:         fmt.Sprintf("%d güvenli gereksiz dosya, %d yüksek etkili başlangıç öğesi, %d bekleyen güncelleme.", scanRes.SafeFiles, startupHigh, updatesCount),
		SafeJunkBytes:   scanRes.SafeBytes,
		SafeJunkFiles:   scanRes.SafeFiles,
		PrivacyItems:    privacyItems,
		PrivacyBytes:    privacyBytes,
		StartupTotal:    len(startupItems),
		StartupHigh:     startupHigh,
		UpdatesAvail:    updatesCount,
		RegIssues:       len(regIssues),
		SafeRuleIDs:     cleaner.SafeRuleIDs(scanRes.Rules),
		PrivacyRuleIDs:  privacyIDs,
		RunningBrowsers: scanRes.RunningBrowsers,
		Drives:          winapi.GetDiskDrives(),
		ScannedAt:       time.Now().Format(time.RFC3339),
	}

	s.mu.Lock()
	s.lastHealthRes = res
	s.mu.Unlock()

	s.hub.Emit("progress", map[string]any{"task": "health", "pct": 100, "msg": "Sağlık taraması tamamlandı"})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHealthFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		RuleIDs []string `json:"ruleIds"`
		Mode    string   `json:"mode"`
	}
	_ = decodeJSON(r, &req)
	cfg := s.cfgStore.Get()
	if len(req.RuleIDs) == 0 {
		s.mu.Lock()
		if s.lastHealthRes != nil {
			req.RuleIDs = append([]string(nil), s.lastHealthRes.SafeRuleIDs...)
		}
		s.mu.Unlock()
	}
	if len(req.RuleIDs) == 0 {
		writeJSON(w, http.StatusOK, &cleaner.CleanResult{Mode: cfg.DeleteMode, SkippedPaths: []string{}})
		return
	}
	ctx, cancel := s.startTask(r.Context(), "health")
	defer cancel()

	res, err := s.cleaner.Clean(ctx, req.RuleIDs, req.Mode, cfg.ShredPasses, cfg, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "health", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Sağlık Kontrolü",
		FilesRemoved: res.FilesRemoved,
		BytesFreed:   res.BytesFreed,
		ItemsSkipped: res.ItemsSkipped,
		DurationMs:   res.DurationMs,
		Summary:      fmt.Sprintf("%d güvenli kural temizlendi (%s)", len(req.RuleIDs), res.Mode),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCleanerRules(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"rules":   s.cleaner.ListRuleTemplates(cfg),
		"isAdmin": winapi.IsAdmin(),
	})
}

func (s *Server) handleCleanerScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "cleaner")
	defer cancel()
	cfg := s.cfgStore.Get()
	res, err := s.cleaner.Scan(ctx, cfg, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "cleaner", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCleanerInspect(w http.ResponseWriter, r *http.Request) {
	ruleID := r.URL.Query().Get("ruleId")
	if ruleID == "" {
		writeJSONError(w, http.StatusBadRequest, "ruleId gerekli")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ruleId": ruleID,
		"files":  s.cleaner.Inspect(ruleID),
	})
}

func (s *Server) handleCleanerClean(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		RuleIDs     []string `json:"ruleIds"`
		Mode        string   `json:"mode"`
		ShredPasses int      `json:"shredPasses"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := s.startTask(r.Context(), "cleaner")
	defer cancel()
	cfg := s.cfgStore.Get()
	if req.ShredPasses == 0 {
		req.ShredPasses = cfg.ShredPasses
	}
	res, err := s.cleaner.Clean(ctx, req.RuleIDs, req.Mode, req.ShredPasses, cfg, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "cleaner", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Özel Temizlik",
		FilesRemoved: res.FilesRemoved,
		BytesFreed:   res.BytesFreed,
		ItemsSkipped: res.ItemsSkipped,
		DurationMs:   res.DurationMs,
		Summary:      fmt.Sprintf("%d kural temizlendi (%s)", len(req.RuleIDs), res.Mode),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCloseBrowsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Processes []string `json:"processes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	closed := cleaner.CloseBrowsers(r.Context(), req.Processes)
	time.Sleep(600 * time.Millisecond)
	writeJSON(w, http.StatusOK, map[string]any{"closed": closed})
}

func (s *Server) handleDiskDrives(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"drives": winapi.GetDiskDrives()})
}

func (s *Server) handleDiskAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Root string `json:"root"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Root) == "" {
		writeJSONError(w, http.StatusBadRequest, "analiz kökü gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "disk")
	defer cancel()

	res, err := disk.Analyze(ctx, req.Root, s.cfgStore.Get(), func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "disk", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.lastDiskRes = res
	s.mu.Unlock()
	if _, snapErr := disk.SaveSnapshot(s.cfgStore.SnapshotsDir(), res); snapErr != nil {
		// Best-effort snapshot; never fail disk analysis
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Paths []string `json:"paths"`
		Mode  string   `json:"mode"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeJSONError(w, http.StatusBadRequest, "silinecek dosya yolu gerekli")
		return
	}
	cfg := s.cfgStore.Get()
	res, err := cleaner.DeleteUserPaths(req.Paths, req.Mode, cfg.ShredPasses, cfg, s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if res.BytesFreed > 0 || res.FilesRemoved > 0 {
		_ = s.cfgStore.AddHistory(config.HistoryEntry{
			Type:         "Disk Analizi",
			FilesRemoved: res.FilesRemoved,
			BytesFreed:   res.BytesFreed,
			ItemsSkipped: res.ItemsSkipped,
			DurationMs:   res.DurationMs,
			Summary:      fmt.Sprintf("%d öğe silindi (%s)", res.FilesRemoved, res.Mode),
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEmptyFolders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Root string `json:"root"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Root == "" {
		writeJSONError(w, http.StatusBadRequest, "kök klasör gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "tools")
	defer cancel()
	dirs, err := disk.FindEmptyFolders(ctx, req.Root, s.cfgStore.Get(), s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": dirs})
}

func (s *Server) handleBrokenShortcuts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Roots []string `json:"roots"`
	}
	_ = decodeJSON(r, &req)
	ctx, cancel := s.startTask(r.Context(), "tools")
	defer cancel()
	items, err := disk.FindBrokenShortcuts(ctx, req.Roots)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shortcuts": items})
}

func (s *Server) handleDuplicatesScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Roots      []string `json:"roots"`
		MinSizeKB  int64    `json:"minSizeKB"`
		Extensions []string `json:"extensions"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Roots) == 0 {
		writeJSONError(w, http.StatusBadRequest, "taranacak klasör seçin")
		return
	}
	minBytes := req.MinSizeKB * 1024
	if minBytes <= 0 {
		minBytes = 10 * 1024
	}
	ctx, cancel := s.startTask(r.Context(), "duplicates")
	defer cancel()

	res, err := duplicates.Scan(ctx, req.Roots, minBytes, req.Extensions, s.cfgStore.Get(), func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "duplicates", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.lastDupRes = res
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDuplicatesDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Paths []string `json:"paths"`
		Mode  string   `json:"mode"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeJSONError(w, http.StatusBadRequest, "silinecek dosya seçilmedi")
		return
	}
	s.mu.Lock()
	var groups []duplicates.DuplicateGroup
	if s.lastDupRes != nil {
		groups = s.lastDupRes.Groups
	}
	s.mu.Unlock()

	cfg := s.cfgStore.Get()
	res, err := duplicates.Delete(groups, req.Paths, req.Mode, cfg.ShredPasses, cfg, s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Kopya Dosyalar",
		FilesRemoved: res.FilesRemoved,
		BytesFreed:   res.BytesFreed,
		ItemsSkipped: res.ItemsSkipped,
		DurationMs:   res.DurationMs,
		Summary:      fmt.Sprintf("%d kopya dosya temizlendi (%s)", res.FilesRemoved, res.Mode),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRegistryScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	issues, err := s.regCleaner.Scan(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issues":  issues,
		"isAdmin": winapi.IsAdmin(),
	})
}

func (s *Server) handleRegistryClean(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeJSONError(w, http.StatusBadRequest, "temizlenecek girdi seçilmedi")
		return
	}
	res, err := s.regCleaner.Clean(r.Context(), req.IDs)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Kayıt Defteri",
		FilesRemoved: res.RemovedCount,
		ItemsSkipped: res.SkippedCount,
		Summary:      fmt.Sprintf("%d girdi temizlendi (yedek: %s)", res.RemovedCount, res.BackupFile),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRegistryBackups(w http.ResponseWriter, r *http.Request) {
	list, err := s.regCleaner.ListBackups()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backups":    list,
		"backupsDir": s.cfgStore.BackupsDir(),
	})
}

func (s *Server) handleRegistryRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Filename string `json:"filename"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Filename == "" {
		writeJSONError(w, http.StatusBadRequest, "yedek dosya adı gerekli")
		return
	}
	if err := s.regCleaner.RestoreBackup(r.Context(), req.Filename); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"restored": true})
}

func (s *Server) handleStartupList(w http.ResponseWriter, r *http.Request) {
	items, err := s.startupMgr.List(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":   items,
		"isAdmin": winapi.IsAdmin(),
	})
}

func (s *Server) handleStartupToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ID == "" {
		writeJSONError(w, http.StatusBadRequest, "kimlik gerekli")
		return
	}
	if err := s.startupMgr.Toggle(r.Context(), req.ID, req.Enabled); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePerfTelemetry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.perfMon.GetTelemetry())
}

func (s *Server) handlePerfProcesses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"processes": s.perfMon.ListProcesses(),
	})
}

func (s *Server) handlePerfEco(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ExeName string   `json:"exeName"`
		PIDs    []uint32 `json:"pids"`
		Enable  bool     `json:"enable"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ExeName == "" {
		writeJSONError(w, http.StatusBadRequest, "uygulama adı gerekli")
		return
	}
	cnt, err := s.perfMon.SetAppEcoMode(req.ExeName, req.PIDs, req.Enable)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": cnt, "enabled": req.Enable})
}

func (s *Server) handlePerfKill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ExeName string `json:"exeName"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ExeName == "" {
		writeJSONError(w, http.StatusBadRequest, "uygulama adı gerekli")
		return
	}
	if err := s.perfMon.KillApp(r.Context(), req.ExeName); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePerfTrim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	writeJSON(w, http.StatusOK, s.perfMon.TrimAllWorkingSets())
}

func (s *Server) handlePerfSchedule(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.perfMon.GetSchedule(r.Context()))
	case http.MethodPost:
		var req perf.ScheduleStatus
		if err := decodeJSON(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.perfMon.SetSchedule(r.Context(), req.Enabled, req.Frequency, req.Time, req.Day); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s.perfMon.GetSchedule(r.Context()))
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "GET veya POST gerekli")
	}
}

func (s *Server) handleSoftwareUpdates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.startTask(r.Context(), "software")
	defer cancel()
	list, err := s.softMgr.CheckUpdates(ctx)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updates": list})
}

func (s *Server) handleSoftwareUpdateOne(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ID == "" {
		writeJSONError(w, http.StatusBadRequest, "paket kimliği gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "software")
	defer cancel()
	err := s.softMgr.UpdateApp(ctx, req.ID, func(line string) {
		s.hub.Emit("log", map[string]string{"source": "winget", "line": line})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

func (s *Server) handleDriversList(w http.ResponseWriter, r *http.Request) {
	list, err := s.softMgr.ListDrivers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drivers": list})
}

func (s *Server) handleDriversCheckWU(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	updates, err := s.softMgr.CheckWindowsUpdateDrivers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updates": updates})
}

func (s *Server) handleInstalledApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.softMgr.ListInstalledApps()})
}

func (s *Server) handleUninstallApp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ID    string `json:"id"`
		Quiet bool   `json:"quiet"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ID == "" {
		writeJSONError(w, http.StatusBadRequest, "uygulama kimliği gerekli")
		return
	}
	app, err := s.softMgr.UninstallApp(req.ID, req.Quiet)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"launched": true, "app": app})
}

func (s *Server) handleScanLeftovers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Name      string `json:"name"`
		Publisher string `json:"publisher"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Name == "" {
		writeJSONError(w, http.StatusBadRequest, "uygulama adı gerekli")
		return
	}
	deep := s.softMgr.ScanDeepLeftovers(req.Name, req.Publisher)
	writeJSON(w, http.StatusOK, map[string]any{
		"leftovers":    deep.Folders,
		"folders":      deep.Folders,
		"shortcuts":    deep.Shortcuts,
		"registryKeys": deep.RegistryKeys,
	})
}

func (s *Server) handleShred(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Paths  []string `json:"paths"`
		Passes int      `json:"passes"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeJSONError(w, http.StatusBadRequest, "parçalanacak dosya/klasör seçin")
		return
	}
	cfg := s.cfgStore.Get()
	if req.Passes != 3 {
		req.Passes = 1
	}
	res, err := cleaner.ShredPaths(req.Paths, req.Passes, cfg, s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Güvenli Silme",
		FilesRemoved: res.FilesRemoved,
		BytesFreed:   res.BytesFreed,
		ItemsSkipped: res.ItemsSkipped,
		DurationMs:   res.DurationMs,
		Summary:      fmt.Sprintf("%d dosya %d geçişle kalıcı olarak silindi", res.FilesRemoved, req.Passes),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMaintenance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Action == "" {
		writeJSONError(w, http.StatusBadRequest, "bakım eylemi gerekli")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "maintenance")
	defer cancel()

	var lines []string
	err := tools.RunMaintenance(ctx, req.Action, func(line string) {
		lines = append(lines, line)
		s.hub.Emit("log", map[string]string{"source": req.Action, "line": line})
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": lines})
}

func (s *Server) handleRestorePoints(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := tools.ListRestorePoints(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"points":  list,
			"isAdmin": winapi.IsAdmin(),
		})
	case http.MethodPost:
		var req struct {
			Description string `json:"description"`
		}
		_ = decodeJSON(r, &req)
		if err := tools.CreateRestorePoint(r.Context(), req.Description); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"created": true})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "GET veya POST gerekli")
	}
}

func (s *Server) handleSysInfo(w http.ResponseWriter, r *http.Request) {
	info, err := tools.GetSystemInfo(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleCloudDrives(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"drives": tools.DetectCloudDrives()})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = safety.ErrEmptyPath
var _ = os.PathSeparator
