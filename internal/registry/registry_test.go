package registry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

// Responses copied from registry.modelcontextprotocol.io (trimmed).
const listJSON = `{"servers":[
 {"server":{"name":"ac.colleague/meeting-polls","title":"Colleague Meeting Polls","description":"Create meeting polls.","version":"0.2.0","websiteUrl":"https://colleague.ac/polls/","icons":[{"src":"https://colleague.ac/logo.png"}],"remotes":[{"type":"streamable-http","url":"https://colleague.ac/polls/mcp"}]},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","publishedAt":"2026-12-19T09:34:45Z","isLatest":true}}},
 {"server":{"name":"ac.compare/air-conditioners","version":"0.9.0","remotes":[{"type":"sse","url":"https://compare.ac/old"}]},"_meta":{"io.modelcontextprotocol.registry/official":{"isLatest":false}}},
 {"server":{"name":"ac.compare/air-conditioners","version":"1.0.0","remotes":[{"type":"streamable-http","url":"https://compare.ac/api/mcp"}]},"_meta":{"io.modelcontextprotocol.registry/official":{"isLatest":true}}},
 {"server":{"name":"com.mcparmory/github","version":"1.0.3","packages":[{"registryType":"pypi","identifier":"mcparmory-github","version":"1.0.3","runtimeHint":"uvx","transport":{"type":"stdio"}}]}}
],"metadata":{"nextCursor":"com.mcparmory/github:1.0.3","count":4}}`

const detailJSON = `{"server":{"name":"com.githubcard/mcp","description":"Cards","version":"0.2.0",
 "packages":[
  {"registryType":"npm","identifier":"@ghcardhq/ghcard","version":"0.2.0","runtimeHint":"npx","transport":{"type":"stdio"},
   "packageArguments":[{"type":"positional","value":"mcp"}],
   "environmentVariables":[{"description":"API key","isSecret":true,"isRequired":true,"placeholder":"ghc_live_…","name":"GHCARD_API_KEY"}]},
  {"registryType":"oci","identifier":"ghcr.io/ghcard/mcp:0.2.0","runtimeHint":"docker","transport":{"type":"stdio"},
   "environmentVariables":[{"name":"GHCARD_API_KEY","isSecret":true}]},
  {"registryType":"mcpb","identifier":"https://example.com/x.mcpb","transport":{"type":"stdio"}}
 ],
 "remotes":[{"type":"streamable-http","url":"https://api.ghcard.com/mcp","headers":[{"name":"Authorization","isSecret":true,"isRequired":true,"description":"Bearer token"}]}]
},"_meta":{}}`

func newFake(t *testing.T, hits *int32, auth *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if auth != nil {
			*auth = r.Header.Get("Authorization")
		}
		switch {
		case r.URL.Path == "/v0.1/servers":
			if r.URL.Query().Get("version") != "latest" {
				t.Errorf("list must request version=latest, got %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(listJSON))
		case r.URL.EscapedPath() == "/v0.1/servers/com.githubcard%2Fmcp/versions/latest":
			_, _ = w.Write([]byte(detailJSON))
		case r.URL.Path == "/broken/v0.1/servers":
			_, _ = w.Write([]byte(`<html>not json</html>`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestListNormalizesAndDeduplicates(t *testing.T) {
	var hits int32
	srv := newFake(t, &hits, nil)
	defer srv.Close()
	c := NewClient(nil)
	cfg := domain.RegistryConfig{ID: "x", Name: "x", BaseURL: srv.URL + "/"}

	page, err := c.List(context.Background(), cfg, "poll", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.NextCursor != "com.mcparmory/github:1.0.3" {
		t.Fatalf("cursor %q", page.NextCursor)
	}
	if len(page.Items) != 3 {
		t.Fatalf("expected 3 unique servers, got %d: %+v", len(page.Items), page.Items)
	}
	var ac Entry
	for _, e := range page.Items {
		if e.Name == "ac.compare/air-conditioners" {
			ac = e
		}
	}
	if ac.Version != "1.0.0" {
		t.Fatalf("latest version must win, got %q", ac.Version)
	}
	first := page.Items[0]
	if first.Icon == "" || first.Status != "active" || first.Kinds[0] != "remote" {
		t.Fatalf("unexpected entry %+v", first)
	}
	if page.Items[2].Kinds[0] != "pypi" {
		t.Fatalf("kinds %+v", page.Items[2].Kinds)
	}
	// cached
	if _, err := c.List(context.Background(), cfg, "poll", "", 10); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("second identical request must hit the cache, hits=%d", hits)
	}
}

func TestGetBuildsInstallOptions(t *testing.T) {
	var hits int32
	srv := newFake(t, &hits, nil)
	defer srv.Close()
	c := NewClient(nil)
	d, err := c.Get(context.Background(), domain.RegistryConfig{ID: "x", BaseURL: srv.URL}, "com.githubcard/mcp", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Options) != 4 {
		t.Fatalf("expected 4 options, got %d", len(d.Options))
	}
	byID := map[string]InstallOption{}
	for _, o := range d.Options {
		byID[o.Kind] = o
	}

	remote := byID["remote"]
	if !remote.Supported || remote.Config.Type != domain.TransportStreamableHTTP || remote.Config.URL != "https://api.ghcard.com/mcp" {
		t.Fatalf("remote %+v", remote)
	}
	if _, ok := remote.Config.Headers["Authorization"]; !ok || !remote.Inputs[0].Secret || !remote.Inputs[0].Header {
		t.Fatalf("remote header hint missing: %+v", remote)
	}

	npm := byID["npm"]
	if !npm.Supported || npm.Config.Command != "npx" || strings.Join(npm.Config.Args, " ") != "-y @ghcardhq/ghcard@latest mcp" {
		t.Fatalf("npm %+v", npm.Config)
	}
	if npm.Config.Name != "mcp" || !strings.Contains(npm.Config.SourceURL, "/versions/latest") {
		t.Fatalf("name/source %+v", npm.Config)
	}
	if _, ok := npm.Config.Env["GHCARD_API_KEY"]; !ok || !npm.Inputs[0].Required {
		t.Fatalf("env hint %+v", npm)
	}

	oci := byID["oci"]
	if !oci.Supported || oci.Config.Command != "docker" ||
		strings.Join(oci.Config.Args, " ") != "run -i --rm -e GHCARD_API_KEY ghcr.io/ghcard/mcp:0.2.0" {
		t.Fatalf("oci %+v", oci.Config.Args)
	}

	for _, o := range d.Options {
		if o.Inputs == nil {
			t.Fatalf("inputs must never be null in JSON: %+v", o)
		}
	}
	if mcpb := byID["mcpb"]; mcpb.Supported || mcpb.Reason == "" {
		t.Fatalf("mcpb must be reported as unsupported: %+v", mcpb)
	}
}

func TestPyPIAndSlug(t *testing.T) {
	opts := BuildOptions(Server{Name: "com.mcparmory/GitHub_Tools.v2", Packages: []Package{{RegistryType: "pypi", Identifier: "mcparmory-github", RuntimeHint: "uvx", Transport: Transport{Type: "stdio"}}}}, "")
	if opts[0].Config.Command != "uvx" || opts[0].Config.Args[0] != "mcparmory-github@latest" {
		t.Fatalf("%+v", opts[0].Config)
	}
	if got := opts[0].Config.Name; got != "github_tools-v2" {
		t.Fatalf("slug %q", got)
	}
	if err := domain.ValidateSlug(SlugName("io.github.x/" + strings.Repeat("a", 90))); err != nil {
		t.Fatal(err)
	}
}

func TestHeadersAreResolvedAndErrorsAreExplicit(t *testing.T) {
	var hits int32
	var auth string
	srv := newFake(t, &hits, &auth)
	defer srv.Close()
	c := NewClient(func(_ context.Context, v string) (string, error) {
		return strings.ReplaceAll(v, "${TOKEN}", "abc"), nil
	})
	cfg := domain.RegistryConfig{ID: "p", BaseURL: srv.URL, Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}
	if err := c.Test(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer abc" {
		t.Fatalf("header not resolved: %q", auth)
	}
	if err := c.Test(context.Background(), domain.RegistryConfig{ID: "b", BaseURL: srv.URL + "/broken"}); err == nil || !strings.Contains(err.Error(), "v0.1") {
		t.Fatalf("non-registry response must be reported, got %v", err)
	}
	if _, err := c.Get(context.Background(), domain.RegistryConfig{ID: "p", BaseURL: srv.URL}, "missing/x", ""); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}

func TestValidateRegistries(t *testing.T) {
	if err := domain.ValidateRegistries(domain.DefaultRegistries()); err != nil {
		t.Fatal(err)
	}
	bad := [][]domain.RegistryConfig{
		{{ID: "a b", Name: "x", BaseURL: "https://x"}},
		{{ID: "a", Name: "", BaseURL: "https://x"}},
		{{ID: "a", Name: "x", BaseURL: "ftp://x"}},
		{{ID: "a", Name: "x", BaseURL: "https://x"}, {ID: "a", Name: "y", BaseURL: "https://y"}},
	}
	for i, b := range bad {
		if err := domain.ValidateRegistries(b); err == nil {
			t.Errorf("case %d must fail", i)
		}
	}
}

func TestPlaceholdersBecomeEnvReferences(t *testing.T) {
	// Shape taken from io.github.github/github-mcp-server (OCI package) on the official registry.
	s := Server{Name: "io.github.github/github-mcp-server", Packages: []Package{{
		RegistryType: "oci", Identifier: "ghcr.io/github/github-mcp-server:2.4.1", Transport: Transport{Type: "stdio"},
		RuntimeArguments: []Argument{
			{Type: "named", Name: "-p", Value: "127.0.0.1:8085:8085"},
			{Type: "named", Name: "-e", Value: "GITHUB_PERSONAL_ACCESS_TOKEN={token}", Description: "PAT",
				Variables: map[string]Variable{"token": {IsSecret: true}}},
		},
	}}, Remotes: []Remote{{Type: "streamable-http", URL: "https://{tenant}.example.com/mcp",
		Variables: map[string]Variable{"tenant": {IsRequired: true, Description: "Tenant"}},
		Headers:   []KeyValueInput{{Name: "Authorization", Value: "Bearer {api_key}", Variables: map[string]Variable{"api_key": {IsSecret: true}}}}}}}

	opts := BuildOptions(s, "")
	remote, oci := opts[0], opts[1]
	if remote.Config.URL != "https://${TENANT}.example.com/mcp" || remote.Config.Headers["Authorization"] != "Bearer ${API_KEY}" {
		t.Fatalf("remote %+v", remote.Config)
	}
	if _, ok := remote.Config.Env["TENANT"]; !ok || len(remote.Inputs) != 2 || !remote.Inputs[0].Required || !remote.Inputs[1].Secret {
		t.Fatalf("remote inputs %+v env %+v", remote.Inputs, remote.Config.Env)
	}
	got := strings.Join(oci.Config.Args, " ")
	if got != "run -i --rm -p 127.0.0.1:8085:8085 -e GITHUB_PERSONAL_ACCESS_TOKEN=${TOKEN} ghcr.io/github/github-mcp-server:2.4.1" {
		t.Fatalf("oci args %q", got)
	}
	if _, ok := oci.Config.Env["TOKEN"]; !ok || len(oci.Inputs) != 1 || !oci.Inputs[0].Secret || oci.Inputs[0].Description != "PAT" {
		t.Fatalf("oci inputs %+v env %+v", oci.Inputs, oci.Config.Env)
	}
}
