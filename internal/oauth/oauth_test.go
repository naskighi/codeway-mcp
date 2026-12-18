package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestDiscoverMetadata_And_EnsureValidTokenRefresh(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"authorization_servers": []string{srv.URL},
			})
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(Metadata{
				AuthorizationEndpoint: srv.URL + "/authorize",
				TokenEndpoint:         srv.URL + "/token",
				RegistrationEndpoint:  srv.URL + "/register",
			})
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "ref-1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "acc-new",
				"refresh_token": "ref-2",
				"expires_in":    3600,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	md, err := DiscoverMetadata(context.Background(), srv.URL+"/mcp")
	if err != nil {
		t.Fatalf("DiscoverMetadata failed: %v", err)
	}
	if md.AuthorizationEndpoint != srv.URL+"/authorize" || md.TokenEndpoint != srv.URL+"/token" {
		t.Fatalf("unexpected metadata: %+v", md)
	}

	cfg := &domain.OAuthConfig{
		Enabled:       true,
		ClientID:      "cid-1",
		TokenEndpoint: md.TokenEndpoint,
		AccessToken:   "acc-expired",
		RefreshToken:  "ref-1",
		ExpiresAt:     time.Now().Unix() - 10,
	}
	tok, refreshed, err := EnsureValidToken(context.Background(), cfg)
	if err != nil {
		t.Fatalf("EnsureValidToken failed: %v", err)
	}
	if !refreshed || tok != "acc-new" || cfg.RefreshToken != "ref-2" {
		t.Fatalf("expected refreshed token acc-new/ref-2, got tok=%q refreshed=%v cfg=%+v", tok, refreshed, cfg)
	}
}

func TestStartPKCEFlow_CallbackExchange(t *testing.T) {
	var authSrv *httptest.Server
	authSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(Metadata{
				AuthorizationEndpoint: authSrv.URL + "/authorize",
				TokenEndpoint:         authSrv.URL + "/token",
				RegistrationEndpoint:  authSrv.URL + "/register",
			})
		case "/register":
			_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "dyn-client"})
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "code-123" || r.Form.Get("code_verifier") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "pkce-access-token",
				"refresh_token": "pkce-refresh-token",
				"expires_in":    1800,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer authSrv.Close()

	cfg := &domain.OAuthConfig{Enabled: true}
	var saved *domain.OAuthConfig
	authURL, doneCh, err := StartPKCEFlow(context.Background(), authSrv.URL+"/mcp", cfg, func(u *domain.OAuthConfig) {
		saved = u
	})
	if err != nil {
		t.Fatalf("StartPKCEFlow failed: %v", err)
	}

	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	cb := u.Query().Get("redirect_uri") + "?code=code-123&state=" + url.QueryEscape(u.Query().Get("state"))
	resp, err := http.Get(cb)
	if err != nil {
		t.Fatalf("callback request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on callback, got %d", resp.StatusCode)
	}

	if err := <-doneCh; err != nil {
		t.Fatalf("PKCE flow returned error: %v", err)
	}
	if saved == nil || saved.AccessToken != "pkce-access-token" || saved.ClientID != "dyn-client" {
		t.Fatalf("unexpected saved OAuth config: %+v", saved)
	}
}

func TestOAuth_RejectsUnsafeEndpointSchemes(t *testing.T) {
	badAuthEndpoints := []string{
		"javascript:alert(1)",
		"file:///etc/passwd",
		"http://evil.example/authorize",
	}
	for _, ep := range badAuthEndpoints {
		_, _, err := StartPKCEFlow(context.Background(), "https://mcp.example.com", &domain.OAuthConfig{
			Enabled:               true,
			ClientID:              "cid",
			AuthorizationEndpoint: ep,
			TokenEndpoint:         "https://mcp.example.com/token",
		}, nil)
		if err == nil {
			t.Fatalf("expected error for unsafe authorizationEndpoint %q", ep)
		}
	}
}
