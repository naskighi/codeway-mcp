package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func adminDo(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:3848"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func fakeInfisicalServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/auth/universal-auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "t", "expiresIn": 3600})
		case r.URL.Path == "/api/v3/secrets/raw":
			_ = json.NewEncoder(w).Encode(map[string]any{"secrets": []map[string]string{{"secretKey": "DB_PASSWORD", "secretValue": "TOP-SECRET"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestAdminAPI_SecretProvidersSettingsMaskingAndValidation(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()
	infisical := fakeInfisicalServer()
	defer infisical.Close()

	put := `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{"apiKey":"${infisical:/apis/OPENAI_API_KEY}"},"secretProviders":{"infisical":{"type":"infisical","siteUrl":"` + infisical.URL + `","projectId":"p","environment":"prod","clientId":"${INFISICAL_CLIENT_ID}","clientSecret":"literal-secret"}}}`
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", put); rec.Code != http.StatusOK {
		t.Fatalf("PUT settings: %d %s", rec.Code, rec.Body.String())
	}

	// GET: literal secret masked, ${VAR} and vault references shown in clear.
	rec := adminDo(t, h, http.MethodGet, "/api/settings", "")
	body := rec.Body.String()
	if strings.Contains(body, "literal-secret") {
		t.Fatalf("literal client secret leaked: %s", body)
	}
	var got struct {
		AI struct {
			APIKey string `json:"apiKey"`
		} `json:"ai"`
		SecretProviders map[string]struct {
			ClientID     string `json:"clientId"`
			ClientSecret string `json:"clientSecret"`
		} `json:"secretProviders"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	p := got.SecretProviders["infisical"]
	if p.ClientID != "${INFISICAL_CLIENT_ID}" || p.ClientSecret != MaskedSecret || got.AI.APIKey != "${infisical:/apis/OPENAI_API_KEY}" {
		t.Fatalf("unexpected masking: %+v ai=%q", p, got.AI.APIKey)
	}

	// PUT with the masked placeholder keeps the stored literal secret.
	back := strings.Replace(body, `"projectId":"p"`, `"projectId":"p2"`, 1)
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", back); rec.Code != http.StatusOK {
		t.Fatalf("PUT masked: %d %s", rec.Code, rec.Body.String())
	}
	if kept := srv.store.GetSettings().SecretProviders["infisical"].ClientSecret; kept != "literal-secret" {
		t.Fatalf("masked placeholder overwrote the stored secret: %q", kept)
	}

	// A provider credential referencing a vault is rejected (circular).
	circ := strings.Replace(put, `"literal-secret"`, `"${infisical:/x/Y}"`, 1)
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", circ); rec.Code != http.StatusBadRequest {
		t.Fatalf("circular reference must be rejected, got %d", rec.Code)
	}
}

func TestAdminAPI_SecretProviderTestAndKeys(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()
	infisical := fakeInfisicalServer()
	defer infisical.Close()

	put := `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{},"secretProviders":{"infisical":{"type":"infisical","siteUrl":"` + infisical.URL + `","projectId":"p","clientId":"a","clientSecret":"b"}}}`
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", put); rec.Code != http.StatusOK {
		t.Fatalf("PUT settings: %d %s", rec.Code, rec.Body.String())
	}

	rec := adminDo(t, h, http.MethodPost, "/api/secret-providers/infisical/test", "{}")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}

	rec = adminDo(t, h, http.MethodGet, "/api/secret-providers/infisical/keys?path=/cogna", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DB_PASSWORD") {
		t.Fatalf("keys: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "TOP-SECRET") {
		t.Fatal("keys endpoint must never return secret values")
	}

	if rec := adminDo(t, h, http.MethodGet, "/api/secret-providers/infisical/test", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET test must be 405, got %d", rec.Code)
	}
	if rec := adminDo(t, h, http.MethodPost, "/api/secret-providers/missing/test", "{}"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown provider must be 404, got %d", rec.Code)
	}
}
