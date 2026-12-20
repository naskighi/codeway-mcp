package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

// Catalog formats detected from a static document (JSON, YAML or Markdown).
const (
	FormatServerJSON = "server.json"
	FormatMCPConfig  = "mcpServers"
	FormatMarkdown   = "markdown"

	catalogTTL = 10 * time.Minute
)

// catalogItem is one server found in a static catalog.
type catalogItem struct {
	entry   Entry
	server  *Server               // server.json documents
	configs []domain.ServerConfig // client config snippets (mcpServers)
	link    string                // Markdown: repository/docs link
	cmds    []string              // Markdown: install commands found in inline code
}

type parsedCatalog struct {
	at     time.Time
	format string
	items  []catalogItem
}

// RawURL rewrites GitHub page URLs to their raw content:
//
//	github.com/o/r                 -> raw.githubusercontent.com/o/r/HEAD/README.md
//	github.com/o/r/blob/ref/path   -> raw.githubusercontent.com/o/r/ref/path
func RawURL(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || !strings.EqualFold(p.Host, "github.com") {
		return strings.TrimSpace(u)
	}
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	switch {
	case len(parts) == 2:
		return "https://raw.githubusercontent.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + "/HEAD/README.md"
	case len(parts) >= 5 && parts[2] == "blob":
		return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
	}
	return strings.TrimSpace(u)
}

func (c *Client) catalog(ctx context.Context, cfg domain.RegistryConfig) (*parsedCatalog, error) {
	key := "catalog\x00" + cfg.ID + "\x00" + cfg.BaseURL
	c.mu.Lock()
	if pc, ok := c.catalogs[key]; ok && time.Since(pc.at) < catalogTTL {
		c.mu.Unlock()
		return pc, nil
	}
	c.mu.Unlock()

	body, err := c.fetch(ctx, cfg, RawURL(cfg.BaseURL))
	if err != nil {
		return nil, err
	}
	pc, err := ParseCatalog(body)
	if err != nil {
		return nil, fmt.Errorf("catálogo %s: %w", cfg.ID, err)
	}
	pc.at = time.Now()
	c.mu.Lock()
	c.catalogs[key] = pc
	c.mu.Unlock()
	return pc, nil
}

// ParseCatalog detects the document format and extracts its servers.
func ParseCatalog(body []byte) (*parsedCatalog, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("documento vazio")
	}
	var doc any
	if trimmed[0] == '{' || trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			// Client config files often carry comments (JSONC) or trailing commas.
			clean := stripJSONComments(trimmed)
			if json.Unmarshal(clean, &doc) == nil {
				return parseStructured(doc, clean)
			}
			if pc, ferr := parseStructured(nil, clean); ferr == nil {
				return pc, nil
			}
			return nil, fmt.Errorf("JSON inválido: %w", err)
		}
		return parseStructured(doc, trimmed)
	}
	// YAML only when the document is a mapping or a list (Markdown would also parse as a YAML string).
	if err := yaml.Unmarshal(trimmed, &doc); err == nil {
		switch doc.(type) {
		case map[string]any, []any:
			js, err := json.Marshal(doc)
			if err != nil {
				return nil, fmt.Errorf("YAML não convertível: %w", err)
			}
			return parseStructured(doc, js)
		}
	}
	items := parseMarkdown(string(trimmed))
	if len(items) == 0 {
		return nil, fmt.Errorf("nenhum servidor encontrado (esperado JSON/YAML de servidores ou uma lista Markdown com links)")
	}
	return &parsedCatalog{format: FormatMarkdown, items: items}, nil
}

// stripJSONComments removes // and /* */ comments that are outside of strings.
func stripJSONComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	inStr, esc := false, false
	for i := 0; i < len(b); i++ {
		ch := b[i]
		if inStr {
			out = append(out, ch)
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			out = append(out, ch)
			continue
		}
		if ch == '/' && i+1 < len(b) && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			out = append(out, '\n')
			continue
		}
		if ch == '/' && i+1 < len(b) && b[i+1] == '*' {
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		out = append(out, ch)
	}
	return out
}

// parseStructured handles server.json lists (optionally wrapped like the v0.1 API) and
// client configs ({"mcpServers": {...}} and the other shapes ParseFlexibleImport accepts).
func parseStructured(doc any, raw []byte) (*parsedCatalog, error) {
	if servers := serverJSONList(doc); len(servers) > 0 {
		items := make([]catalogItem, 0, len(servers))
		for i := range servers {
			s := servers[i]
			items = append(items, catalogItem{entry: Entry{
				Name: s.Name, Title: s.Title, Description: s.Description, Version: s.Version,
				WebsiteURL: s.WebsiteURL, RepoURL: s.Repository.URL, Icon: firstIcon(s), Kinds: kindsOf(s),
			}, server: &s})
		}
		return &parsedCatalog{format: FormatServerJSON, items: items}, nil
	}
	cfgs, err := config.ParseFlexibleImport(string(raw), "")
	if err != nil || len(cfgs) == 0 {
		return nil, fmt.Errorf("formato não reconhecido: use uma lista de server.json ou um objeto mcpServers")
	}
	sort.Slice(cfgs, func(i, j int) bool { return cfgs[i].Name < cfgs[j].Name })
	items := make([]catalogItem, 0, len(cfgs))
	for _, sc := range cfgs {
		items = append(items, catalogItem{entry: Entry{
			Name: sc.Name, Description: sc.Description, Version: "latest", WebsiteURL: sc.SourceURL, Kinds: kindsOfConfig(sc),
		}, configs: []domain.ServerConfig{sc}})
	}
	return &parsedCatalog{format: FormatMCPConfig, items: items}, nil
}

// serverJSONList returns server.json documents from: [server...], {servers:[server...]},
// {servers:[{server:{...}}]} or a single server.json object.
func serverJSONList(doc any) []Server {
	var list []any
	switch v := doc.(type) {
	case []any:
		list = v
	case map[string]any:
		if arr, ok := v["servers"].([]any); ok {
			list = arr
		} else if looksLikeServerJSON(v) {
			list = []any{v}
		}
	}
	var out []Server
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if inner, ok := m["server"].(map[string]any); ok {
			m = inner
		}
		if !looksLikeServerJSON(m) {
			continue
		}
		b, _ := json.Marshal(m)
		var s Server
		if json.Unmarshal(b, &s) == nil && s.Name != "" {
			out = append(out, s)
		}
	}
	return out
}

func looksLikeServerJSON(m map[string]any) bool {
	name, _ := m["name"].(string)
	if name == "" {
		return false
	}
	_, hasPk := m["packages"]
	_, hasRm := m["remotes"]
	_, hasVer := m["version"]
	return hasPk || hasRm || hasVer
}

func firstIcon(s Server) string {
	if len(s.Icons) > 0 {
		return s.Icons[0].Src
	}
	return ""
}

func kindsOfConfig(sc domain.ServerConfig) []string {
	if sc.URL != "" || sc.Type == domain.TransportSSE || sc.Type == domain.TransportStreamableHTTP {
		return []string{"remote"}
	}
	switch strings.ToLower(lastSegment(strings.ReplaceAll(sc.Command, `\`, "/"))) {
	case "npx", "npx.cmd", "node", "bunx", "pnpm":
		return []string{"npm"}
	case "uvx", "uv", "python", "python3", "pipx":
		return []string{"pypi"}
	case "docker", "podman":
		return []string{"oci"}
	}
	return []string{"config"}
}

// --- Markdown ("awesome" lists) --------------------------------------------------------------

var (
	mdItemRe    = regexp.MustCompile(`^\s{0,6}[-*+]\s+(?:\*\*)?\[([^\]]+)\]\(([^)\s]+)\)(?:\*\*)?(.*)$`)
	mdBadgeRe   = regexp.MustCompile(`\[!\[[^\]]*\]\([^)]*\)\]\([^)]*\)|!\[[^\]]*\]\([^)]*\)`)
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	mdHeadingRe = regexp.MustCompile(`^#{2,4}\s+(.+?)\s*#*\s*$`)
	mdCodeRe    = regexp.MustCompile("`([^`]+)`")
	mdCmdRe     = regexp.MustCompile(`^(npx|uvx|pipx|bunx|docker)\s+\S`)
	mdHTMLRe    = regexp.MustCompile(`<[^>]+>`)
	// Sections of "awesome" lists that link to articles, clients or tools rather than MCP servers.
	mdSkipSectionRe = regexp.MustCompile(`(?i)tutorial|communit|\bclients?\b|framework|tips|legend|star history|contribut|license|what is|resources|articles|videos|related`)
)

func parseMarkdown(md string) []catalogItem {
	var items []catalogItem
	seen := map[string]int{}
	category := ""
	inFence := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if h := mdHeadingRe.FindStringSubmatch(t); h != nil {
			category = cleanText(mdHTMLRe.ReplaceAllString(mdLinkRe.ReplaceAllString(h[1], "$1"), ""))
			continue
		}
		if category != "" && mdSkipSectionRe.MatchString(category) {
			continue
		}
		m := mdItemRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		title, link, rest := strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), m[3]
		if strings.HasPrefix(link, "#") || strings.HasPrefix(title, "!") || !strings.HasPrefix(link, "http") {
			continue // table of contents, images, relative links
		}
		var cmds []string
		for _, c := range mdCodeRe.FindAllStringSubmatch(rest, -1) {
			if cmd := strings.TrimSpace(c[1]); mdCmdRe.MatchString(cmd) {
				cmds = append(cmds, cmd)
			}
		}
		desc := mdBadgeRe.ReplaceAllString(rest, "")
		desc = mdLinkRe.ReplaceAllString(desc, "$1")
		desc = strings.ReplaceAll(desc, "`", "")
		desc = cleanText(desc)

		name := strings.TrimPrefix(title, "@")
		if n := seen[name]; n > 0 {
			seen[name] = n + 1
			name = name + " (" + strconv.Itoa(n+1) + ")"
		} else {
			seen[name] = 1
		}
		e := Entry{Name: name, Description: desc, Version: "latest", WebsiteURL: link, Category: category, Kinds: []string{"link"}}
		for _, c := range cmds {
			if k := kindsOfConfig(domain.ServerConfig{Command: strings.Fields(c)[0]}); k[0] != "config" && !contains(e.Kinds, k[0]) {
				e.Kinds = append(e.Kinds, k[0])
			}
		}
		if strings.Contains(link, "github.com/") {
			e.RepoURL = link
		}
		items = append(items, catalogItem{entry: e, link: link, cmds: cmds})
	}
	return items
}

// cleanText removes leading separators and legend emojis, and collapses spaces.
func cleanText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimLeftFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '–' || r == '—' || r == ':' || r == '|' ||
			unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) || r == '\ufe0f' || r == '\u200d'
	})
	return strings.TrimSpace(s)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// splitCommand splits a shell-like command line, honoring simple quotes.
func splitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case unicode.IsSpace(r):
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// --- List / Get over a catalog --------------------------------------------------------------

func (c *Client) listCatalog(ctx context.Context, cfg domain.RegistryConfig, search, cursor string, limit int) (Page, error) {
	pc, err := c.catalog(ctx, cfg)
	if err != nil {
		return Page{}, err
	}
	q := strings.ToLower(strings.TrimSpace(search))
	var matched []Entry
	for _, it := range pc.items {
		e := it.entry
		if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.Title+" "+e.Description+" "+e.Category), q) {
			matched = append(matched, e)
		}
	}
	offset, _ := strconv.Atoi(cursor)
	if offset < 0 || offset > len(matched) {
		offset = 0
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	page := Page{Items: append([]Entry{}, matched[offset:end]...), Total: len(matched), Format: pc.format}
	if end < len(matched) {
		page.NextCursor = strconv.Itoa(end)
	}
	return page, nil
}

func (c *Client) getCatalog(ctx context.Context, cfg domain.RegistryConfig, name string) (Detail, error) {
	pc, err := c.catalog(ctx, cfg)
	if err != nil {
		return Detail{}, err
	}
	for _, it := range pc.items {
		if it.entry.Name != name {
			continue
		}
		source := it.link
		if source == "" {
			source = it.entry.WebsiteURL
		}
		if source == "" {
			source = cfg.BaseURL + "#" + url.QueryEscape(name)
		}
		d := Detail{Entry: it.entry}
		switch {
		case it.server != nil:
			d.Options = BuildOptions(*it.server, source)
		case len(it.configs) > 0:
			d.Options = []InstallOption{configOption(it.configs[0], source)}
		default:
			d.Options = markdownOptions(it, source)
		}
		return d, nil
	}
	return Detail{}, fmt.Errorf("servidor %q não encontrado no catálogo %s", name, cfg.ID)
}

func configOption(sc domain.ServerConfig, source string) InstallOption {
	if sc.SourceURL == "" {
		sc.SourceURL = source
	}
	if err := domain.ValidateSlug(sc.Name); err != nil {
		sc.Name = SlugName(sc.Name)
	}
	opt := InstallOption{ID: "config-0", Kind: "config", Label: "Configuração do catálogo", Supported: true, Config: sc, Inputs: []EnvHint{}}
	for k, v := range sc.Env {
		if v == "" || strings.Contains(v, "<") || strings.Contains(strings.ToUpper(v), "YOUR") {
			opt.Inputs = append(opt.Inputs, EnvHint{Name: k, Required: true, Secret: looksSecret(k)})
		}
	}
	sort.Slice(opt.Inputs, func(i, j int) bool { return opt.Inputs[i].Name < opt.Inputs[j].Name })
	if sc.URL != "" {
		opt.CommandLine = sc.URL
		opt.Label = "Remoto"
	} else {
		opt.Runtime = sc.Command
		opt.CommandLine = strings.TrimSpace(sc.Command + " " + strings.Join(sc.Args, " "))
	}
	return opt
}

func markdownOptions(it catalogItem, source string) []InstallOption {
	out := []InstallOption{}
	for i, cmd := range it.cmds {
		parts := splitCommand(cmd)
		if len(parts) < 2 {
			continue
		}
		sc := domain.ServerConfig{
			Name: SlugName(it.entry.Name), Description: it.entry.Description, SourceURL: source,
			Type: domain.TransportStdio, Command: parts[0], Args: parts[1:],
		}
		out = append(out, InstallOption{
			ID: "cmd-" + strconv.Itoa(i), Kind: kindsOfConfig(sc)[0], Label: "Comando do catálogo · " + parts[0],
			Supported: true, Runtime: parts[0], Config: sc, Inputs: []EnvHint{}, CommandLine: cmd,
		})
	}
	// Always offer the AI-assisted registration from the linked page (README / docs).
	out = append(out, InstallOption{
		ID: "ai-0", Kind: "ai", Label: "Cadastro via IA (link)", Supported: true,
		Config:      domain.ServerConfig{Name: SlugName(it.entry.Name), SourceURL: it.link},
		Inputs:      []EnvHint{},
		CommandLine: it.link,
	})
	return out
}

func looksSecret(k string) bool {
	u := strings.ToUpper(k)
	for _, w := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASS", "AUTH", "CREDENTIAL"} {
		if strings.Contains(u, w) {
			return true
		}
	}
	return false
}
