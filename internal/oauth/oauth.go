package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/netguard"
)

// Metadata holds discovered OAuth 2.1 authorization server endpoints.
type Metadata struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint,omitempty"`
}

type protectedResourceMeta struct {
	AuthorizationServers []string `json:"authorization_servers"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int64  `json:"expires_in,omitempty"`
	TokenType    string `json:"token_type,omitempty"`
	Error        string `json:"error,omitempty"`
	ErrorDesc    string `json:"error_description,omitempty"`
}

// DiscoverMetadata discovers OAuth endpoints via RFC 9728 and RFC 8414 for an MCP server URL.
func DiscoverMetadata(ctx context.Context, mcpURL string) (Metadata, error) {
	u, err := url.Parse(strings.TrimSpace(mcpURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return Metadata{}, fmt.Errorf("invalid MCP server URL %q", mcpURL)
	}
	origin := u.Scheme + "://" + u.Host
	client := netguard.NewSafeExternalClient(10*time.Second, netguard.Options{AllowLoopback: testing.Testing()})

	authServerBase := origin
	// 1. Try RFC 9728 Protected Resource Metadata
	if pr, ok := fetchJSON[protectedResourceMeta](ctx, client, origin+"/.well-known/oauth-protected-resource"); ok && len(pr.AuthorizationServers) > 0 {
		candidate := strings.TrimRight(pr.AuthorizationServers[0], "/")
		if validateOAuthEndpointURL(candidate) == nil {
			authServerBase = candidate
		}
	}

	// 2. Try RFC 8414 Authorization Server Metadata (then OIDC fallback)
	for _, wellKnown := range []string{
		authServerBase + "/.well-known/oauth-authorization-server",
		authServerBase + "/.well-known/openid-configuration",
	} {
		if md, ok := fetchJSON[Metadata](ctx, client, wellKnown); ok && md.AuthorizationEndpoint != "" && md.TokenEndpoint != "" {
			if err := validateOAuthMetadata(md); err != nil {
				return Metadata{}, err
			}
			return md, nil
		}
	}

	return Metadata{}, fmt.Errorf("could not discover OAuth endpoints at %s", origin)
}

// RegisterDynamicClient performs RFC 7591 dynamic client registration for a public PKCE client.
func RegisterDynamicClient(ctx context.Context, registrationEndpoint, redirectURI string) (string, error) {
	payload, _ := json.Marshal(map[string]any{
		"client_name":                "CodewayMCP",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, registrationEndpoint, strings.NewReader(string(payload)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := netguard.NewSafeExternalClient(10*time.Second, netguard.Options{AllowLoopback: testing.Testing()})
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("dynamic client registration failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.ClientID == "" {
		return "", fmt.Errorf("invalid registration response: missing client_id")
	}
	return out.ClientID, nil
}

// EnsureValidToken returns a valid Bearer access token, refreshing with refresh_token when needed.
// The boolean return indicates whether cfg was mutated (new tokens) and should be persisted.
func EnsureValidToken(ctx context.Context, cfg *domain.OAuthConfig) (string, bool, error) {
	if cfg == nil || !cfg.Enabled {
		return "", false, nil
	}
	now := time.Now().Unix()
	if cfg.AccessToken != "" && (cfg.ExpiresAt == 0 || now < cfg.ExpiresAt-60) {
		return cfg.AccessToken, false, nil
	}
	if cfg.RefreshToken == "" || cfg.TokenEndpoint == "" {
		return "", false, fmt.Errorf("OAuth token missing or expired; re-authenticate in Servers")
	}

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {cfg.RefreshToken},
	}
	if cfg.ClientID != "" {
		form.Set("client_id", cfg.ClientID)
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	tr, err := exchangeToken(ctx, cfg.TokenEndpoint, form)
	if err != nil {
		return "", false, err
	}
	cfg.AccessToken = tr.AccessToken
	if tr.RefreshToken != "" {
		cfg.RefreshToken = tr.RefreshToken
	}
	if tr.ExpiresIn > 0 {
		cfg.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
	}
	return cfg.AccessToken, true, nil
}

// StartPKCEFlow starts a local 127.0.0.1 callback server, discovers endpoints if needed,
// and returns the browser authorization URL plus a channel that receives nil or an error once finished.
func StartPKCEFlow(
	ctx context.Context,
	mcpURL string,
	cfg *domain.OAuthConfig,
	onSuccess func(*domain.OAuthConfig),
) (string, <-chan error, error) {
	if cfg == nil {
		cfg = &domain.OAuthConfig{Enabled: true}
	}
	cfg.Enabled = true

	if cfg.AuthorizationEndpoint == "" || cfg.TokenEndpoint == "" {
		md, err := DiscoverMetadata(ctx, mcpURL)
		if err != nil {
			return "", nil, err
		}
		if cfg.AuthorizationEndpoint == "" {
			cfg.AuthorizationEndpoint = md.AuthorizationEndpoint
		}
		if cfg.TokenEndpoint == "" {
			cfg.TokenEndpoint = md.TokenEndpoint
		}
		if cfg.RegistrationEndpoint == "" {
			cfg.RegistrationEndpoint = md.RegistrationEndpoint
		}
	}

	if err := validateOAuthEndpointURL(cfg.AuthorizationEndpoint); err != nil {
		return "", nil, fmt.Errorf("invalid authorization endpoint: %w", err)
	}
	if err := validateOAuthEndpointURL(cfg.TokenEndpoint); err != nil {
		return "", nil, fmt.Errorf("invalid token endpoint: %w", err)
	}
	if cfg.RegistrationEndpoint != "" {
		if err := validateOAuthEndpointURL(cfg.RegistrationEndpoint); err != nil {
			return "", nil, fmt.Errorf("invalid registration endpoint: %w", err)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("failed to bind local OAuth callback: %w", err)
	}
	redirectURI := fmt.Sprintf("http://%s/callback", ln.Addr().String())

	if cfg.ClientID == "" {
		if cfg.RegistrationEndpoint == "" {
			_ = ln.Close()
			return "", nil, fmt.Errorf("OAuth clientId is required when server has no dynamic registration endpoint")
		}
		cid, err := RegisterDynamicClient(ctx, cfg.RegistrationEndpoint, redirectURI)
		if err != nil {
			_ = ln.Close()
			return "", nil, err
		}
		cfg.ClientID = cid
	}

	verifier := randomBase64URL(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state := randomBase64URL(16)

	authU, err := url.Parse(cfg.AuthorizationEndpoint)
	if err != nil {
		_ = ln.Close()
		return "", nil, err
	}
	q := authU.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	if cfg.Scope != "" {
		q.Set("scope", cfg.Scope)
	}
	authU.RawQuery = q.Encode()

	doneCh := make(chan error, 1)
	mux := http.NewServeMux()
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		rq := r.URL.Query()
		if errParam := rq.Get("error"); errParam != "" {
			msg := fmt.Sprintf("OAuth denied: %s (%s)", errParam, rq.Get("error_description"))
			http.Error(w, msg, http.StatusBadRequest)
			select {
			case doneCh <- fmt.Errorf("%s", msg):
			default:
			}
			go srv.Shutdown(context.Background())
			return
		}
		if rq.Get("state") != state {
			http.Error(w, "Invalid OAuth state", http.StatusBadRequest)
			return
		}
		code := rq.Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			return
		}

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {redirectURI},
			"client_id":     {cfg.ClientID},
			"code_verifier": {verifier},
		}
		if cfg.ClientSecret != "" {
			form.Set("client_secret", cfg.ClientSecret)
		}
		tr, exErr := exchangeToken(r.Context(), cfg.TokenEndpoint, form)
		if exErr != nil {
			http.Error(w, "Token exchange failed: "+exErr.Error(), http.StatusBadGateway)
			select {
			case doneCh <- exErr:
			default:
			}
			go srv.Shutdown(context.Background())
			return
		}

		cfg.AccessToken = tr.AccessToken
		if tr.RefreshToken != "" {
			cfg.RefreshToken = tr.RefreshToken
		}
		if tr.ExpiresIn > 0 {
			cfg.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
		}
		if onSuccess != nil {
			onSuccess(cfg)
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><body style="font-family:system-ui;text-align:center;padding:60px;background:#0f172a;color:#f8fafc"><h2>CodewayMCP</h2><p>Autorização OAuth 2.1 concluída com sucesso! Você pode fechar esta aba.</p></body></html>`)
		select {
		case doneCh <- nil:
		default:
		}
		go srv.Shutdown(context.Background())
	})

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			select {
			case doneCh <- err:
			default:
			}
		}
	}()

	go func() {
		timer := time.NewTimer(3 * time.Minute)
		defer timer.Stop()
		select {
		case <-timer.C:
			_ = srv.Shutdown(context.Background())
			select {
			case doneCh <- fmt.Errorf("OAuth callback timed out"):
			default:
			}
		case <-ctx.Done():
			_ = srv.Shutdown(context.Background())
		}
	}()

	return authU.String(), doneCh, nil
}

func exchangeToken(ctx context.Context, tokenEndpoint string, form url.Values) (tokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := netguard.NewSafeExternalClient(12*time.Second, netguard.Options{AllowLoopback: testing.Testing()})
	resp, err := client.Do(req)
	if err != nil {
		return tokenResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return tokenResponse{}, fmt.Errorf("invalid token response (%d): %w", resp.StatusCode, err)
	}
	if tr.Error != "" || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return tokenResponse{}, fmt.Errorf("token error (%d): %s %s", resp.StatusCode, tr.Error, tr.ErrorDesc)
	}
	if tr.AccessToken == "" {
		return tokenResponse{}, fmt.Errorf("token response missing access_token")
	}
	return tr, nil
}

func fetchJSON[T any](ctx context.Context, client *http.Client, targetURL string) (T, bool) {
	var zero T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return zero, false
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return zero, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		return zero, false
	}
	return out, true
}

func validateOAuthMetadata(md Metadata) error {
	if err := validateOAuthEndpointURL(md.AuthorizationEndpoint); err != nil {
		return fmt.Errorf("invalid authorization_endpoint: %w", err)
	}
	if err := validateOAuthEndpointURL(md.TokenEndpoint); err != nil {
		return fmt.Errorf("invalid token_endpoint: %w", err)
	}
	if md.RegistrationEndpoint != "" {
		if err := validateOAuthEndpointURL(md.RegistrationEndpoint); err != nil {
			return fmt.Errorf("invalid registration_endpoint: %w", err)
		}
	}
	return nil
}

// validateOAuthEndpointURL requires https:// (or http:// only on loopback for local dev).
func validateOAuthEndpointURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("malformed URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		h := strings.ToLower(u.Hostname())
		if h == "127.0.0.1" || h == "::1" || h == "localhost" {
			return nil
		}
		return fmt.Errorf("non-loopback http scheme is not allowed for OAuth endpoint %q", raw)
	default:
		return fmt.Errorf("unsupported URL scheme %q in OAuth endpoint", u.Scheme)
	}
}

func randomBase64URL(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
