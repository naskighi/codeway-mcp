package httpguard

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalhostOnly(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			if _, err := io.ReadAll(r.Body); err != nil {
				http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})

	h := LocalhostOnly(Options{MaxBodyBytes: 32}, okHandler)

	tests := []struct {
		name        string
		method      string
		remoteAddr  string
		host        string
		origin      string
		fetchSite   string
		contentType string
		body        string
		wantStatus  int
	}{
		{
			name:       "blocks non-loopback remote addr",
			method:     http.MethodGet,
			remoteAddr: "192.168.1.50:54321",
			host:       "127.0.0.1:3848",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "blocks DNS rebinding Host header",
			method:     http.MethodGet,
			remoteAddr: "127.0.0.1:54321",
			host:       "evil.com:3848",
			wantStatus: http.StatusForbidden,
		},
		{
			name:        "blocks external Origin",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			origin:      "https://evil.com",
			contentType: "application/json",
			body:        `{}`,
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "blocks different local port Origin",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			origin:      "http://127.0.0.1:5173",
			contentType: "application/json",
			body:        `{}`,
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "blocks null Origin",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			origin:      "null",
			contentType: "application/json",
			body:        `{}`,
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "blocks Sec-Fetch-Site cross-site",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			fetchSite:   "cross-site",
			contentType: "application/json",
			body:        `{}`,
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "blocks text/plain CORS simple request",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			contentType: "text/plain",
			body:        `{"name":"pwn"}`,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "blocks form-urlencoded CORS simple request",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			contentType: "application/x-www-form-urlencoded",
			body:        `a=1`,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:       "blocks body-bearing POST without Content-Type",
			method:     http.MethodPost,
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:3848",
			body:       `{"a":1}`,
			wantStatus: http.StatusUnsupportedMediaType,
		},
		{
			name:       "allows empty POST without Content-Type (same-origin action)",
			method:     http.MethodPost,
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:3848",
			origin:     "http://127.0.0.1:3848",
			wantStatus: http.StatusOK,
		},
		{
			name:        "allows same-origin application/json with charset",
			method:      http.MethodPost,
			remoteAddr:  "[::1]:54321",
			host:        "localhost:3848",
			origin:      "http://localhost:3848",
			contentType: "application/json; charset=utf-8",
			body:        `{"ok":true}`,
			wantStatus:  http.StatusOK,
		},
		{
			name:        "allows CLI/non-browser client without Origin",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			contentType: "application/json",
			body:        `{"ok":true}`,
			wantStatus:  http.StatusOK,
		},
		{
			name:        "enforces MaxBodyBytes",
			method:      http.MethodPost,
			remoteAddr:  "127.0.0.1:54321",
			host:        "127.0.0.1:3848",
			contentType: "application/json",
			body:        strings.Repeat("a", 64),
			wantStatus:  http.StatusRequestEntityTooLarge,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			req := httptest.NewRequest(tc.method, "http://"+tc.host+"/test", body)
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestAllowLAN(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	lanEnabled := true
	h := LocalhostOnly(Options{
		AllowLANFunc: func() bool { return lanEnabled },
	}, okHandler)

	cases := []struct {
		name       string
		remoteAddr string
		host       string
		origin     string
		wantStatus int
	}{
		{"allows private IPv4 LAN", "192.168.1.50:54321", "192.168.1.10:3848", "http://192.168.1.10:3848", http.StatusOK},
		{"allows 10.x LAN", "10.0.0.5:12345", "10.0.0.2:3848", "", http.StatusOK},
		{"blocks public IP", "8.8.8.8:12345", "192.168.1.10:3848", "", http.StatusForbidden},
		{"blocks DNS rebinding Host", "192.168.1.50:12345", "evil.com:3848", "", http.StatusForbidden},
		{"blocks mismatched Origin", "192.168.1.50:12345", "192.168.1.10:3848", "http://192.168.1.99:3848", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/test", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}

	lanEnabled = false
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:3848/test", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	req.Host = "192.168.1.10:3848"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when LAN disabled, got %d", rec.Code)
	}
}
