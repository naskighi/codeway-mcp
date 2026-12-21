package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestGateway_DelegableProfilesAndIsolation(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveServers([]domain.ServerConfig{
		{Name: "srv-pessoal", Command: "mock"},
		{Name: "srv-prof", Command: "mock"},
	})
	_ = store.SaveCatalog("srv-pessoal", "default", domain.ServerCatalog{
		Tools: []domain.ToolInfo{{Name: "agenda_pessoal", Description: "Personal calendar"}},
	})
	_ = store.SaveCatalog("srv-prof", "default", domain.ServerCatalog{
		Tools: []domain.ToolInfo{{Name: "jira_work", Description: "Work Jira"}},
	})

	pessoal := domain.Profile{
		Name:        "pessoal",
		Description: "MCPs pessoais",
		Access:      map[string]domain.ProfileServerAccess{"srv-pessoal": {Enabled: true}},
	}
	profissional := domain.Profile{
		Name:           "profissional",
		Description:    "MCPs trabalho",
		Access:         map[string]domain.ProfileServerAccess{"srv-prof": {Enabled: true}},
		SelfManagement: domain.SelfMgmtReadOnly,
	}
	adminProf := domain.Profile{
		Name:           "admin-prof",
		Access:         map[string]domain.ProfileServerAccess{},
		SelfManagement: domain.SelfMgmtAdmin,
	}
	router := domain.Profile{
		Name:            "router",
		Description:     "Roteador de contexto",
		Access:          map[string]domain.ProfileServerAccess{},
		AllowedProfiles: []string{"pessoal", "profissional"},
	}
	_ = store.SaveProfiles([]domain.Profile{pessoal, profissional, adminProf, router})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()
	sup.SyncFromConfig()

	gw := New(store, sup, logs)

	// 1. Isolated profile does NOT expose 'profile' arg in tools/list
	isoList, rpcErr := gw.dispatchRPC(context.Background(), pessoal, mcpproto.RPCRequest{Method: "tools/list"})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	isoBytes, _ := json.Marshal(isoList)
	if strings.Contains(string(isoBytes), `"Target profile`) {
		t.Fatalf("isolated profile should not expose profile routing parameter")
	}

	// 2. Isolated profile cannot switch to another profile
	denyRes, rpcErr := gw.dispatchRPC(context.Background(), pessoal, mcpproto.RPCRequest{
		Method: "tools/call",
		Params: map[string]any{
			"name":      "search_tools",
			"arguments": map[string]any{"profile": "profissional", "query": "*"},
		},
	})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	denyBytes, _ := json.Marshal(denyRes)
	if !strings.Contains(string(denyBytes), "ACCESS_DENIED") {
		t.Fatalf("expected ACCESS_DENIED when isolated profile requests another profile, got: %s", string(denyBytes))
	}

	// 3. Router profile initialize includes dynamic routing instructions & tools/list includes profile enum
	initRes, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{Method: "initialize"})
	initBytes, _ := json.Marshal(initRes)
	if !strings.Contains(string(initBytes), "Dynamic profile routing") || !strings.Contains(string(initBytes), "pessoal") || strings.Contains(string(initBytes), "profissional") {
		t.Fatalf("expected dynamic routing instructions with only pessoal on disabled router, got: %s", string(initBytes))
	}

	routerList, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{Method: "tools/list"})
	rlBytes, _ := json.Marshal(routerList)
	if !strings.Contains(string(rlBytes), `"enum":["pessoal"]`) {
		t.Fatalf("expected profile enum on router tools/list, got: %s", string(rlBytes))
	}

	// 4. Router with omitted profile requires explicit selection
	omitRes, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{
		Method: "tools/call",
		Params: map[string]any{
			"name":      "search_tools",
			"arguments": map[string]any{"query": "*"},
		},
	})
	omitBytes, _ := json.Marshal(omitRes)
	if !strings.Contains(string(omitBytes), "PROFILE_REQUIRED") {
		t.Fatalf("expected PROFILE_REQUIRED when router has no own servers and omits profile, got: %s", string(omitBytes))
	}

	// 5. Router can query 'pessoal' without seeing 'srv-prof'
	pRes, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{
		Method: "tools/call",
		Params: map[string]any{
			"name":      "search_tools",
			"arguments": map[string]any{"profile": "pessoal", "query": "*"},
		},
	})
	pBytes, _ := json.Marshal(pRes)
	if !strings.Contains(string(pBytes), "agenda_pessoal") || strings.Contains(string(pBytes), "jira_work") {
		t.Fatalf("expected only pessoal tools, got: %s", string(pBytes))
	}

	// 6. Router cannot escalate to 'profissional' (readonly) if router is 'disabled'
	escRes, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{
		Method: "tools/call",
		Params: map[string]any{
			"name":      "search_tools",
			"arguments": map[string]any{"profile": "profissional", "query": "*"},
		},
	})
	escBytes, _ := json.Marshal(escRes)
	if !strings.Contains(string(escBytes), "PRIVILEGE_ESCALATION") {
		t.Fatalf("expected PRIVILEGE_ESCALATION when disabled router targets readonly profile, got: %s", string(escBytes))
	}

	// 7. Router cannot access unlisted profile 'admin-prof'
	unlistedRes, _ := gw.dispatchRPC(context.Background(), router, mcpproto.RPCRequest{
		Method: "tools/call",
		Params: map[string]any{
			"name":      "search_tools",
			"arguments": map[string]any{"profile": "admin-prof", "query": "*"},
		},
	})
	unlistedBytes, _ := json.Marshal(unlistedRes)
	if !strings.Contains(string(unlistedBytes), "ACCESS_DENIED") {
		t.Fatalf("expected ACCESS_DENIED for unlisted profile, got: %s", string(unlistedBytes))
	}

	// 8. search_tools calls are recorded in logstore (both success and error)
	searchEntries, err := logs.Query(logstore.QueryFilters{Type: "search_tools", Limit: 20})
	if err != nil {
		t.Fatalf("logs.Query(search_tools) failed: %v", err)
	}
	if len(searchEntries) < 2 {
		t.Fatalf("expected search_tools log entries for both success and error calls, got %d", len(searchEntries))
	}
}

func TestGateway_RemoteBearerAuth(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	plainTok, tokHash, err := config.GenerateProfileToken()
	if err != nil {
		t.Fatal(err)
	}
	_ = store.SaveProfiles([]domain.Profile{
		{Name: "cloud", Access: map[string]domain.ProfileServerAccess{}, TokenHash: tokHash},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	gw := New(store, sup, logs)
	gw.SetRemoteConfig(true, "https://mcp.example.com")
	h := gw.Handler()

	// 1. Missing Bearer token -> 401
	req := httptest.NewRequest(http.MethodPost, "https://mcp.example.com/mcp/cloud", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	req.Host = "mcp.example.com"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer token, got %d", rec.Code)
	}

	// 2. Invalid Bearer token -> 401
	reqBad := httptest.NewRequest(http.MethodPost, "https://mcp.example.com/mcp/cloud", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqBad.RemoteAddr = "203.0.113.10:12345"
	reqBad.Host = "mcp.example.com"
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer cw_wrong")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong Bearer token, got %d", recBad.Code)
	}

	// 3. Valid Bearer token with matching PublicOrigin -> 200
	reqOK := httptest.NewRequest(http.MethodPost, "https://mcp.example.com/mcp/cloud", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	reqOK.RemoteAddr = "203.0.113.10:12345"
	reqOK.Host = "mcp.example.com"
	reqOK.Header.Set("Origin", "https://mcp.example.com")
	reqOK.Header.Set("Content-Type", "application/json")
	reqOK.Header.Set("Authorization", "Bearer "+plainTok)
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid remote Bearer request, got %d: %s", recOK.Code, recOK.Body.String())
	}
}
