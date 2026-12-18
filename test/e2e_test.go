package test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/adminapi"
	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestEndToEndCodeModeMultiInstanceLazyStart(t *testing.T) {
	tmp := t.TempDir()

	// Build mockmcp binary for real stdio MCP child processes
	mockBin := filepath.Join(tmp, "mockmcp")
	if runtime.GOOS == "windows" {
		mockBin += ".exe"
	}
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		goExe += ".exe"
	}
	buildCmd := exec.Command(goExe, "build", "-o", mockBin, "./testdata/mockmcp")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build mockmcp: %v\n%s", err, string(out))
	}

	store := config.NewStore(filepath.Join(tmp, "cfg"))
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	logs, err := logstore.Open(filepath.Join(tmp, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	// Configure mock-db with two lazy instances: banco-a and banco-b
	err = store.SaveServers([]domain.ServerConfig{
		{
			Name:        "mock-db",
			Description: "Mock SQL database",
			Command:     mockBin,
			Lifecycle:   domain.LifecycleLazy,
			Instances: []domain.InstanceConfig{
				{Name: "banco-a", Description: "Origem A", Env: map[string]string{"INSTANCE_DB_NAME": "banco_a"}},
				{Name: "banco-b", Description: "Destino B", Env: map[string]string{"INSTANCE_DB_NAME": "banco_b"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Pre-populate catalog cache as if discovered previously, keeping instances hibernated!
	_ = store.SaveCatalog("mock-db", "banco-a", domain.ServerCatalog{
		Tools: []domain.ToolInfo{
			{Name: "query_users", Description: "Query users", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"activeOnly": map[string]any{"type": "boolean"}}}},
			{Name: "insert_audit", Description: "Insert audit", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"summary": map[string]any{"type": "string"}, "count": map[string]any{"type": "number"}}, "required": []any{"summary", "count"}}},
		},
	})

	_ = store.SaveProfiles([]domain.Profile{
		{
			Name:           "analise",
			Description:    "Acesso aos bancos A e B",
			Access:         map[string]domain.ProfileServerAccess{"mock-db": {Enabled: true}},
			SelfManagement: domain.SelfMgmtAdmin,
		},
	})

	sup.StartAlwaysOn(context.Background())

	// Verify both instances start hibernated (lazy start)
	for _, st := range sup.GetStatuses() {
		if st.State != domain.StateHibernated {
			t.Fatalf("expected hibernated on boot for lazy instance %s/%s, got %s", st.ServerName, st.InstanceName, st.State)
		}
	}

	gw := gateway.New(store, sup, logs)
	adm := adminapi.New(store, sup, logs, gw, nil)

	gwSrv := httptest.NewServer(gw.Handler())
	defer gwSrv.Close()
	admSrv := httptest.NewServer(adm.Handler())
	defer admSrv.Close()

	// 1. Initialize MCP session on /mcp/analise
	initReq, _ := http.NewRequest(http.MethodPost, gwSrv.URL+"/mcp/analise", strings.NewReader(`{
		"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"e2e","version":"1.0"}}
	}`))
	initReq.Header.Set("Content-Type", "application/json")
	initResp, err := http.DefaultClient.Do(initReq)
	if err != nil {
		t.Fatal(err)
	}
	sid := initResp.Header.Get("Mcp-Session-Id")
	_ = initResp.Body.Close()
	if sid == "" {
		t.Fatalf("expected Mcp-Session-Id header")
	}

	// 2. Call tools/list -> must ONLY expose search_tools & execute (no passthrough)
	listResp := postMCP(t, gwSrv.URL+"/mcp/analise", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if !strings.Contains(listResp, "search_tools") || !strings.Contains(listResp, "execute") || strings.Contains(listResp, "query_users") {
		t.Fatalf("expected exclusive One-Shot Pipeline tools, got: %s", listResp)
	}

	// 3. Call search_tools -> deduplicated TS signatures with banco-a & banco-b
	searchResp := postMCP(t, gwSrv.URL+"/mcp/analise", sid, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_tools","arguments":{"query":"users"}}}`)
	if !strings.Contains(searchResp, "banco-a") || !strings.Contains(searchResp, "banco-b") {
		t.Fatalf("expected both instances in search_tools output, got: %s", searchResp)
	}

	// 4. Call execute -> single TS script reading from banco-a, filtering in memory, writing to banco-b (wakes both lazy instances!)
	script := `
		const users = await mock_db.with("banco-a").query_users({ activeOnly: false });
		const active = users.filter((u: any) => u.active);
		const audit = await mock_db.with("banco-b").insert_audit({
			summary: "Active users from " + users[0].db,
			count: active.length
		});
		return { total: users.length, activeCount: active.length, audit };
	`
	execPayload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "execute",
			"arguments": map[string]any{"code": script},
		},
	})
	execResp := postMCP(t, gwSrv.URL+"/mcp/analise", sid, string(execPayload))
	if !strings.Contains(execResp, "activeCount") || !strings.Contains(execResp, "banco_b") || !strings.Contains(execResp, "banco_a") || !strings.Contains(execResp, `"isError":`) && strings.Contains(execResp, `"isError":true`) {
		t.Fatalf("unexpected One-Shot Pipeline execute result: %s", execResp)
	}

	// 5. Verify both lazy instances are now online
	for _, st := range sup.GetStatuses() {
		if st.State != domain.StateOnline {
			t.Fatalf("expected instance %s/%s online after lazy wake, got %s", st.ServerName, st.InstanceName, st.State)
		}
	}

	// 6. Verify self-management via One-Shot Pipeline creates a new profile
	adminPayload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "execute",
			"arguments": map[string]any{
				"code": `return await codeway_mcp.create_profile({ name: "criado-via-agente", description: "Auto", selfManagement: "readonly" });`,
			},
		},
	})
	adminResp := postMCP(t, gwSrv.URL+"/mcp/analise", sid, string(adminPayload))
	if !strings.Contains(adminResp, "criado-via-agente") {
		t.Fatalf("expected self-admin create_profile to succeed, got: %s", adminResp)
	}

	// 7. Verify SQLite audit logs recorded code_exec + tool_call + self_admin
	logHTTP, err := http.Get(admSrv.URL + "/api/logs?limit=20")
	if err != nil {
		t.Fatal(err)
	}
	defer logHTTP.Body.Close()
	var entries []domain.LogEntry
	if err := json.NewDecoder(logHTTP.Body).Decode(&entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) < 4 {
		t.Fatalf("expected at least 4 audit log entries, got %d", len(entries))
	}
}

func postMCP(t *testing.T, url, sid, body string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", sid)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("MCP POST failed: %v", err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return buf.String()
}
