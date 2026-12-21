package secrets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestParseInfisicalRef(t *testing.T) {
	cases := []struct {
		in        string
		env, path string
		key       string
		wantErr   bool
	}{
		{"/cogna/JIRA_API_TOKEN", "", "/cogna", "JIRA_API_TOKEN", false},
		{"dev@/cogna/sub/KEY", "dev", "/cogna/sub", "KEY", false},
		{"KEY", "", "/", "KEY", false},
		{"/KEY", "", "/", "KEY", false},
		{"/cogna/", "", "", "", true},
		{"/cogna/BAD KEY", "", "", "", true},
	}
	for _, c := range cases {
		got, err := ParseInfisicalRef(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("%q: expected error", c.in)
			}
			continue
		}
		if err != nil || got.Environment != c.env || got.Path != c.path || got.Key != c.key {
			t.Errorf("%q: got %+v err=%v", c.in, got, err)
		}
	}
}

// fakeInfisical emulates the two endpoints used by the client.
func fakeInfisical(t *testing.T, logins, reads *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/auth/universal-auth/login":
			atomic.AddInt32(logins, 1)
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["clientId"] != "cid" || b["clientSecret"] != "csec" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "tok", "expiresIn": 3600})
		case strings.HasPrefix(r.URL.Path, "/api/v3/secrets/raw/"):
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			atomic.AddInt32(reads, 1)
			q := r.URL.Query()
			if q.Get("workspaceId") != "proj" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			key := strings.TrimPrefix(r.URL.Path, "/api/v3/secrets/raw/")
			if key == "MISSING" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"secret": map[string]string{
				"secretValue": q.Get("environment") + ":" + q.Get("secretPath") + ":" + key,
			}})
		case r.URL.Path == "/api/v3/secrets/raw":
			_ = json.NewEncoder(w).Encode(map[string]any{"secrets": []map[string]string{{"secretKey": "A", "secretValue": "x"}, {"secretKey": "B"}}})
		case r.URL.Path == "/api/v1/folders":
			_ = json.NewEncoder(w).Encode(map[string]any{"folders": []map[string]string{{"name": "sql"}, {"name": "apis"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func infisicalCfg(url string) map[string]domain.SecretProviderConfig {
	return map[string]domain.SecretProviderConfig{
		"infisical": {Type: domain.SecretProviderInfisical, SiteURL: url, ProjectID: "proj", Environment: "prod", ClientID: "cid", ClientSecret: "csec"},
	}
}

func TestExpandInfisicalAndCache(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	defer srv.Close()
	cfg := infisicalCfg(srv.URL)
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	ctx := context.Background()

	got, err := m.Expand(ctx, "Bearer ${infisical:/cogna/TOKEN} and ${infisical:dev@/x/Y} keep ${PLAIN}")
	if err != nil {
		t.Fatal(err)
	}
	want := "Bearer prod:/cogna:TOKEN and dev:/x:Y keep ${PLAIN}"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// Second call is served from cache: no extra reads, single login.
	if _, err := m.Expand(ctx, "${infisical:/cogna/TOKEN}"); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&reads) != 2 || atomic.LoadInt32(&logins) != 1 {
		t.Fatalf("reads=%d logins=%d", reads, logins)
	}
}

func TestExpandErrorsAreExplicit(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	defer srv.Close()
	cfg := infisicalCfg(srv.URL)
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	ctx := context.Background()

	if _, err := m.Expand(ctx, "${infisical:/a/MISSING}"); err == nil {
		t.Error("missing secret must fail, not expand to empty")
	}
	if _, err := m.Expand(ctx, "${nope:/a/B}"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("unknown provider must fail, got %v", err)
	}
	bad := infisicalCfg(srv.URL)
	p := bad["infisical"]
	p.ClientSecret = "wrong"
	bad["infisical"] = p
	cfg = bad
	if _, err := m.Expand(ctx, "${infisical:/a/B}"); err == nil {
		t.Error("bad credentials must fail")
	}
}

func TestStaleServedWhenVaultDown(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	cfg := infisicalCfg(srv.URL)
	p := cfg["infisical"]
	p.CacheTTLSec = 1
	cfg["infisical"] = p
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	ctx := context.Background()
	if _, err := m.Expand(ctx, "${infisical:/a/B}"); err != nil {
		t.Fatal(err)
	}
	// Expire the cache entry and take the vault down.
	m.mu.Lock()
	for k, v := range m.cache {
		v.fetchedAt = v.fetchedAt.Add(-2 * 1e9)
		m.cache[k] = v
	}
	m.mu.Unlock()
	srv.Close()
	got, err := m.Expand(ctx, "${infisical:/a/B}")
	if err != nil || got != "prod:/a:B" {
		t.Fatalf("expected stale value, got %q err=%v", got, err)
	}
}

func TestListReturnsOnlyKeyNames(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	defer srv.Close()
	cfg := infisicalCfg(srv.URL)
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	keys, err := m.List(context.Background(), "infisical", "", "/cogna")
	if err != nil || len(keys) != 2 || keys[0] != "A" || keys[1] != "B" {
		t.Fatalf("keys=%v err=%v", keys, err)
	}
	entries, err := m.ListEntries(context.Background(), "infisical", "", "/cogna")
	if err != nil || len(entries.Keys) != 2 || len(entries.Folders) != 2 || entries.Folders[0] != "sql" {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if err := m.Test(context.Background(), "infisical"); err != nil {
		t.Fatal(err)
	}
}

func TestInfisicalCredentialsFromEnv(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	defer srv.Close()
	t.Setenv("TEST_INFISICAL_ID", "cid")
	t.Setenv("TEST_INFISICAL_SECRET", "csec")
	cfg := infisicalCfg(srv.URL)
	p := cfg["infisical"]
	p.ClientID, p.ClientSecret = "${TEST_INFISICAL_ID}", "${TEST_INFISICAL_SECRET}"
	cfg["infisical"] = p
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	if err := m.Test(context.Background(), "infisical"); err != nil {
		t.Fatal(err)
	}
}

func TestExecProvider(t *testing.T) {
	cfg := map[string]domain.SecretProviderConfig{
		"echo": {Type: domain.SecretProviderExec, Command: "echo", Args: []string{"value-of-{ref}"}},
		"bad":  {Type: domain.SecretProviderExec, Command: "definitely-not-a-command-xyz"},
	}
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	ctx := context.Background()
	got, err := m.Expand(ctx, "x=${echo:abc}")
	if err != nil || got != "x=value-of-abc" {
		t.Fatalf("got %q err=%v", got, err)
	}
	if _, err := m.Expand(ctx, "${bad:abc}"); err == nil {
		t.Error("missing command must fail")
	}
	if err := m.Test(ctx, "echo"); err != nil {
		t.Error(err)
	}
	if err := m.Test(ctx, "bad"); err == nil {
		t.Error("expected command-not-found")
	}
	if _, err := m.List(ctx, "echo", "", "/"); err != ErrUnsupported {
		t.Errorf("exec List must be unsupported, got %v", err)
	}
}

func TestResolveKeepsLegacyEnvBehavior(t *testing.T) {
	t.Setenv("TEST_LEGACY", "abc")
	m := NewManager(func() map[string]domain.SecretProviderConfig { return nil })
	got, err := m.Resolve(context.Background(), "${TEST_LEGACY}-${TEST_MISSING_VAR}-$BARE")
	if err != nil || got != "abc--$BARE" {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestProviderChangeInvalidatesCache(t *testing.T) {
	var logins, reads int32
	srv := fakeInfisical(t, &logins, &reads)
	defer srv.Close()
	cfg := infisicalCfg(srv.URL)
	m := NewManager(func() map[string]domain.SecretProviderConfig { return cfg })
	ctx := context.Background()
	if v, _ := m.Expand(ctx, "${infisical:/a/K}"); v != "prod:/a:K" {
		t.Fatalf("got %q", v)
	}
	p := cfg["infisical"]
	p.Environment = "dev"
	cfg["infisical"] = p
	if v, _ := m.Expand(ctx, "${infisical:/a/K}"); v != "dev:/a:K" {
		t.Fatalf("cache not invalidated after provider change: %q", v)
	}
}
