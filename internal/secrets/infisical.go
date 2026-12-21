package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

var infisicalKeyRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)

// InfisicalRef is a parsed Infisical reference: [environment@]/folder/path/KEY.
type InfisicalRef struct {
	Environment string
	Path        string
	Key         string
}

// ParseInfisicalRef parses "[env@]/folder/KEY" (a bare "KEY" means folder "/").
func ParseInfisicalRef(ref string) (InfisicalRef, error) {
	var out InfisicalRef
	ref = strings.TrimSpace(ref)
	if at := strings.IndexByte(ref, '@'); at > 0 {
		out.Environment = ref[:at]
		ref = ref[at+1:]
	}
	idx := strings.LastIndexByte(ref, '/')
	if idx < 0 {
		out.Path, out.Key = "/", ref
	} else {
		out.Path, out.Key = ref[:idx], ref[idx+1:]
		if out.Path == "" {
			out.Path = "/"
		}
	}
	if !strings.HasPrefix(out.Path, "/") {
		out.Path = "/" + out.Path
	}
	if !infisicalKeyRe.MatchString(out.Key) {
		return InfisicalRef{}, fmt.Errorf("invalid secret key %q in reference", out.Key)
	}
	return out, nil
}

type infisical struct {
	cfg domain.SecretProviderConfig
	hc  *http.Client

	mu       sync.Mutex
	token    string
	tokenExp time.Time
}

func newInfisical(cfg domain.SecretProviderConfig) *infisical {
	return &infisical{cfg: cfg, hc: &http.Client{Timeout: 15 * time.Second}}
}

func (p *infisical) base() string { return strings.TrimRight(strings.TrimSpace(p.cfg.SiteURL), "/") }

func (p *infisical) env(override string) string {
	if override != "" {
		return override
	}
	if p.cfg.Environment != "" {
		return p.cfg.Environment
	}
	return "prod"
}

func (p *infisical) login(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.tokenExp) {
		return p.token, nil
	}
	body, _ := json.Marshal(map[string]string{
		"clientId":     ExpandOSEnv(p.cfg.ClientID),
		"clientSecret": ExpandOSEnv(p.cfg.ClientSecret),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base()+"/api/v1/auth/universal-auth/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("infisical login: %w", scrubURLError(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("infisical login failed: HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"accessToken"`
		ExpiresIn   int    `json:"expiresIn"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("infisical login: unexpected response")
	}
	ttl := time.Duration(out.ExpiresIn) * time.Second
	if ttl <= 0 || ttl > time.Hour {
		ttl = 30 * time.Minute
	}
	p.token = out.AccessToken
	// Renew a little early.
	p.tokenExp = time.Now().Add(ttl - 30*time.Second)
	return p.token, nil
}

func (p *infisical) get(ctx context.Context, endpoint string, q url.Values, out any) error {
	tok, err := p.login(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base()+endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := p.hc.Do(req)
	if err != nil {
		return fmt.Errorf("infisical request: %w", scrubURLError(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		p.mu.Lock()
		p.token = ""
		p.mu.Unlock()
		return fmt.Errorf("infisical: unauthorized (HTTP 401)")
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("not found in Infisical (HTTP 404)")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("infisical request failed: HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("infisical: unexpected response")
	}
	return nil
}

func (p *infisical) Get(ctx context.Context, ref string) (string, error) {
	r, err := ParseInfisicalRef(ref)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("workspaceId", p.cfg.ProjectID)
	q.Set("environment", p.env(r.Environment))
	q.Set("secretPath", r.Path)
	q.Set("include_imports", "true")
	var out struct {
		Secret struct {
			SecretValue string `json:"secretValue"`
		} `json:"secret"`
	}
	if err := p.get(ctx, "/api/v3/secrets/raw/"+url.PathEscape(r.Key), q, &out); err != nil {
		return "", err
	}
	return out.Secret.SecretValue, nil
}

func normalizeInfisicalPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	return path
}

func (p *infisical) List(ctx context.Context, environment, path string) ([]string, error) {
	path = normalizeInfisicalPath(path)
	q := url.Values{}
	q.Set("workspaceId", p.cfg.ProjectID)
	q.Set("environment", p.env(environment))
	q.Set("secretPath", path)
	var out struct {
		Secrets []struct {
			SecretKey string `json:"secretKey"`
		} `json:"secrets"`
	}
	if err := p.get(ctx, "/api/v3/secrets/raw", q, &out); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(out.Secrets))
	for _, s := range out.Secrets {
		keys = append(keys, s.SecretKey)
	}
	return keys, nil
}

func (p *infisical) ListEntries(ctx context.Context, environment, path string) (ListResult, error) {
	path = normalizeInfisicalPath(path)
	keys, err := p.List(ctx, environment, path)
	if err != nil {
		return ListResult{}, err
	}
	fq := url.Values{}
	fq.Set("workspaceId", p.cfg.ProjectID)
	fq.Set("environment", p.env(environment))
	fq.Set("path", path)
	var fOut struct {
		Folders []struct {
			Name string `json:"name"`
		} `json:"folders"`
	}
	folders := []string{}
	if err := p.get(ctx, "/api/v1/folders", fq, &fOut); err == nil {
		folders = make([]string, 0, len(fOut.Folders))
		for _, f := range fOut.Folders {
			if f.Name != "" {
				folders = append(folders, f.Name)
			}
		}
	}
	return ListResult{Folders: folders, Keys: keys}, nil
}

func (p *infisical) Test(ctx context.Context) error {
	p.mu.Lock()
	p.token = ""
	p.mu.Unlock()
	_, err := p.login(ctx)
	return err
}

// scrubURLError drops the request URL from net/http errors to keep logs short and free of query strings.
func scrubURLError(err error) error {
	if ue, ok := err.(*url.Error); ok {
		return ue.Err
	}
	return err
}
