package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestGateway_InitializeAndResourcesPromptsList(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	_ = store.SaveServers([]domain.ServerConfig{
		{Name: "docs", Description: "Docs server", Command: "mock"},
		{Name: "hidden", Description: "Blocked server", Command: "mock"},
	})
	_ = store.SaveCatalog("docs", "default", domain.ServerCatalog{
		Resources: []domain.ResourceInfo{
			{URI: "docs://readme", Name: "README", MimeType: "text/markdown"},
		},
		Prompts: []domain.PromptInfo{
			{Name: "summarize", Description: "Summarize doc"},
		},
	})
	_ = store.SaveCatalog("hidden", "default", domain.ServerCatalog{
		Resources: []domain.ResourceInfo{
			{URI: "secret://keys", Name: "Keys"},
		},
		Prompts: []domain.PromptInfo{
			{Name: "dump", Description: "Dump"},
		},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name: "dev",
		Access: map[string]domain.ProfileServerAccess{
			"docs": {Enabled: true},
		},
	}

	gw := New(store, sup, logs)

	initRes, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "initialize"})
	if rpcErr != nil {
		t.Fatalf("initialize error: %+v", rpcErr)
	}
	initBytes, _ := json.Marshal(initRes)
	var initMap map[string]any
	_ = json.Unmarshal(initBytes, &initMap)
	caps := initMap["capabilities"].(map[string]any)
	if caps["resources"] == nil || caps["prompts"] == nil {
		t.Fatalf("expected resources and prompts capabilities, got: %+v", caps)
	}

	resList, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "resources/list"})
	if rpcErr != nil {
		t.Fatalf("resources/list error: %+v", rpcErr)
	}
	resBytes, _ := json.Marshal(resList)
	var resMap struct {
		Resources []domain.ResourceInfo `json:"resources"`
	}
	_ = json.Unmarshal(resBytes, &resMap)
	if len(resMap.Resources) != 1 || resMap.Resources[0].URI != "docs://readme" {
		t.Fatalf("expected only authorized docs://readme resource, got: %+v", resMap.Resources)
	}

	prList, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "prompts/list"})
	if rpcErr != nil {
		t.Fatalf("prompts/list error: %+v", rpcErr)
	}
	prBytes, _ := json.Marshal(prList)
	var prMap struct {
		Prompts []domain.PromptInfo `json:"prompts"`
	}
	_ = json.Unmarshal(prBytes, &prMap)
	if len(prMap.Prompts) != 1 || prMap.Prompts[0].Name != "docs/summarize" {
		t.Fatalf("expected only authorized docs/summarize prompt, got: %+v", prMap.Prompts)
	}
}

func TestGateway_SecurityGuard(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveProfiles([]domain.Profile{
		{Name: "default", Access: map[string]domain.ProfileServerAccess{}},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	gw := New(store, sup, logs)
	h := gw.Handler()

	// Cross-origin POST blocked
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3847"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// text/plain POST blocked
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3847"
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %d", rec.Code)
	}

	// Valid MCP JSON-RPC client without Origin succeeds
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3847"
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid initialize POST, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGateway_SessionValidationAndTTL(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveProfiles([]domain.Profile{
		{Name: "default", Access: map[string]domain.ProfileServerAccess{}},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	gw := New(store, sup, logs)
	gw.sessionTTL = 20 * time.Millisecond
	h := gw.Handler()

	// 1. Unknown session ID on POST returns 404
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3847"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", "non-existent-sid")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown session ID, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Initialize creates a valid session, which expires after sessionTTL
	initReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	initReq.RemoteAddr = "127.0.0.1:50000"
	initReq.Host = "127.0.0.1:3847"
	initReq.Header.Set("Content-Type", "application/json")
	initRec := httptest.NewRecorder()
	h.ServeHTTP(initRec, initReq)
	sid := initRec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("expected Mcp-Session-Id on initialize")
	}

	time.Sleep(35 * time.Millisecond)
	if len(gw.GetActiveSessions()) != 0 {
		t.Fatalf("expected expired session to be excluded from GetActiveSessions")
	}

	reqExp := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3847/mcp/default", bytes.NewBufferString(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	reqExp.RemoteAddr = "127.0.0.1:50000"
	reqExp.Host = "127.0.0.1:3847"
	reqExp.Header.Set("Content-Type", "application/json")
	reqExp.Header.Set("Mcp-Session-Id", sid)
	recExp := httptest.NewRecorder()
	h.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for expired session ID, got %d", recExp.Code)
	}
}
