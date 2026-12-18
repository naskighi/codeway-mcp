package adminapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func newTestAdminServer(t *testing.T) *Server {
	t.Helper()
	tmp := t.TempDir()
	store := config.NewStore(filepath.Join(tmp, "cfg"))
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	logs, err := logstore.Open(filepath.Join(tmp, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })

	sup := supervisor.New(store, logs)
	t.Cleanup(sup.Shutdown)

	gw := gateway.New(store, sup, logs)
	return New(store, sup, logs, gw, nil)
}

func TestAdminAPI_SecurityAndMethodEnforcement(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()

	// 1. Cross-origin POST must be blocked (CSRF protection)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"pwn","command":"calc"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// 2. Simple CORS POST (text/plain) must be blocked
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"pwn","command":"calc"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %d", rec.Code)
	}

	// 3. DNS rebinding Host must be blocked
	req = httptest.NewRequest(http.MethodGet, "http://evil.example:3848/api/system/status", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "evil.example:3848"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid Host, got %d", rec.Code)
	}

	// 4. State-changing server actions must reject GET
	for _, action := range []string{"start", "stop", "refresh", "rename"} {
		req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3848/api/servers/demo/"+action, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		req.Host = "127.0.0.1:3848"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET /api/servers/demo/%s: expected 405, got %d", action, rec.Code)
		}
	}

	// 5. Valid same-origin POST with application/json succeeds
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"demo","type":"stdio","command":"echo"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Origin", "http://127.0.0.1:3848")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid POST /api/servers, got %d: %s", rec.Code, rec.Body.String())
	}
}
