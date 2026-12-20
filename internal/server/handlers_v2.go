package server

import (
	"fmt"
	"net/http"
	"strings"

	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/disk"
	"cleanpulse/internal/duplicates"
	"cleanpulse/internal/safety"
	"cleanpulse/internal/tweaks"
	"cleanpulse/internal/winapi"
)

// --- Winapp2.ini Community Rules ---

func (s *Server) handleWinapp2Status(w http.ResponseWriter, r *http.Request) {
	st := cleaner.GetWinapp2Status(s.cfgStore.Winapp2Path(), s.appDir, s.cfgStore.DataDir())
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  st,
		"enabled": s.cfgStore.Get().EnableWinapp2,
	})
}

func (s *Server) handleWinapp2Sync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	st, err := cleaner.SyncWinapp2(r.Context(), s.cfgStore.Winapp2Path(), s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	cfg := s.cfgStore.Get()
	cfg.EnableWinapp2 = true
	_, _ = s.cfgStore.Update(cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  st,
		"enabled": true,
	})
}

func (s *Server) handleWinapp2Remove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeJSONError(w, http.StatusMethodNotAllowed, "DELETE gerekli")
		return
	}
	if err := cleaner.RemoveWinapp2(s.cfgStore.Winapp2Path()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg := s.cfgStore.Get()
	cfg.EnableWinapp2 = false
	_, _ = s.cfgStore.Update(cfg)
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

// --- SQLite VACUUM Optimizer ---

func (s *Server) handleSQLiteScan(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": cleaner.DiscoverSQLiteTargets(),
	})
}

func (s *Server) handleSQLiteOptimize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeJSONError(w, http.StatusBadRequest, "sıkıştırılacak veritabanı seçilmedi")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "cleaner")
	defer cancel()

	res, err := cleaner.OptimizeTargets(ctx, req.IDs, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "cleaner", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if res.OptimizedCount > 0 {
		_ = s.cfgStore.AddHistory(config.HistoryEntry{
			Type:         "SQLite Sıkıştırma",
			FilesRemoved: res.OptimizedCount,
			BytesFreed:   res.TotalSavedBytes,
			ItemsSkipped: res.SkippedCount,
			Summary:      fmt.Sprintf("%d tarayıcı veritabanı sıkıştırıldı (VACUUM)", res.OptimizedCount),
		})
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Disk Snapshots & Diff ---

func (s *Server) handleDiskSnapshots(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"snapshots": disk.ListSnapshots(s.cfgStore.SnapshotsDir()),
		})
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if id == "" {
			writeJSONError(w, http.StatusBadRequest, "kimlik gerekli")
			return
		}
		if err := disk.DeleteSnapshot(s.cfgStore.SnapshotsDir(), id); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "GET veya DELETE gerekli")
	}
}

func (s *Server) handleDiskSnapshotDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		OlderID string `json:"olderId"`
		NewerID string `json:"newerId"`
	}
	if err := decodeJSON(r, &req); err != nil || req.OlderID == "" || req.NewerID == "" {
		writeJSONError(w, http.StatusBadRequest, "iki anlık görüntü seçin")
		return
	}
	diff, err := disk.DiffSnapshots(s.cfgStore.SnapshotsDir(), req.OlderID, req.NewerID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

// --- Similar Photos (Perceptual dHash) ---

func (s *Server) handleSimilarScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Roots       []string `json:"roots"`
		MaxDistance int      `json:"maxDistance"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Roots) == 0 {
		writeJSONError(w, http.StatusBadRequest, "taranacak klasör seçin")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "duplicates")
	defer cancel()

	res, err := duplicates.ScanSimilar(ctx, req.Roots, req.MaxDistance, s.cfgStore.Get(), func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "duplicates", "pct": pct, "msg": msg})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	allowed := make(map[string]bool)
	for _, g := range res.Groups {
		for _, p := range g.Photos {
			allowed[safety.NormalizePath(p.Path)] = true
		}
	}
	s.mu.Lock()
	s.lastSimRes = res
	s.allowedThumbs = allowed
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSimilarDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		Paths []string `json:"paths"`
		Mode  string   `json:"mode"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.Paths) == 0 {
		writeJSONError(w, http.StatusBadRequest, "silinecek fotoğraf seçilmedi")
		return
	}
	s.mu.Lock()
	var groups []duplicates.SimilarGroup
	if s.lastSimRes != nil {
		groups = s.lastSimRes.Groups
	}
	s.mu.Unlock()

	cfg := s.cfgStore.Get()
	res, err := duplicates.DeleteSimilar(groups, req.Paths, req.Mode, cfg.ShredPasses, cfg, s.appDir, s.cfgStore.DataDir())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.cfgStore.AddHistory(config.HistoryEntry{
		Type:         "Benzer Fotoğraflar",
		FilesRemoved: res.FilesRemoved,
		BytesFreed:   res.BytesFreed,
		ItemsSkipped: res.ItemsSkipped,
		DurationMs:   res.DurationMs,
		Summary:      fmt.Sprintf("%d benzer fotoğraf temizlendi (%s)", res.FilesRemoved, res.Mode),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleImageThumb(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		writeJSONError(w, http.StatusBadRequest, "path gerekli")
		return
	}
	norm := safety.NormalizePath(p)
	s.mu.Lock()
	ok := s.allowedThumbs != nil && s.allowedThumbs[norm]
	s.mu.Unlock()
	if !ok {
		writeJSONError(w, http.StatusForbidden, "bu görsel yoluna önizleme izni yok")
		return
	}
	jpg, err := duplicates.RenderThumbnailJPEG(p, 180)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(jpg)
}

// --- Batch Winget Update & Ignore/Pin ---

func (s *Server) handleSoftwareUpdateBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeJSONError(w, http.StatusBadRequest, "güncellenecek paket seçilmedi")
		return
	}
	ctx, cancel := s.startTask(r.Context(), "software")
	defer cancel()

	res, err := s.softMgr.UpdateBatch(ctx, req.IDs, func(pct int, msg string) {
		s.hub.Emit("progress", map[string]any{"task": "software", "pct": pct, "msg": msg})
	}, func(line string) {
		s.hub.Emit("log", map[string]string{"source": "winget", "line": line})
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSoftwareIgnore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Ignore bool   `json:"ignore"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.ID) == "" {
		writeJSONError(w, http.StatusBadRequest, "paket kimliği gerekli")
		return
	}
	cfg := s.cfgStore.Get()
	var next []string
	found := false
	for _, id := range cfg.IgnoredWingetIDs {
		if strings.EqualFold(id, req.ID) {
			found = true
			if req.Ignore {
				next = append(next, id)
			}
			continue
		}
		next = append(next, id)
	}
	if req.Ignore && !found {
		next = append(next, req.ID)
	}
	cfg.IgnoredWingetIDs = next
	saved, err := s.cfgStore.Update(cfg)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ignoredWingetIds": saved.IgnoredWingetIDs})
}

// --- Windows 11 Privacy Tweaks & Optional Appx ---

func (s *Server) handleTweaksList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"tweaks":  tweaks.ListTweaks(),
		"isAdmin": winapi.IsAdmin(),
	})
}

func (s *Server) handleTweaksApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Enable bool   `json:"enable"`
	}
	if err := decodeJSON(r, &req); err != nil || req.ID == "" {
		writeJSONError(w, http.StatusBadRequest, "ayar kimliği gerekli")
		return
	}
	updated, err := tweaks.ApplyTweak(req.ID, req.Enable)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleAppxList(w http.ResponseWriter, r *http.Request) {
	items, err := tweaks.ListRemovableAppx(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": items})
}

func (s *Server) handleAppxRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST gerekli")
		return
	}
	var req struct {
		PackageFullName string `json:"packageFullName"`
		Name            string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil || req.PackageFullName == "" || req.Name == "" {
		writeJSONError(w, http.StatusBadRequest, "paket bilgisi gerekli")
		return
	}
	if err := tweaks.RemoveAppx(r.Context(), req.PackageFullName, req.Name); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}
