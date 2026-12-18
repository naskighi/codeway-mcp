package aiextract

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestExtractServerFromURL_SuccessWithHTMLAndMarkdownFence(t *testing.T) {
	allowLoopbackForTest = true
	t.Cleanup(func() { allowLoopbackForTest = false })

	docSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><script>alert(1)</script></head><body>
			<h1>Postgres MCP Server</h1>
			<p>Run with npx -y @modelcontextprotocol/server-postgres and set POSTGRES_URL.</p>
		</body></html>`))
	}))
	defer docSrv.Close()

	var receivedAuth string
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		receivedAuth = r.Header.Get("Authorization")
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode chat req: %v", err)
		}
		if len(req.Messages) != 2 || strings.Contains(req.Messages[1].Content, "alert(1)") {
			t.Fatalf("expected script tag stripped from user prompt, got: %+v", req.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"```json\\n{\\\"name\\\":\\\"Postgres MCP!\\\",\\\"description\\\":\\\"Acesso SQL ao Postgres\\\",\\\"type\\\":\\\"stdio\\\",\\\"command\\\":\\\"npx\\\",\\\"args\\\":[\\\"-y\\\",\\\"@modelcontextprotocol/server-postgres\\\"],\\\"env\\\":{\\\"POSTGRES_URL\\\":\\\"\\\"}}\\n```\"}}]}"))
	}))
	defer aiSrv.Close()

	cfg, err := ExtractServerFromURL(context.Background(), domain.AIProviderConfig{
		BaseURL: aiSrv.URL + "/v1",
		APIKey:  "sk-test-123",
		Model:   "gpt-4o-mini",
	}, docSrv.URL+"/docs/postgres")
	if err != nil {
		t.Fatalf("ExtractServerFromURL error: %v", err)
	}
	if receivedAuth != "Bearer sk-test-123" {
		t.Fatalf("expected Bearer auth, got %q", receivedAuth)
	}
	if cfg.Name != "postgres-mcp" {
		t.Fatalf("expected sanitized slug postgres-mcp, got %q", cfg.Name)
	}
	if cfg.Command != "npx" || len(cfg.Args) != 2 {
		t.Fatalf("unexpected command/args: %+v", cfg)
	}
	if _, ok := cfg.Env["POSTGRES_URL"]; !ok {
		t.Fatalf("expected POSTGRES_URL env placeholder, got %+v", cfg.Env)
	}
	if cfg.SourceURL != docSrv.URL+"/docs/postgres" {
		t.Fatalf("unexpected sourceUrl: %q", cfg.SourceURL)
	}
}

func TestExtractServerFromURL_UnconfiguredRemoteKeyFails(t *testing.T) {
	_, err := ExtractServerFromURL(context.Background(), domain.AIProviderConfig{
		BaseURL: "https://api.openai.com/v1",
		APIKey:  "",
		Model:   "gpt-4o-mini",
	}, "https://example.com/mcp")
	if err == nil || !strings.Contains(err.Error(), "AI_NOT_CONFIGURED") {
		t.Fatalf("expected AI_NOT_CONFIGURED error, got: %v", err)
	}
}

func TestExtractServerFromURL_BlocksSSRF(t *testing.T) {
	allowLoopbackForTest = false
	targets := []string{
		"http://127.0.0.1:3848/api/settings",
		"http://localhost:3848/api/settings",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/secret",
	}
	for _, target := range targets {
		_, err := ExtractServerFromURL(context.Background(), domain.AIProviderConfig{
			BaseURL: "https://api.openai.com/v1",
			APIKey:  "sk-test",
			Model:   "gpt-4o-mini",
		}, target)
		if err == nil || !strings.Contains(err.Error(), "SSRF_BLOCKED") {
			t.Fatalf("expected SSRF_BLOCKED for %s, got: %v", target, err)
		}
	}
}
