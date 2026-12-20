package adminapi

import (
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func newRestartTestServer(t *testing.T, onStop func()) *Server {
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
	return New(store, sup, logs, gateway.New(store, sup, logs), onStop)
}

func TestAdminAPI_SelfRestartExitMode(t *testing.T) {
	t.Setenv("CODEWAY_RESTART_MODE", "exit")
	var stopped atomic.Bool
	h := newRestartTestServer(t, func() { stopped.Store(true) }).Handler()

	if rec := adminDo(t, h, http.MethodGet, "/api/system/self-restart", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET must be 405, got %d", rec.Code)
	}

	rec := adminDo(t, h, http.MethodPost, "/api/system/self-restart", "{}")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"exit"`) {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for !stopped.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !stopped.Load() {
		t.Fatal("onStop must be called so the process exits")
	}
}

func TestAdminAPI_SelfRestartUnavailableWithoutStopHook(t *testing.T) {
	t.Setenv("CODEWAY_RESTART_MODE", "exit")
	h := newRestartTestServer(t, nil).Handler()
	if rec := adminDo(t, h, http.MethodPost, "/api/system/self-restart", "{}"); rec.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 without a stop hook, got %d", rec.Code)
	}
}
