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

// Excerpt in the format of punkpeye/awesome-mcp-servers (README.md).
const awesomeMD = "# Awesome MCP Servers\n\n" +
	"- [What is MCP?](#what-is-mcp)\n" +
	"[![English](https://img.shields.io/badge/English-Click-yellow)](README.md)\n\n" +
	"## Tutorials\n\n- [Quickstart](https://example.com/tutorial) - not a server\n\n" +
	"## Server Implementations\n\n" +
	"### 🔗 <a name=\"aggregators\"></a>Aggregators\n\n" +
	"- [inth3shadows/terse](https://github.com/inth3shadows/terse) [![terse MCP server](https://glama.ai/mcp/servers/inth3shadows/terse/badges/score.svg)](https://glama.ai/mcp/servers/inth3shadows/terse) 🐍 🏠 🍎 - Transparent proxy that shrinks tool output. `uv tool install terse-mcp` then `uvx terse-mcp proxy`\n" +
	"- [@neoninnovationlab/neon-mcp-gateway](https://github.com/neoninnovationlab/neon-mcp-gateway) 📇 ☁ - Edge firewall for [PostgreSQL](https://postgresql.org) databases.\n" +
	"- [weather](https://example.com/weather) - Weather `npx -y @acme/weather-mcp --units \"metric\"`\n" +
	"- [weather](https://example.com/weather-2) - Second entry with the same title\n\n" +
	"```\n- [inside-fence](https://example.com/ignored) - must be ignored\n```\n"

const mcpServersJSON = `{
  // comments are accepted like in client config files
  "mcpServers": {
    "filesystem": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"]},
    "github": {"command": "docker", "args": ["run", "-i", "--rm", "-e", "GITHUB_TOKEN", "ghcr.io/github/github-mcp-server"], "env": {"GITHUB_TOKEN": "<your-token>"}},
    "remote-docs": {"type": "streamable-http", "url": "https://docs.example.com/mcp"}
  }
}`

const serverJSONYAML = `servers:
  - name: io.github.acme/notes
    description: Notes server
    version: 2.0.0
    packages:
      - registryType: pypi
        identifier: acme-notes
        transport:
          type: stdio
        environmentVariables:
          - name: NOTES_TOKEN
            isSecret: true
            isRequired: true
  - server:
      name: io.github.acme/remote
      version: 1.0.0
      remotes:
        - type: sse
          url: https://acme.example.com/sse
`

func TestRawURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/punkpeye/awesome-mcp-servers":          "https://raw.githubusercontent.com/punkpeye/awesome-mcp-servers/HEAD/README.md",
		"https://github.com/o/r/blob/main/docs/registry.json":      "https://raw.githubusercontent.com/o/r/main/docs/registry.json",
		"https://raw.githubusercontent.com/o/r/main/registry.yaml": "https://raw.githubusercontent.com/o/r/main/registry.yaml",
		"https://example.com/catalog.json":                         "https://example.com/catalog.json",
	}
	for in, want := range cases {
		if got := RawURL(in); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestParseMarkdownCatalog(t *testing.T) {
	pc, err := ParseCatalog([]byte(awesomeMD))
	if err != nil {
		t.Fatal(err)
	}
	if pc.format != FormatMarkdown || len(pc.items) != 4 {
		t.Fatalf("format=%s items=%d %+v", pc.format, len(pc.items), pc.items)
	}
	terse := pc.items[0]
	if terse.entry.Name != "inth3shadows/terse" || terse.entry.Category != "Aggregators" {
		t.Fatalf("entry %+v", terse.entry)
	}
	if !strings.HasPrefix(terse.entry.Description, "Transparent proxy") || strings.Contains(terse.entry.Description, "glama") {
		t.Fatalf("description not cleaned: %q", terse.entry.Description)
	}
	if len(terse.cmds) != 1 || terse.cmds[0] != "uvx terse-mcp proxy" {
		t.Fatalf("commands %v", terse.cmds)
	}
	if pc.items[1].entry.Name != "neoninnovationlab/neon-mcp-gateway" || pc.items[1].entry.Description != "Edge firewall for PostgreSQL databases." {
		t.Fatalf("second %+v", pc.items[1].entry)
	}
	if pc.items[3].entry.Name != "weather (2)" {
		t.Fatalf("duplicate titles must be disambiguated: %q", pc.items[3].entry.Name)
	}

	opts := markdownOptions(pc.items[2], pc.items[2].link)
	if len(opts) != 2 || opts[0].Kind != "npm" || strings.Join(opts[0].Config.Args, " ") != "-y @acme/weather-mcp --units metric" {
		t.Fatalf("command option %+v", opts)
	}
	if opts[1].Kind != "ai" || opts[1].Config.SourceURL != "https://example.com/weather" {
		t.Fatalf("ai option %+v", opts[1])
	}
}

func TestParseMCPServersCatalog(t *testing.T) {
	pc, err := ParseCatalog([]byte(mcpServersJSON))
	if err != nil {
		t.Fatal(err)
	}
	if pc.format != FormatMCPConfig || len(pc.items) != 3 {
		t.Fatalf("format=%s items=%d", pc.format, len(pc.items))
	}
	kinds := map[string]string{}
	for _, it := range pc.items {
		kinds[it.entry.Name] = it.entry.Kinds[0]
	}
	if kinds["filesystem"] != "npm" || kinds["github"] != "oci" || kinds["remote-docs"] != "remote" {
		t.Fatalf("kinds %v", kinds)
	}
	var gh catalogItem
	for _, it := range pc.items {
		if it.entry.Name == "github" {
			gh = it
		}
	}
	opt := configOption(gh.configs[0], "https://example.com/c.json")
	if !opt.Supported || len(opt.Inputs) != 1 || opt.Inputs[0].Name != "GITHUB_TOKEN" || !opt.Inputs[0].Secret {
		t.Fatalf("placeholder env must be reported: %+v", opt)
	}
}

func TestParseServerJSONYAMLCatalog(t *testing.T) {
	pc, err := ParseCatalog([]byte(serverJSONYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pc.format != FormatServerJSON || len(pc.items) != 2 {
		t.Fatalf("format=%s items=%d", pc.format, len(pc.items))
	}
	opts := BuildOptions(*pc.items[0].server, "src")
	if opts[0].Config.Command != "uvx" || opts[0].Config.Args[0] != "acme-notes@latest" || !opts[0].Inputs[0].Required {
		t.Fatalf("yaml server.json options %+v", opts)
	}
	if pc.items[1].entry.Kinds[0] != "remote" {
		t.Fatalf("wrapped server entry %+v", pc.items[1].entry)
	}
}

func TestParseCatalogRejectsUnknown(t *testing.T) {
	for _, body := range []string{"", "just some text without list links", `{"foo": 1}`} {
		if _, err := ParseCatalog([]byte(body)); err == nil {
			t.Errorf("%q must be rejected", body)
		}
	}
}

func TestCatalogListSearchPaginationAndGet(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(awesomeMD))
	}))
	defer srv.Close()
	c := NewClient(nil)
	cfg := domain.RegistryConfig{ID: "awesome", Type: domain.RegistryTypeCatalog, BaseURL: srv.URL + "/README.md"}
	ctx := context.Background()

	p1, err := c.List(ctx, cfg, "", "", 3)
	if err != nil || len(p1.Items) != 3 || p1.NextCursor != "3" || p1.Total != 4 || p1.Format != FormatMarkdown {
		t.Fatalf("page1 %+v err=%v", p1, err)
	}
	p2, err := c.List(ctx, cfg, "", p1.NextCursor, 3)
	if err != nil || len(p2.Items) != 1 || p2.NextCursor != "" {
		t.Fatalf("page2 %+v err=%v", p2, err)
	}
	s, _ := c.List(ctx, cfg, "FIREWALL", "", 10)
	if len(s.Items) != 1 || s.Items[0].Name != "neoninnovationlab/neon-mcp-gateway" {
		t.Fatalf("search %+v", s.Items)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("catalog must be downloaded once and cached, hits=%d", hits)
	}
	d, err := c.Get(ctx, cfg, "inth3shadows/terse", "")
	if err != nil || len(d.Options) != 2 || d.Options[0].Config.Command != "uvx" {
		t.Fatalf("detail %+v err=%v", d, err)
	}
	if _, err := c.Get(ctx, cfg, "missing", ""); err == nil {
		t.Fatal("unknown entry must fail")
	}
	if err := c.Test(ctx, cfg); err != nil || atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("test must refetch: err=%v hits=%d", err, hits)
	}
}
