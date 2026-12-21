// Package registry is a client for MCP Registry servers implementing the open API v0.1
// (registry.modelcontextprotocol.io and compatible self-hosted registries).
//
//	GET {baseUrl}/v0.1/servers?limit=&cursor=&search=&version=latest
//	GET {baseUrl}/v0.1/servers/{serverName}/versions/{version}
//
// Entries are normalized and turned into ready-to-review CodewayMCP server configs.
package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/netguard"
)

const (
	defaultLimit = 30
	maxLimit     = 100
	maxBody      = 8 << 20
	cacheTTL     = 2 * time.Minute
	officialMeta = "io.modelcontextprotocol.registry/official"
)

// --- Raw API model (server.json) -----------------------------------------------------------

// KeyValueInput is a header or environment variable declared by a server.
type KeyValueInput struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value,omitempty"`
	Default     string `json:"default,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	IsRequired  bool   `json:"isRequired,omitempty"`
	IsSecret    bool   `json:"isSecret,omitempty"`
	// Variables declares {placeholders} used inside Value.
	Variables map[string]Variable `json:"variables,omitempty"`
}

// Variable is a {placeholder} declared by an argument, header, env var or remote URL.
type Variable struct {
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
	IsRequired  bool   `json:"isRequired,omitempty"`
	IsSecret    bool   `json:"isSecret,omitempty"`
}

// Argument is a runtime or package argument (positional or named).
type Argument struct {
	Type        string              `json:"type"`
	Name        string              `json:"name,omitempty"`
	Value       string              `json:"value,omitempty"`
	Default     string              `json:"default,omitempty"`
	ValueHint   string              `json:"valueHint,omitempty"`
	IsRequired  bool                `json:"isRequired,omitempty"`
	Description string              `json:"description,omitempty"`
	Variables   map[string]Variable `json:"variables,omitempty"`
}

// Transport describes how a package is spoken to.
type Transport struct {
	Type    string          `json:"type"`
	URL     string          `json:"url,omitempty"`
	Headers []KeyValueInput `json:"headers,omitempty"`
}

// Package is a locally executed distribution of a server (npm, pypi, oci, ...).
type Package struct {
	RegistryType         string          `json:"registryType"`
	Identifier           string          `json:"identifier"`
	Version              string          `json:"version,omitempty"`
	RuntimeHint          string          `json:"runtimeHint,omitempty"`
	Transport            Transport       `json:"transport"`
	RuntimeArguments     []Argument      `json:"runtimeArguments,omitempty"`
	PackageArguments     []Argument      `json:"packageArguments,omitempty"`
	EnvironmentVariables []KeyValueInput `json:"environmentVariables,omitempty"`
}

// Remote is a hosted server reached over HTTP.
type Remote struct {
	Type      string              `json:"type"`
	URL       string              `json:"url"`
	Headers   []KeyValueInput     `json:"headers,omitempty"`
	Variables map[string]Variable `json:"variables,omitempty"`
}

// Icon of a server.
type Icon struct {
	Src string `json:"src"`
}

// Repository metadata.
type Repository struct {
	URL string `json:"url,omitempty"`
}

// Server is the server.json document.
type Server struct {
	Name        string     `json:"name"`
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
	Version     string     `json:"version"`
	WebsiteURL  string     `json:"websiteUrl,omitempty"`
	Repository  Repository `json:"repository,omitempty"`
	Icons       []Icon     `json:"icons,omitempty"`
	Packages    []Package  `json:"packages,omitempty"`
	Remotes     []Remote   `json:"remotes,omitempty"`
}

type apiItem struct {
	Server Server                     `json:"server"`
	Meta   map[string]json.RawMessage `json:"_meta,omitempty"`
}

type apiList struct {
	Servers  []apiItem `json:"servers"`
	Metadata struct {
		NextCursor string `json:"nextCursor"`
		Count      int    `json:"count"`
	} `json:"metadata"`
}

// --- Normalized model ----------------------------------------------------------------------

// Entry is a registry server summarized for listing.
type Entry struct {
	Name        string   `json:"name"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Version     string   `json:"version"`
	WebsiteURL  string   `json:"websiteUrl,omitempty"`
	RepoURL     string   `json:"repositoryUrl,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Kinds       []string `json:"kinds"` // remote, npm, pypi, oci, ...
	Status      string   `json:"status,omitempty"`
	PublishedAt string   `json:"publishedAt,omitempty"`
	Category    string   `json:"category,omitempty"` // catalogs: section heading
}

// Page is a page of entries.
type Page struct {
	Items      []Entry `json:"items"`
	NextCursor string  `json:"nextCursor,omitempty"`
	Total      int     `json:"total,omitempty"`  // catalogs only
	Format     string  `json:"format,omitempty"` // catalogs only: server.json | mcpServers | markdown
}

// EnvHint describes a variable/header the user must (or may) fill before using the server.
type EnvHint struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Header      bool   `json:"header,omitempty"`
}

// InstallOption is one way to run the server, ready to be reviewed and saved.
type InstallOption struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	Label       string              `json:"label"`
	Supported   bool                `json:"supported"`
	Reason      string              `json:"reason,omitempty"`
	Runtime     string              `json:"runtime,omitempty"`
	Config      domain.ServerConfig `json:"config"`
	Inputs      []EnvHint           `json:"inputs"`
	CommandLine string              `json:"commandLine,omitempty"`
}

// Detail is a full server description with install options.
type Detail struct {
	Entry
	Options []InstallOption `json:"options"`
}

// --- Client --------------------------------------------------------------------------------

// HeaderResolver expands header values (${VAR}, ${provider:ref}) before a request is sent.
type HeaderResolver func(ctx context.Context, v string) (string, error)

// Client talks to registries and caches responses for a short time.
type Client struct {
	hc      *http.Client
	resolve HeaderResolver

	mu       sync.Mutex
	cache    map[string]cached
	catalogs map[string]*parsedCatalog
	inflight map[string]*inflightFetch
}

type inflightFetch struct {
	wg   sync.WaitGroup
	body []byte
	err  error
}

type cached struct {
	at   time.Time
	body []byte
}

// NewClient returns a Client. resolve may be nil.
func NewClient(resolve HeaderResolver) *Client {
	return &Client{
		hc:       netguard.NewSafeExternalClient(30*time.Second, netguard.Options{AllowLoopback: testing.Testing()}),
		resolve:  resolve,
		cache:    make(map[string]cached),
		catalogs: make(map[string]*parsedCatalog),
		inflight: make(map[string]*inflightFetch),
	}
}

func base(cfg domain.RegistryConfig) string {
	return strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
}

func (c *Client) get(ctx context.Context, cfg domain.RegistryConfig, path string, q url.Values) ([]byte, error) {
	u := base(cfg) + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	key := cfg.ID + "\x00" + u
	c.mu.Lock()
	if hit, ok := c.cache[key]; ok && time.Since(hit.at) < cacheTTL {
		c.mu.Unlock()
		return hit.body, nil
	}
	if call, active := c.inflight[key]; active {
		c.mu.Unlock()
		call.wg.Wait()
		return call.body, call.err
	}
	call := &inflightFetch{}
	call.wg.Add(1)
	c.inflight[key] = call
	c.mu.Unlock()

	body, err := c.fetch(ctx, cfg, u)
	c.mu.Lock()
	delete(c.inflight, key)
	if err == nil {
		c.cache[key] = cached{at: time.Now(), body: body}
		if len(c.cache) > 500 {
			for k, v := range c.cache {
				if time.Since(v.at) >= cacheTTL {
					delete(c.cache, k)
				}
			}
		}
	}
	c.mu.Unlock()
	call.body, call.err = body, err
	call.wg.Done()
	return body, err
}

// fetch performs a GET with the registry headers (resolved through the secrets manager).
func (c *Client) fetch(ctx context.Context, cfg domain.RegistryConfig, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, application/yaml, text/markdown, text/plain;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", "codeway-mcp")
	for k, v := range cfg.Headers {
		if c.resolve != nil {
			if v, err = c.resolve(ctx, v); err != nil {
				return nil, fmt.Errorf("header %s: %w", k, err)
			}
		}
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err
		}
		return nil, fmt.Errorf("registry %s: %w", cfg.ID, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("registry %s: not found (HTTP 404)", cfg.ID)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry %s: HTTP %d", cfg.ID, resp.StatusCode)
	}
	return body, nil
}

// List returns one page of the latest version of each server.
func (c *Client) List(ctx context.Context, cfg domain.RegistryConfig, search, cursor string, limit int) (Page, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	if cfg.Type == domain.RegistryTypeCatalog {
		return c.listCatalog(ctx, cfg, search, cursor, limit)
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(limit))
	q.Set("version", "latest")
	if s := strings.TrimSpace(search); s != "" {
		q.Set("search", s)
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	body, err := c.get(ctx, cfg, "/v0.1/servers", q)
	if err != nil {
		return Page{}, err
	}
	var raw apiList
	if err := json.Unmarshal(body, &raw); err != nil {
		return Page{}, fmt.Errorf("registry %s: response is not MCP Registry v0.1 (%v)", cfg.ID, err)
	}
	page := Page{Items: make([]Entry, 0, len(raw.Servers)), NextCursor: raw.Metadata.NextCursor}
	// Registries that ignore version=latest may return several versions: keep one per name,
	// preferring the one flagged isLatest.
	index := make(map[string]int, len(raw.Servers))
	for _, it := range raw.Servers {
		if it.Server.Name == "" {
			continue
		}
		e, isLatest := toEntry(it)
		if i, ok := index[e.Name]; ok {
			if isLatest {
				page.Items[i] = e
			}
			continue
		}
		index[e.Name] = len(page.Items)
		page.Items = append(page.Items, e)
	}
	return page, nil
}

// Get returns the full description of a server version ("latest" when empty).
func (c *Client) Get(ctx context.Context, cfg domain.RegistryConfig, name, version string) (Detail, error) {
	if strings.TrimSpace(name) == "" {
		return Detail{}, fmt.Errorf("server name is required")
	}
	if cfg.Type == domain.RegistryTypeCatalog {
		return c.getCatalog(ctx, cfg, name)
	}
	if version == "" {
		version = "latest"
	}
	path := "/v0.1/servers/" + url.PathEscape(name) + "/versions/" + url.PathEscape(version)
	body, err := c.get(ctx, cfg, path, nil)
	if err != nil {
		return Detail{}, err
	}
	var it apiItem
	if err := json.Unmarshal(body, &it); err != nil || it.Server.Name == "" {
		return Detail{}, fmt.Errorf("registry %s: unexpected server response", cfg.ID)
	}
	e, _ := toEntry(it)
	return Detail{Entry: e, Options: BuildOptions(it.Server, base(cfg)+path)}, nil
}

// Test checks that baseURL speaks API v0.1.
func (c *Client) Test(ctx context.Context, cfg domain.RegistryConfig) error {
	c.mu.Lock()
	for k := range c.cache {
		if strings.HasPrefix(k, cfg.ID+"\x00") {
			delete(c.cache, k)
		}
	}
	for k := range c.catalogs {
		if strings.HasPrefix(k, "catalog\x00"+cfg.ID+"\x00") {
			delete(c.catalogs, k)
		}
	}
	c.mu.Unlock()
	_, err := c.List(ctx, cfg, "", "", 1)
	return err
}

func toEntry(it apiItem) (Entry, bool) {
	s := it.Server
	e := Entry{
		Name:        s.Name,
		Title:       s.Title,
		Description: s.Description,
		Version:     s.Version,
		WebsiteURL:  s.WebsiteURL,
		RepoURL:     s.Repository.URL,
		Kinds:       kindsOf(s),
	}
	if len(s.Icons) > 0 {
		e.Icon = s.Icons[0].Src
	}
	isLatest := true
	if raw, ok := it.Meta[officialMeta]; ok {
		var m struct {
			Status      string `json:"status"`
			PublishedAt string `json:"publishedAt"`
			IsLatest    *bool  `json:"isLatest"`
		}
		if json.Unmarshal(raw, &m) == nil {
			e.Status = m.Status
			e.PublishedAt = m.PublishedAt
			if m.IsLatest != nil {
				isLatest = *m.IsLatest
			}
		}
	}
	return e, isLatest
}

func kindsOf(s Server) []string {
	seen := map[string]bool{}
	out := []string{}
	if len(s.Remotes) > 0 {
		seen["remote"] = true
		out = append(out, "remote")
	}
	for _, p := range s.Packages {
		k := strings.ToLower(p.RegistryType)
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
