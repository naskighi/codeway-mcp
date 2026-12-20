package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func newTestAdminServer(t *testing.T) *Server {
	t.Helper()
	tmp := t.TempDir()
	store := config.NewStore(filepath.Join(tmp, "cfg"))
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	logs, err := logstore.Open(filepath.Join(tmp, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })

	sup := supervisor.New(store, logs)
	t.Cleanup(sup.Shutdown)

	gw := gateway.New(store, sup, logs)
	return New(store, sup, logs, gw, nil)
}

func TestAdminAPI_SecurityAndMethodEnforcement(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()

	// 1. Cross-origin POST must be blocked (CSRF protection)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"pwn","command":"calc"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// 2. Simple CORS POST (text/plain) must be blocked
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"pwn","command":"calc"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %d", rec.Code)
	}

	// 3. DNS rebinding Host must be blocked
	req = httptest.NewRequest(http.MethodGet, "http://evil.example:3848/api/system/status", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "evil.example:3848"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid Host, got %d", rec.Code)
	}

	// 4. State-changing server actions must reject GET
	for _, action := range []string{"start", "stop", "refresh", "rename"} {
		req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3848/api/servers/demo/"+action, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		req.Host = "127.0.0.1:3848"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET /api/servers/demo/%s: expected 405, got %d", action, rec.Code)
		}
	}

	// 5. Valid same-origin POST with application/json succeeds
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/servers", strings.NewReader(`{"name":"demo","type":"stdio","command":"echo"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Origin", "http://127.0.0.1:3848")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid POST /api/servers, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAdminAPI_MasksServerSecretsAndPreservesOnPut(t *testing.T) {
	srv := newTestAdminServer(t)
	if err := srv.store.SaveServers([]domain.ServerConfig{
		{
			Name:    "secret-srv",
			Type:    domain.TransportStreamableHTTP,
			URL:     "https://example.com/mcp",
			Env:     map[string]string{"API_KEY": "super-secret-env"},
			Headers: map[string]string{"Authorization": "Bearer super-secret-hdr"},
			OAuth: &domain.OAuthConfig{
				Enabled:      true,
				ClientID:     "client-1",
				ClientSecret: "oauth-secret",
				AccessToken:  "oauth-access",
				RefreshToken: "oauth-refresh",
			},
			Instances: []domain.InstanceConfig{
				{
					Name: "inst1",
					Env:  map[string]string{"INST_KEY": "inst-secret"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	h := srv.Handler()

	// 1. GET /api/servers, GET /api/servers/{name}, GET /api/config/export must not leak secrets
	for _, path := range []string{"/api/servers", "/api/servers/secret-srv", "/api/config/export"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3848"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		req.Host = "127.0.0.1:3848"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", path, rec.Code)
		}
		body := rec.Body.String()
		for _, leak := range []string{"super-secret-env", "super-secret-hdr", "oauth-secret", "oauth-access", "oauth-refresh", "inst-secret"} {
			if strings.Contains(body, leak) {
				t.Fatalf("GET %s leaked secret %q in body: %s", path, leak, body)
			}
		}
		if !strings.Contains(body, MaskedSecret) {
			t.Fatalf("GET %s expected masked placeholder", path)
		}
	}

	// 2. PUT /api/servers/secret-srv with MaskedSecret must preserve original secrets
	putBody, _ := json.Marshal(domain.ServerConfig{
		Type:        domain.TransportStreamableHTTP,
		URL:         "https://example.com/mcp",
		Description: "Edited description",
		Env:         map[string]string{"API_KEY": MaskedSecret},
		Headers:     map[string]string{"Authorization": MaskedSecret},
		OAuth: &domain.OAuthConfig{
			Enabled:      true,
			ClientID:     "client-1",
			ClientSecret: MaskedSecret,
			AccessToken:  MaskedSecret,
			RefreshToken: MaskedSecret,
		},
		Instances: []domain.InstanceConfig{
			{Name: "inst1", Env: map[string]string{"INST_KEY": MaskedSecret}},
		},
	})
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:3848/api/servers/secret-srv", strings.NewReader(string(putBody)))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:3848"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/servers/secret-srv: status %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "super-secret-env") {
		t.Fatalf("PUT response leaked secret")
	}

	stored, ok := srv.store.GetServer("secret-srv")
	if !ok {
		t.Fatal("server missing after PUT")
	}
	if stored.Description != "Edited description" ||
		stored.Env["API_KEY"] != "super-secret-env" ||
		stored.Headers["Authorization"] != "Bearer super-secret-hdr" ||
		stored.OAuth.AccessToken != "oauth-access" ||
		stored.Instances[0].Env["INST_KEY"] != "inst-secret" {
		t.Fatalf("PUT did not preserve secrets properly: %+v", stored)
	}
}

func TestAdminAPI_ConfigImportValidatesSlugsAndRestoresSettings(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()

	// Seed existing AI API key
	s := srv.store.GetSettings()
	s.AI.APIKey = "sk-existing-secret"
	_ = srv.store.SaveSettings(s)

	// 1. Invalid slug in servers array must be rejected
	badReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/import", strings.NewReader(`{
		"servers": [{"name": "bad slug!", "command": "echo"}]
	}`))
	badReq.RemoteAddr = "127.0.0.1:50000"
	badReq.Host = "127.0.0.1:3848"
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid server slug in import, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// 2. Valid import restores servers, profiles, and settings (preserving masked API key)
	goodReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/import", strings.NewReader(`{
		"servers": [{"name": "restored-srv", "command": "echo"}],
		"profiles": [{"name": "restored-prof", "access": {"restored-srv": {"enabled": true}}}],
		"settings": {"gatewayPort": 3847, "adminPort": 3848, "defaultIdleMinutes": 25, "logRetentionDays": 14, "ai": {"baseUrl": "https://api.openai.com/v1", "apiKey": "`+MaskedSecret+`", "model": "gpt-4o"}}
	}`))
	goodReq.RemoteAddr = "127.0.0.1:50000"
	goodReq.Host = "127.0.0.1:3848"
	goodReq.Header.Set("Content-Type", "application/json")
	goodRec := httptest.NewRecorder()
	h.ServeHTTP(goodRec, goodReq)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid config import, got %d: %s", goodRec.Code, goodRec.Body.String())
	}

	gotSettings := srv.store.GetSettings()
	if gotSettings.DefaultIdleMinutes != 25 || gotSettings.AI.Model != "gpt-4o" || gotSettings.AI.APIKey != "sk-existing-secret" {
		t.Fatalf("settings not restored properly: %+v", gotSettings)
	}
}

func TestAdminAPI_EncryptedBackupExportAndImport(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()

	_ = srv.store.SaveServers([]domain.ServerConfig{
		{Name: "enc-srv", Command: "npx", Env: map[string]string{"DB_SECRET": "top-secret-env"}},
	})
	_ = srv.store.SaveProfiles([]domain.Profile{
		{Name: "enc-prof", Access: map[string]domain.ProfileServerAccess{"enc-srv": {Enabled: true}}},
	})
	s := srv.store.GetSettings()
	s.AI.APIKey = "sk-ai-secret"
	_ = srv.store.SaveSettings(s)

	// 1. Export encrypted backup with secrets
	expReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/export", strings.NewReader(`{"includeSecrets":true,"password":"my-backup-pass"}`))
	expReq.RemoteAddr = "127.0.0.1:50000"
	expReq.Host = "127.0.0.1:3848"
	expReq.Header.Set("Content-Type", "application/json")
	expRec := httptest.NewRecorder()
	h.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("POST /api/config/export failed: %d: %s", expRec.Code, expRec.Body.String())
	}
	encJSON := expRec.Body.String()
	if strings.Contains(encJSON, "top-secret-env") || strings.Contains(encJSON, "sk-ai-secret") {
		t.Fatalf("encrypted export leaked plaintext secrets")
	}

	// Wipe current store in a fresh server instance
	srv2 := newTestAdminServer(t)
	h2 := srv2.Handler()

	// 2. Import without password fails with 400
	noPwReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/import", strings.NewReader(encJSON))
	noPwReq.RemoteAddr = "127.0.0.1:50000"
	noPwReq.Host = "127.0.0.1:3848"
	noPwReq.Header.Set("Content-Type", "application/json")
	noPwRec := httptest.NewRecorder()
	h2.ServeHTTP(noPwRec, noPwReq)
	if noPwRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when password missing, got %d", noPwRec.Code)
	}

	// 3. Import with wrong password fails with 400
	badPwReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/import", strings.NewReader(`{"backup":`+encJSON+`,"password":"wrong"}`))
	badPwReq.RemoteAddr = "127.0.0.1:50000"
	badPwReq.Host = "127.0.0.1:3848"
	badPwReq.Header.Set("Content-Type", "application/json")
	badPwRec := httptest.NewRecorder()
	h2.ServeHTTP(badPwRec, badPwReq)
	if badPwRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong password, got %d", badPwRec.Code)
	}

	// 4. Import with right password restores plaintext secrets
	okReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/config/import", strings.NewReader(`{"backup":`+encJSON+`,"password":"my-backup-pass"}`))
	okReq.RemoteAddr = "127.0.0.1:50000"
	okReq.Host = "127.0.0.1:3848"
	okReq.Header.Set("Content-Type", "application/json")
	okRec := httptest.NewRecorder()
	h2.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid encrypted import, got %d: %s", okRec.Code, okRec.Body.String())
	}

	restoredSrv, ok := srv2.store.GetServer("enc-srv")
	if !ok || restoredSrv.Env["DB_SECRET"] != "top-secret-env" {
		t.Fatalf("expected DB_SECRET restored, got %+v", restoredSrv)
	}
	if srv2.store.GetSettings().AI.APIKey != "sk-ai-secret" {
		t.Fatalf("expected AI.APIKey restored, got %q", srv2.store.GetSettings().AI.APIKey)
	}
}

func TestAdminAPI_AllowedProfilesValidationAndCleanup(t *testing.T) {
	srv := newTestAdminServer(t)
	h := srv.Handler()

	_ = srv.store.SaveProfiles([]domain.Profile{
		{Name: "pessoal", Access: map[string]domain.ProfileServerAccess{}, SelfManagement: domain.SelfMgmtDisabled},
		{Name: "admin-prof", Access: map[string]domain.ProfileServerAccess{}, SelfManagement: domain.SelfMgmtAdmin},
	})

	// 1. Privilege escalation (disabled -> admin) must be rejected
	badReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/profiles", strings.NewReader(`{
		"name": "router",
		"selfManagement": "disabled",
		"allowedProfiles": ["admin-prof"]
	}`))
	badReq.RemoteAddr = "127.0.0.1:50000"
	badReq.Host = "127.0.0.1:3848"
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), "PRIVILEGE_ESCALATION") {
		t.Fatalf("expected 400 PRIVILEGE_ESCALATION, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// 2. Valid delegation (disabled -> pessoal) succeeds
	goodReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/profiles", strings.NewReader(`{
		"name": "router",
		"selfManagement": "disabled",
		"allowedProfiles": ["pessoal"]
	}`))
	goodReq.RemoteAddr = "127.0.0.1:50000"
	goodReq.Host = "127.0.0.1:3848"
	goodReq.Header.Set("Content-Type", "application/json")
	goodRec := httptest.NewRecorder()
	h.ServeHTTP(goodRec, goodReq)
	if goodRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid router profile, got %d: %s", goodRec.Code, goodRec.Body.String())
	}

	// 3. Deleting 'pessoal' cleans it from router.AllowedProfiles
	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:3848/api/profiles/pessoal", nil)
	delReq.RemoteAddr = "127.0.0.1:50000"
	delReq.Host = "127.0.0.1:3848"
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d", delRec.Code)
	}
	rProf, ok := srv.store.GetProfile("router")
	if !ok || len(rProf.AllowedProfiles) != 0 {
		t.Fatalf("expected allowedProfiles cleaned after delete, got: %+v", rProf)
	}
}

func TestAdminAPI_RemoteAuthLoginAndProfileTokens(t *testing.T) {
	srv := newTestAdminServer(t)
	hash, err := config.HashPassword("cloud-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	st := srv.store.GetSettings()
	st.AdminPasswordHash = hash
	_ = srv.store.SaveSettings(st)
	_ = srv.store.SaveProfiles([]domain.Profile{
		{Name: "cloud", Access: map[string]domain.ProfileServerAccess{}},
	})

	srv.SetRemoteConfig(true, "https://mcp.example.com")
	h := srv.Handler()

	// 1. /api/auth/status is public and reports authRequired=true, authenticated=false
	stReq := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/auth/status", nil)
	stReq.RemoteAddr = "203.0.113.10:50000"
	stReq.Host = "mcp.example.com"
	stRec := httptest.NewRecorder()
	h.ServeHTTP(stRec, stReq)
	if stRec.Code != http.StatusOK || !strings.Contains(stRec.Body.String(), `"authRequired":true`) {
		t.Fatalf("unexpected auth/status response: %d %s", stRec.Code, stRec.Body.String())
	}

	// 2. Unauthenticated /api/servers returns 401
	unauthReq := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/servers", nil)
	unauthReq.RemoteAddr = "203.0.113.10:50000"
	unauthReq.Host = "mcp.example.com"
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/servers, got %d", unauthRec.Code)
	}

	// 3. Login with valid password sets session cookie
	loginReq := httptest.NewRequest(http.MethodPost, "https://mcp.example.com/api/auth/login", strings.NewReader(`{"password":"cloud-pass-123"}`))
	loginReq.RemoteAddr = "203.0.113.10:50000"
	loginReq.Host = "mcp.example.com"
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie on login")
	}

	// 4. Generate profile token using session cookie
	tokReq := httptest.NewRequest(http.MethodPost, "https://mcp.example.com/api/profiles/cloud/token", nil)
	tokReq.RemoteAddr = "203.0.113.10:50000"
	tokReq.Host = "mcp.example.com"
	tokReq.AddCookie(cookies[0])
	tokRec := httptest.NewRecorder()
	h.ServeHTTP(tokRec, tokReq)
	if tokRec.Code != http.StatusOK || !strings.Contains(tokRec.Body.String(), `"cw_`) {
		t.Fatalf("expected generated cw_ token, got %d: %s", tokRec.Code, tokRec.Body.String())
	}

	// 5. GET /api/profiles masks tokenHash and exposes hasToken=true
	profReq := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/profiles", nil)
	profReq.RemoteAddr = "203.0.113.10:50000"
	profReq.Host = "mcp.example.com"
	profReq.AddCookie(cookies[0])
	profRec := httptest.NewRecorder()
	h.ServeHTTP(profRec, profReq)
	if profRec.Code != http.StatusOK || strings.Contains(profRec.Body.String(), "tokenHash") || !strings.Contains(profRec.Body.String(), `"hasToken":true`) {
		t.Fatalf("expected masked tokenHash and hasToken=true, got %d: %s", profRec.Code, profRec.Body.String())
	}

	// 6. Bearer auth caches valid token (fast path) and rate-limits repeated invalid Bearer attempts
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/servers", nil)
		req.RemoteAddr = "203.0.113.10:50000"
		req.Host = "mcp.example.com"
		req.Header.Set("Authorization", "Bearer cloud-pass-123")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on Bearer auth (iter %d), got %d", i, rec.Code)
		}
	}

	for i := 0; i < 6; i++ {
		req := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/servers", nil)
		req.RemoteAddr = "198.51.100.77:40000"
		req.Host = "mcp.example.com"
		req.Header.Set("Authorization", "Bearer wrong-pass")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on wrong Bearer, got %d", rec.Code)
		}
	}
	// Even with the right password, the locked-out IP must be rejected without running PBKDF2
	lockedReq := httptest.NewRequest(http.MethodGet, "https://mcp.example.com/api/servers", nil)
	lockedReq.RemoteAddr = "198.51.100.77:40000"
	lockedReq.Host = "mcp.example.com"
	lockedReq.Header.Set("Authorization", "Bearer cloud-pass-123")
	lockedRec := httptest.NewRecorder()
	h.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected locked-out IP to be rejected with 401, got %d", lockedRec.Code)
	}
}
