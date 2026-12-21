package codemode

import (
	"context"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestDeduplicatedSignaturesAndSelfAdmin(t *testing.T) {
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
		{
			Name:        "sqlserver",
			Description: "Corp SQL",
			Command:     "mock",
			Instances: []domain.InstanceConfig{
				{Name: "banco-a", Description: "Financeiro"},
				{Name: "banco-b", Description: "RH"},
			},
		},
	})
	_ = store.SaveCatalog("sqlserver", "banco-a", domain.ServerCatalog{
		Tools: []domain.ToolInfo{
			{
				Name:        "query",
				Description: "Run SQL query",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"sql": map[string]any{"type": "string"},
					},
					"required": []any{"sql"},
				},
			},
		},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name: "analise",
		Access: map[string]domain.ProfileServerAccess{
			"sqlserver": {Enabled: true},
		},
		SelfManagement: domain.SelfMgmtAdmin,
	}
	_ = store.SaveProfiles([]domain.Profile{prof})

	res := SearchTools(store, sup, prof, "sql", "", 20)
	if res.Servers != 1 || res.MatchCount != 1 {
		t.Fatalf("expected deduplicated 1 server / 1 tool, got servers=%d matches=%d", res.Servers, res.MatchCount)
	}
	if !strings.Contains(res.Signatures, `with(instance: "banco-a" | "banco-b")`) {
		t.Fatalf("expected multi-instance signature, got:\n%s", res.Signatures)
	}

	// Test sandbox isolation + TS transpilation + self-protection
	sb := NewSandbox(store, sup, logs)
	execRes, err := sb.Execute(context.Background(), prof, ExecRequest{
		Code: `
			interface Check { hasProcess: boolean; hasRequire: boolean; }
			const check: Check = {
				hasProcess: typeof (globalThis as any).process !== "undefined",
				hasRequire: typeof (globalThis as any).require !== "undefined",
			};
			const profiles = await codeway_mcp.list_profiles();
			console.log("profiles:", profiles.length);
			return { check, count: profiles.length };
		`,
	})
	if err != nil {
		t.Fatalf("sandbox execute failed: %v", err)
	}
	m := execRes.Value.(map[string]any)
	chk := m["check"].(map[string]any)
	if chk["hasProcess"] != false || chk["hasRequire"] != false {
		t.Fatalf("sandbox leaked host globals: %+v", chk)
	}

	// Self-protection: cannot delete active profile
	_, err = sb.Execute(context.Background(), prof, ExecRequest{
		Code: `await codeway_mcp.delete_profile({ name: "analise" });`,
	})
	if err == nil || !strings.Contains(err.Error(), "SELF_PROTECTION_VIOLATION") {
		t.Fatalf("expected SELF_PROTECTION_VIOLATION, got: %v", err)
	}

	// Infinite loop must be interrupted by timeout
	_, err = sb.Execute(context.Background(), prof, ExecRequest{
		Code:      `while (true) {}`,
		TimeoutMs: 200,
	})
	if err == nil {
		t.Fatalf("expected timeout error on infinite loop")
	}
}

func TestSearchTools_AutoIndexesUncachedMockServer(t *testing.T) {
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
		{
			Name:        "sqlserver",
			Description: "Corp SQL",
			Command:     "mock",
			Instances: []domain.InstanceConfig{
				{Name: "banco-a", Description: "Financeiro"},
			},
		},
		{
			Name:        "broken-mcp",
			Description: "Uncached failing server",
			Command:     "nonexistent-mcp-binary-xyz-12345",
		},
	})
	_ = store.SaveCatalog("sqlserver", "banco-a", domain.ServerCatalog{
		Tools: []domain.ToolInfo{
			{
				Name:        "query",
				Description: "Execute SQL",
			},
		},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name: "dev",
		Access: map[string]domain.ProfileServerAccess{
			"sqlserver":  {Enabled: true, Instances: []string{"banco-a"}},
			"broken-mcp": {Enabled: true},
		},
	}

	res := SearchTools(store, sup, prof, "query", "", 20)
	if !strings.Contains(res.Signatures, `namespace sqlserver`) || !strings.Contains(res.Signatures, `query(`) {
		t.Fatalf("expected cached sqlserver tool in output, got:\n%s", res.Signatures)
	}

	var brokenErr string
	for _, st := range sup.GetStatuses() {
		if st.ServerName == "broken-mcp" {
			brokenErr = st.LastError
			break
		}
	}
	if brokenErr == "" {
		t.Fatalf("expected auto-indexing to attempt starting uncached broken-mcp and record LastError")
	}
}

func TestSearchToolsDetailed_ServersSummary(t *testing.T) {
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
		{Name: "alpha", Description: "Alpha service", Command: "mock"},
		{Name: "beta", Description: "Beta service", Command: "mock"},
	})
	_ = store.SaveCatalog("alpha", "default", domain.ServerCatalog{
		Tools: []domain.ToolInfo{{Name: "a1", Description: "Tool A1"}, {Name: "a2", Description: "Tool A2"}},
	})
	_ = store.SaveCatalog("beta", "default", domain.ServerCatalog{
		Tools: []domain.ToolInfo{{Name: "b1", Description: "Tool B1"}},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name: "dev",
		Access: map[string]domain.ProfileServerAccess{
			"alpha": {Enabled: true},
			"beta":  {Enabled: true},
		},
	}

	// 1. detail="servers" returns compact server list without tool signatures
	srvOnly := SearchToolsDetailed(store, sup, prof, "*", "", 30, "servers")
	if srvOnly.Servers != 2 {
		t.Fatalf("expected 2 servers, got %d", srvOnly.Servers)
	}
	if !strings.Contains(srvOnly.Signatures, "alpha [default: hibernated] (2 tools)") ||
		!strings.Contains(srvOnly.Signatures, "beta [default: hibernated] (1 tools)") {
		t.Fatalf("unexpected server summary:\n%s", srvOnly.Signatures)
	}
	if strings.Contains(srvOnly.Signatures, "declare namespace") {
		t.Fatalf("expected no TypeScript tool signatures in detail=servers mode, got:\n%s", srvOnly.Signatures)
	}

	// 2. query="*" with limit=1 still includes the server index header so beta is visible
	browse := SearchToolsDetailed(store, sup, prof, "*", "", 1, "signatures")
	if !strings.Contains(browse.Signatures, "beta [default: hibernated] (1 tools)") {
		t.Fatalf("expected server index header to include beta even with limit=1, got:\n%s", browse.Signatures)
	}
}

func TestRenderServerSignature_NoArgsHintsAndOutputSchema(t *testing.T) {
	sig := RenderServerSignature("svc", "Service", []InstanceSummary{{Name: "default", State: domain.StateOnline}}, []domain.ToolInfo{
		{
			Name:        "overview",
			Description: "Overview with empty properties",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": map[string]any{},
			},
			OutputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ok":    map[string]any{"type": "boolean"},
					"count": map[string]any{"type": "integer"},
				},
				"required": []any{"ok", "count"},
			},
		},
		{
			Name:        "find",
			Description: "Find items",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"date":  map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"limit": map[string]any{"type": "integer", "default": 25},
				},
				"required": []any{"date"},
			},
		},
	})

	if !strings.Contains(sig, "function overview(): Promise<{ count: number; ok: boolean }>;") {
		t.Fatalf("expected empty-arg signature with typed Promise, got:\n%s", sig)
	}
	if !strings.Contains(sig, `date: string /* YYYY-MM-DD */`) || !strings.Contains(sig, `limit?: number /* default: 25 */`) {
		t.Fatalf("expected inline param hints/defaults, got:\n%s", sig)
	}
}

func TestSelfAdmin_ListServersMasksSecrets(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveServers([]domain.ServerConfig{
		{
			Name:    "svc",
			Command: "npx",
			Env:     map[string]string{"SECRET_KEY": "plain-env-secret"},
			Headers: map[string]string{"Authorization": "Bearer plain-hdr-secret"},
			OAuth:   &domain.OAuthConfig{Enabled: true, AccessToken: "plain-oauth-token"},
		},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	prof := domain.Profile{Name: "ro", SelfManagement: domain.SelfMgmtReadOnly}
	out, err := ExecuteSelfAdmin(context.Background(), store, sup, logs, prof, "list_servers", nil)
	if err != nil {
		t.Fatalf("list_servers failed: %v", err)
	}
	srvs, ok := out.([]domain.ServerConfig)
	if !ok || len(srvs) != 1 {
		t.Fatalf("unexpected output: %#v", out)
	}
	if srvs[0].Env["SECRET_KEY"] != domain.MaskedSecret ||
		srvs[0].Headers["Authorization"] != domain.MaskedSecret ||
		srvs[0].OAuth.AccessToken != domain.MaskedSecret {
		t.Fatalf("expected masked secrets in list_servers, got: %+v", srvs[0])
	}
}

func TestSandbox_HighParallelCallsNoDeadlock(t *testing.T) {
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

	sb := NewSandbox(store, sup, logs)
	prof := domain.Profile{
		Name:           "bulk",
		SelfManagement: domain.SelfMgmtReadOnly,
		SandboxLimits: &domain.SandboxLimits{
			ScriptTimeoutMs: 10000,
			ToolTimeoutMs:   5000,
			MaxToolCalls:    80,
			MaxOutputBytes:  262144,
		},
	}

	res, err := sb.Execute(context.Background(), prof, ExecRequest{
		Code: `
			const ps = [];
			for (let i = 0; i < 75; i++) {
				ps.push(codeway_mcp.list_profiles());
			}
			const all = await Promise.all(ps);
			return all.length;
		`,
	})
	if err != nil {
		t.Fatalf("expected 75 parallel calls to succeed without deadlock, got: %v", err)
	}
	if res.Calls != 75 {
		t.Fatalf("expected 75 calls, got %d", res.Calls)
	}
}

func TestSelfAdmin_SetServerEnabledMissingInstanceReturnsError(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveServers([]domain.ServerConfig{
		{Name: "svc", Command: "npx", Instances: []domain.InstanceConfig{{Name: "real-inst"}}},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	prof := domain.Profile{Name: "adm", SelfManagement: domain.SelfMgmtAdmin}
	_, err = ExecuteSelfAdmin(context.Background(), store, sup, logs, prof, "set_server_enabled", map[string]any{
		"name":     "svc",
		"instance": "missing-inst",
		"enabled":  false,
	})
	if err == nil {
		t.Fatalf("expected error when instance does not exist")
	}
}

func TestSandbox_MemoryLimitInterruptsRunawayAllocation(t *testing.T) {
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

	sb := NewSandbox(store, sup, logs)
	prof := domain.Profile{
		Name: "memtest",
		SandboxLimits: &domain.SandboxLimits{
			ScriptTimeoutMs: 5000,
			ToolTimeoutMs:   1000,
			MaxMemoryMB:     4,
			MaxToolCalls:    10,
			MaxOutputBytes:  65536,
		},
	}

	_, err = sb.Execute(context.Background(), prof, ExecRequest{
		Code: `
			const chunks: Uint8Array[] = [];
			while (true) {
				const buf = new Uint8Array(128 * 1024);
				buf[0] = chunks.length & 0xff;
				chunks.push(buf);
				for (let j = 0; j < 10000; j++) {}
			}
		`,
	})
	if err == nil || !strings.Contains(err.Error(), "memory limit exceeded") {
		t.Fatalf("expected memory limit exceeded error, got: %v", err)
	}
}

func TestSandbox_JSErrorFormattingAndPartialTelemetry(t *testing.T) {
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

	sb := NewSandbox(store, sup, logs)
	prof := domain.Profile{
		Name:           "errtest",
		SelfManagement: domain.SelfMgmtReadOnly,
	}

	// 1. Native JS Error / TypeError must not render as "map[]" and must preserve logs/traces
	res, err := sb.Execute(context.Background(), prof, ExecRequest{
		Code: `
			const profs = await codeway_mcp.list_profiles();
			console.log("before-error", profs.length);
			try {
				(null as any).boom();
			} catch (e) {
				console.error(e);
			}
			throw new Error("saldo divergente na conta X");
		`,
	})
	if err == nil {
		t.Fatalf("expected error from thrown Error")
	}
	if strings.Contains(err.Error(), "map[]") || !strings.Contains(err.Error(), "saldo divergente na conta X") {
		t.Fatalf("expected formatted JS error message, got: %v", err)
	}
	if res == nil || len(res.Logs) < 2 || len(res.Traces) != 1 {
		t.Fatalf("expected partial logs and traces on error, got: %+v", res)
	}
	if !strings.Contains(res.Logs[0], "before-error") {
		t.Fatalf("expected first console.log preserved, got: %+v", res.Logs)
	}
	if strings.TrimSpace(res.Logs[1]) == "[error] {}" || !strings.Contains(res.Logs[1], "TypeError") {
		t.Fatalf("expected console.error(e) to include TypeError details, got: %q", res.Logs[1])
	}
}

func TestSandbox_PostAwaitInterruptAbortsImmediately(t *testing.T) {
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

	sb := NewSandbox(store, sup, logs)
	prof := domain.Profile{
		Name:           "postawait",
		SelfManagement: domain.SelfMgmtReadOnly,
		SandboxLimits: &domain.SandboxLimits{
			ScriptTimeoutMs: 15000,
			ToolTimeoutMs:   2000,
			MaxMemoryMB:     4,
			MaxToolCalls:    10,
			MaxOutputBytes:  65536,
		},
	}

	// Post-await runaway allocation must abort with memory limit exceeded instead of hanging 15s
	_, err = sb.Execute(context.Background(), prof, ExecRequest{
		Code: `
			await codeway_mcp.list_profiles();
			const chunks: Uint8Array[] = [];
			while (true) {
				const buf = new Uint8Array(128 * 1024);
				buf[0] = chunks.length & 0xff;
				chunks.push(buf);
				for (let j = 0; j < 10000; j++) {}
			}
		`,
	})
	if err == nil || !strings.Contains(err.Error(), "memory limit exceeded") {
		t.Fatalf("expected immediate memory limit exceeded after await, got: %v", err)
	}
}

func TestSandbox_DynamicProxyUncachedToolAndReadOnlyLogIsolation(t *testing.T) {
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

	// Seed logs for two different profiles
	logs.Record(logstore.LogEntry{Type: "code_exec", Profile: "admin-prof", Tool: "execute", RequestPayload: `{"apiKey":"super-secret"}`})
	logs.Record(logstore.LogEntry{Type: "code_exec", Profile: "ro-prof", Tool: "execute", RequestPayload: "safe-query"})

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	_ = store.SaveServers([]domain.ServerConfig{
		{Name: "uncached-srv", Command: "nonexistent-binary-xyz"},
	})
	sup.SyncFromConfig()

	sb := NewSandbox(store, sup, logs)
	roProf := domain.Profile{
		Name:           "ro-prof",
		SelfManagement: domain.SelfMgmtReadOnly,
		Access:         map[string]domain.ProfileServerAccess{"uncached-srv": {Enabled: true}},
	}

	// 1. Dynamic proxy must dispatch uncached_srv.any_tool() to supervisor (not TypeError: not a function)
	_, err = sb.Execute(context.Background(), roProf, ExecRequest{
		Code: `return await uncached_srv.some_uncached_tool({ x: 1 });`,
	})
	if err == nil || strings.Contains(err.Error(), "not a function") || strings.Contains(err.Error(), "no member") {
		t.Fatalf("expected dynamic dispatch to reach supervisor, got: %v", err)
	}

	// 2. Read-only profile calling query_logs({ profile: "admin-prof" }) must only see its own logs
	out, err := ExecuteSelfAdmin(context.Background(), store, sup, logs, roProf, "query_logs", map[string]any{"profile": "admin-prof"})
	if err != nil {
		t.Fatalf("query_logs failed: %v", err)
	}
	entries := out.([]domain.LogEntry)
	for _, e := range entries {
		if e.Profile != "ro-prof" {
			t.Fatalf("expected read-only profile log isolation, leaked entry from %q", e.Profile)
		}
	}
}

func TestSandbox_BatteriesIncludedAndBM25Search(t *testing.T) {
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
		{Name: "financas", Description: "Gestao financeira", Command: "mock"},
	})
	_ = store.SaveCatalog("financas", "default", domain.ServerCatalog{
		Tools: []domain.ToolInfo{
			{Name: "getAccountBalance", Description: "Retorna o saldo da conta bancária"},
			{Name: "listTransactions", Description: "Lista lançamentos"},
		},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name:           "dev",
		SelfManagement: domain.SelfMgmtReadOnly,
		Access:         map[string]domain.ProfileServerAccess{"financas": {Enabled: true}},
	}

	// 1. Search with accent/plural/camelCase normalization: "contas saldo" -> matches getAccountBalance ("conta", "saldo")
	sRes := SearchTools(store, sup, prof, "contas saldo", "", 10)
	if !strings.Contains(sRes.Signatures, "getAccountBalance") {
		t.Fatalf("expected normalized BM25 search to match getAccountBalance, got:\n%s", sRes.Signatures)
	}

	// 2. Test Web APIs + sleep + mcp.parallel + mcp.retry + program cache
	sb := NewSandbox(store, sup, logs)
	script := `
		await sleep(10);
		const u = new URL("https://example.com/api?a=1&b=hello");
		const enc = new TextEncoder().encode("ok");
		const dec = new TextDecoder().decode(enc);
		const id = crypto.randomUUID();
		const b64 = btoa("abc");
		const raw = atob(b64);
		let tries = 0;
		const retried = await mcp.retry(async () => {
			tries++;
			if (tries < 2) throw new Error("transient");
			return "recovered";
		}, { attempts: 3, backoffMs: 5 });
		const par = await mcp.parallel([1, 2, 3], 2, async (x: number) => {
			await codeway_mcp.list_profiles();
			return x * 10;
		});
		return {
			host: u.hostname,
			b: u.searchParams.get("b"),
			dec,
			hasUUID: id.length === 36,
			raw,
			retried,
			par,
		};
	`
	for run := 0; run < 2; run++ {
		res, err := sb.Execute(context.Background(), prof, ExecRequest{Code: script})
		if err != nil {
			t.Fatalf("run %d failed: %v", run, err)
		}
		m := res.Value.(map[string]any)
		if m["host"] != "example.com" || m["b"] != "hello" || m["dec"] != "ok" || m["hasUUID"] != true || m["raw"] != "abc" || m["retried"] != "recovered" {
			t.Fatalf("unexpected batteries-included result: %+v", m)
		}
	}
}

func TestSelfAdmin_InstanceLifecycleTools(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveServers([]domain.ServerConfig{
		{
			Name:    "svc",
			Command: "npx",
			Instances: []domain.InstanceConfig{
				{Name: "keep-me", Description: "Untouched sibling", Env: map[string]string{"KEEP": "1"}},
			},
		},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	// 1. Schema exposure check
	adminTools := SelfAdminTools(domain.SelfMgmtAdmin)
	toolMap := make(map[string]domain.ToolInfo, len(adminTools))
	for _, tl := range adminTools {
		toolMap[tl.Name] = tl
	}
	for _, reqName := range []string{"add_instance", "update_instance", "remove_instance"} {
		if _, ok := toolMap[reqName]; !ok {
			t.Fatalf("expected %s in admin SelfAdminTools", reqName)
		}
	}
	if props, ok := toolMap["add_instance"].InputSchema["properties"].(map[string]any); !ok || props["env"] == nil {
		t.Fatalf("expected add_instance InputSchema to advertise env property")
	}
	for _, tl := range SelfAdminTools(domain.SelfMgmtReadOnly) {
		if tl.Name == "update_instance" || tl.Name == "remove_instance" || tl.Name == "add_instance" {
			t.Fatalf("write tool %s must not be exposed to readonly profile", tl.Name)
		}
	}

	roProf := domain.Profile{Name: "ro", SelfManagement: domain.SelfMgmtReadOnly}
	admProf := domain.Profile{Name: "adm", SelfManagement: domain.SelfMgmtAdmin}
	ctx := context.Background()

	// 2. Read-only rejection
	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, roProf, "update_instance", map[string]any{"server": "svc", "instance": "keep-me"}); err == nil {
		t.Fatalf("expected ACCESS_DENIED for readonly update_instance")
	}
	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, roProf, "remove_instance", map[string]any{"server": "svc", "instance": "keep-me"}); err == nil {
		t.Fatalf("expected ACCESS_DENIED for readonly remove_instance")
	}

	// 3. add_instance with env/args/description/lifecycle + secret masking
	addOut, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "add_instance", map[string]any{
		"server":      "svc",
		"instance":    "prod",
		"description": "Production instance",
		"args":        []any{"-y", "@org/mcp"},
		"lifecycle":   "lazy",
		"env": map[string]any{
			"API_TOKEN": "super-secret-value",
			"MODE":      "production",
		},
	})
	if err != nil {
		t.Fatalf("add_instance failed: %v", err)
	}
	addMap := addOut.(map[string]any)
	instMasked := addMap["instance"].(domain.InstanceConfig)
	if instMasked.Env["API_TOKEN"] != domain.MaskedSecret || instMasked.Env["MODE"] != domain.MaskedSecret {
		t.Fatalf("expected masked env in add_instance output, got %+v", instMasked.Env)
	}

	// 4. update_instance partial merge, nil-delete, and secret preservation
	updOut, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "update_instance", map[string]any{
		"server":   "svc",
		"instance": "prod",
		"env": map[string]any{
			"API_TOKEN": domain.MaskedSecret,
			"MODE":      nil,
			"REGION":    "us-east-1",
		},
	})
	if err != nil {
		t.Fatalf("update_instance merge failed: %v", err)
	}
	updMap := updOut.(map[string]any)
	updMasked := updMap["instance"].(domain.InstanceConfig)
	if updMasked.Description != "Production instance" || updMasked.Lifecycle != domain.LifecycleLazy {
		t.Fatalf("expected omitted fields to be preserved, got %+v", updMasked)
	}
	if _, hasMode := updMasked.Env["MODE"]; hasMode {
		t.Fatalf("expected MODE to be deleted via nil")
	}
	if updMasked.Env["REGION"] != domain.MaskedSecret || updMasked.Env["API_TOKEN"] != domain.MaskedSecret {
		t.Fatalf("unexpected masked env after update_instance: %+v", updMasked.Env)
	}

	// Verify real secret and merged env values are stored intact in config
	srv, ok := store.GetServer("svc")
	if !ok || len(srv.Instances) != 2 {
		t.Fatalf("expected 2 instances on svc, got %+v", srv.Instances)
	}
	if srv.Instances[1].Env["API_TOKEN"] != "super-secret-value" || srv.Instances[1].Env["REGION"] != "us-east-1" {
		t.Fatalf("expected real API_TOKEN and REGION to be preserved, got %+v", srv.Instances[1].Env)
	}

	// 5. update_instance replaceEnv: true
	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "update_instance", map[string]any{
		"server":     "svc",
		"instance":   "prod",
		"replaceEnv": true,
		"env": map[string]any{
			"ONLY_THIS": "yes",
		},
	}); err != nil {
		t.Fatalf("update_instance replaceEnv failed: %v", err)
	}
	srv, _ = store.GetServer("svc")
	if len(srv.Instances[1].Env) != 1 || srv.Instances[1].Env["ONLY_THIS"] != "yes" {
		t.Fatalf("expected replaced env, got %+v", srv.Instances[1].Env)
	}

	// 6. remove_instance removes prod while keeping keep-me intact
	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "remove_instance", map[string]any{
		"server":   "svc",
		"instance": "prod",
	}); err != nil {
		t.Fatalf("remove_instance failed: %v", err)
	}
	srv, _ = store.GetServer("svc")
	if len(srv.Instances) != 1 || srv.Instances[0].Name != "keep-me" || srv.Instances[0].Env["KEEP"] != "1" {
		t.Fatalf("expected keep-me to remain intact, got %+v", srv.Instances)
	}

	// 7. Missing server / instance errors
	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "remove_instance", map[string]any{
		"server":   "svc",
		"instance": "prod",
	}); err == nil {
		t.Fatalf("expected error removing non-existent instance")
	}
}

func TestSelfAdmin_UpdateServerPreservesInstancesAndSecrets(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveServers([]domain.ServerConfig{
		{
			Name:              "sqlserver",
			Description:       "MSSQL server",
			Command:           "npx",
			Args:              []string{"-y", "@piyapat/mssql-mcp-server"},
			Env:               map[string]string{"MASTER_KEY": "secret-123", "OLD_VAR": "drop"},
			StartupTimeoutSec: 30,
			Instances: []domain.InstanceConfig{
				{Name: "db1", Env: map[string]string{"DB": "db1"}},
				{Name: "db2", Env: map[string]string{"DB": "db2"}},
			},
		},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	roProf := domain.Profile{Name: "ro", SelfManagement: domain.SelfMgmtReadOnly}
	admProf := domain.Profile{Name: "adm", SelfManagement: domain.SelfMgmtAdmin}
	ctx := context.Background()

	if _, err := ExecuteSelfAdmin(ctx, store, sup, logs, roProf, "update_server", map[string]any{"name": "sqlserver", "command": "node"}); err == nil {
		t.Fatalf("expected ACCESS_DENIED for readonly update_server")
	}

	out, err := ExecuteSelfAdmin(ctx, store, sup, logs, admProf, "update_server", map[string]any{
		"name":              "sqlserver",
		"command":           "node",
		"args":              []any{"C:/global/mssql/index.js"},
		"startupTimeoutSec": float64(120),
		"env": map[string]any{
			"MASTER_KEY": domain.MaskedSecret,
			"OLD_VAR":    nil,
			"NEW_VAR":    "kept",
		},
	})
	if err != nil {
		t.Fatalf("update_server failed: %v", err)
	}
	maskedSrv := out.(domain.ServerConfig)
	if maskedSrv.Env["MASTER_KEY"] != domain.MaskedSecret || maskedSrv.Env["NEW_VAR"] != domain.MaskedSecret {
		t.Fatalf("expected masked env in update_server output, got %+v", maskedSrv.Env)
	}

	srv, ok := store.GetServer("sqlserver")
	if !ok {
		t.Fatalf("sqlserver missing after update")
	}
	if srv.Command != "node" || len(srv.Args) != 1 || srv.Args[0] != "C:/global/mssql/index.js" {
		t.Fatalf("unexpected command/args: %s %+v", srv.Command, srv.Args)
	}
	if srv.StartupTimeoutSec != 120 || srv.Description != "MSSQL server" {
		t.Fatalf("expected startupTimeoutSec=120 and preserved description, got %d %q", srv.StartupTimeoutSec, srv.Description)
	}
	if len(srv.Instances) != 2 || srv.Instances[0].Name != "db1" || srv.Instances[1].Name != "db2" {
		t.Fatalf("expected instances to be preserved, got %+v", srv.Instances)
	}
	if srv.Env["MASTER_KEY"] != "secret-123" || srv.Env["NEW_VAR"] != "kept" {
		t.Fatalf("expected real secret preserved and NEW_VAR set, got %+v", srv.Env)
	}
	if _, hasOld := srv.Env["OLD_VAR"]; hasOld {
		t.Fatalf("expected OLD_VAR to be deleted via nil")
	}
}
