package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
)

func TestExpandBracedEnv_Precedence(t *testing.T) {
	t.Setenv("CODEWAY_TEST_TOKEN", "from-os")
	t.Setenv("CODEWAY_TEST_ONLY_OS", "os-only")

	cfgEnv := resolveEnvMap(map[string]string{
		"CODEWAY_TEST_TOKEN": "from-server",
		"DERIVED":            "prefix-${CODEWAY_TEST_ONLY_OS}",
	})

	if got := expandBracedEnv("--token=${CODEWAY_TEST_TOKEN}", cfgEnv); got != "--token=from-server" {
		t.Fatalf("expected server/instance env to override OS env, got %q", got)
	}
	if got := expandBracedEnv("--other=${CODEWAY_TEST_ONLY_OS}", cfgEnv); got != "--other=os-only" {
		t.Fatalf("expected OS env fallback, got %q", got)
	}
	if got := expandBracedEnv("--derived=${DERIVED}", cfgEnv); got != "--derived=prefix-os-only" {
		t.Fatalf("expected derived env expansion, got %q", got)
	}
	if got := expandBracedEnv("p@ss$word", cfgEnv); got != "p@ss$word" {
		t.Fatalf("expected bare $ to remain untouched, got %q", got)
	}
}

func TestSupervisor_StopInstanceStateAndAutoBackoff(t *testing.T) {
	tmp := t.TempDir()
	st := config.NewStore(tmp + "/cfg")
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	settings := st.GetSettings()
	settings.AutoBackoff = false
	_ = st.SaveSettings(settings)

	_ = st.SaveServers([]domain.ServerConfig{
		{Name: "lazy-srv", Command: "mock", Lifecycle: domain.LifecycleLazy},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := New(st, logs)
	defer sup.Shutdown()
	sup.SyncFromConfig()

	if err := sup.StopInstance("lazy-srv", "default"); err != nil {
		t.Fatalf("StopInstance failed: %v", err)
	}
	for _, status := range sup.GetStatuses() {
		if status.ServerName == "lazy-srv" && status.State != domain.StateHibernated {
			t.Fatalf("expected lazy-srv to be hibernated after StopInstance, got %s", status.State)
		}
	}
}

func TestRuntimeConfigChanged(t *testing.T) {
	base := domain.EffectiveInstance{
		ServerName:  "srv",
		Transport:   domain.TransportStdio,
		Command:     "npx",
		Args:        []string{"-y", "pkg"},
		Env:         map[string]string{"KEY": "v1"},
		Description: "old",
	}
	same := base
	same.Description = "new description only"
	if runtimeConfigChanged(base, same) {
		t.Fatalf("description change should not trigger runtime restart")
	}

	diffEnv := base
	diffEnv.Env = map[string]string{"KEY": "v2"}
	if !runtimeConfigChanged(base, diffEnv) {
		t.Fatalf("expected env change to trigger runtimeConfigChanged")
	}
}

func TestSupervisor_AutoReconnectsOnSessionExpired(t *testing.T) {
	var initCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sid := r.Header.Get("Mcp-Session-Id")

		switch req.Method {
		case "initialize":
			n := initCount.Add(1)
			w.Header().Set("Mcp-Session-Id", fmt.Sprintf("sess-%d", n))
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%v,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"http-mock","version":"1.0"}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%v,"result":{"tools":[{"name":"echo","description":"Echo"}]}}`, req.ID)
		case "tools/call":
			// Simulate session expiration on sess-1; sess-2 succeeds
			if sid == "sess-1" {
				http.Error(w, "session expired", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%v,"result":{"content":[{"type":"text","text":"ok-after-reconnect"}]}}`, req.ID)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	st := config.NewStore(tmp + "/cfg")
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SaveServers([]domain.ServerConfig{
		{Name: "remote-http", Type: domain.TransportStreamableHTTP, URL: srv.URL},
	})
	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := New(st, logs)
	defer sup.Shutdown()
	sup.SyncFromConfig()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// First CallTool hits expired sess-1 -> must auto-reconnect to sess-2 and succeed transparently!
	res, err := sup.CallTool(ctx, "remote-http", "default", "echo", map[string]any{})
	if err != nil {
		t.Fatalf("expected transparent reconnect on CallTool, got error: %v", err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "ok-after-reconnect" {
		t.Fatalf("unexpected CallTool result: %+v", res)
	}
	if initCount.Load() != 2 {
		t.Fatalf("expected 2 initialize handshakes (initial + reconnect), got %d", initCount.Load())
	}
}

func TestSupervisor_StartupSemaphoreRespectsContext(t *testing.T) {
	tmp := t.TempDir()
	st := config.NewStore(tmp + "/cfg")
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SaveServers([]domain.ServerConfig{
		{Name: "svc", Type: domain.TransportStreamableHTTP, URL: "http://127.0.0.1:1/mcp"},
	})
	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := New(st, logs)
	defer sup.Shutdown()
	sup.SyncFromConfig()

	// Saturate the startup semaphore to verify queued starts respect context cancellation.
	for i := 0; i < cap(sup.startSem); i++ {
		sup.startSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(sup.startSem); i++ {
			<-sup.startSem
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := sup.StartInstance(ctx, "svc", "default"); err == nil {
		t.Fatalf("expected context deadline error while startup semaphore is saturated")
	}
}
