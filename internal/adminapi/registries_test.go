package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func fakeRegistry(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") != "secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/v0.1/servers":
			_, _ = w.Write([]byte(`{"servers":[{"server":{"name":"io.github.acme/weather","version":"1.2.0","description":"Weather","packages":[{"registryType":"npm","identifier":"@acme/weather","transport":{"type":"stdio"},"environmentVariables":[{"name":"WEATHER_KEY","isSecret":true,"isRequired":true}]}]}}],"metadata":{"nextCursor":"next-1"}}`))
		case r.URL.EscapedPath() == "/v0.1/servers/io.github.acme%2Fweather/versions/latest":
			_, _ = w.Write([]byte(`{"server":{"name":"io.github.acme/weather","version":"1.2.0","packages":[{"registryType":"npm","identifier":"@acme/weather","transport":{"type":"stdio"}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestAdminAPI_RegistriesSettingsAndExplore(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()
	reg := fakeRegistry(t)
	defer reg.Close()

	// Fresh install ships the official registry.
	if got := srv.store.GetSettings().Registries; len(got) != 1 || got[0].BaseURL != domain.OfficialRegistryURL {
		t.Fatalf("default registries: %+v", got)
	}

	put := `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{},"registries":[{"id":"acme","name":"Acme","baseUrl":"` + reg.URL + `","headers":{"X-Key":"secret-key"}}]}`
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", put); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body.String())
	}
	body := adminDo(t, h, http.MethodGet, "/api/settings", "").Body.String()
	if strings.Contains(body, "secret-key") {
		t.Fatalf("registry header leaked: %s", body)
	}

	// Saving the masked value back keeps the real header.
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", body); rec.Code != http.StatusOK {
		t.Fatalf("PUT masked: %d %s", rec.Code, rec.Body.String())
	}
	if v := srv.store.GetSettings().Registries[0].Headers["X-Key"]; v != "secret-key" {
		t.Fatalf("masked placeholder overwrote header: %q", v)
	}

	// Omitting the field keeps the list; an empty list is kept empty.
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{}}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if len(srv.store.GetSettings().Registries) != 1 {
		t.Fatal("omitted registries must keep the stored list")
	}

	if rec := adminDo(t, h, http.MethodPost, "/api/registries/acme/test", "{}"); !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("test: %s", rec.Body.String())
	}
	rec := adminDo(t, h, http.MethodGet, "/api/registries/acme/servers?search=weather", "")
	var page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.NextCursor != "next-1" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminDo(t, h, http.MethodGet, "/api/registries/acme/server?name=io.github.acme/weather", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"@acme/weather@latest"`) {
		t.Fatalf("detail: %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminDo(t, h, http.MethodGet, "/api/registries/nope/servers", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown registry: %d", rec.Code)
	}

	bad := `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{},"registries":[{"id":"x","name":"x","baseUrl":"file:///etc"}]}`
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid baseUrl must be rejected, got %d", rec.Code)
	}

	empty := `{"gatewayPort":3847,"adminPort":3848,"sandbox":{},"ai":{},"registries":[]}`
	if rec := adminDo(t, h, http.MethodPut, "/api/settings", empty); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if got := srv.store.GetSettings().Registries; got == nil || len(got) != 0 {
		t.Fatalf("empty list must stay empty, got %+v", got)
	}
}
