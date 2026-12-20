package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"cleanpulse/internal/config"
)

func TestAuthMiddleware(t *testing.T) {
	store, err := config.NewStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte(`<meta name="app-token" content="__APP_TOKEN__">`)},
	}
	srv := NewServer(ui, `C:\App`, store, nil)
	srv.baseURL = "http://127.0.0.1:18492"
	handler := srv.routes()

	// 1. Missing token -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Wrong origin -> 403
	req2 := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req2.Header.Set("X-App-Token", srv.Token())
	req2.Header.Set("Origin", "http://evil.example.com")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin, got %d", rec2.Code)
	}

	// 3. Valid token -> 200
	req3 := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req3.Header.Set("X-App-Token", srv.Token())
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", rec3.Code)
	}

	// 4. SSE /api/events with ?token= -> 200
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // immediately close SSE stream after headers
	req4 := httptest.NewRequest(http.MethodGet, "/api/events?token="+srv.Token(), nil).WithContext(ctx)
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("expected 200 on SSE with query token, got %d", rec4.Code)
	}

	// 5. /api/image-thumb without token -> 401
	req5 := httptest.NewRequest(http.MethodGet, `/api/image-thumb?path=C:\Windows\win.ini`, nil)
	rec5 := httptest.NewRecorder()
	handler.ServeHTTP(rec5, req5)
	if rec5.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/image-thumb without token, got %d", rec5.Code)
	}

	// 6. /api/image-thumb with valid token but path not in scan allowlist -> 403
	req6 := httptest.NewRequest(http.MethodGet, `/api/image-thumb?path=C:\Windows\win.ini&token=`+srv.Token(), nil)
	rec6 := httptest.NewRecorder()
	handler.ServeHTTP(rec6, req6)
	if rec6.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on non-allowlisted /api/image-thumb path, got %d", rec6.Code)
	}
}
