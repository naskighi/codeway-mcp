package httpguard

import (
	"encoding/json"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// DefaultMaxBodyBytes caps JSON request bodies at 4 MiB to prevent memory exhaustion.
const DefaultMaxBodyBytes = 4 << 20

// Options configures the HTTP security middleware.
type Options struct {
	MaxBodyBytes int64
	AllowRemote  bool
	AllowLANFunc func() bool
	PublicOrigin string
}

// LocalhostOnly wraps next with strict loopback (unless AllowRemote is set), Host (DNS rebinding),
// Origin/Sec-Fetch-Site (CSRF), Content-Type (simple CORS request blocking), and request body size enforcement.
func LocalhostOnly(opts Options, next http.Handler) http.Handler {
	maxBytes := opts.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	pubOrigin := strings.TrimRight(strings.TrimSpace(opts.PublicOrigin), "/")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowLAN := !opts.AllowRemote && opts.AllowLANFunc != nil && opts.AllowLANFunc()
		if !opts.AllowRemote {
			remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				remoteHost = r.RemoteAddr
			}
			if allowLAN {
				if !isLoopbackHost(remoteHost) && !isLANIPHost(remoteHost) {
					writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Only local network connections are allowed")
					return
				}
				if r.Host != "" {
					h := extractHost(r.Host)
					if !isLoopbackHost(h) && !isLANIPHost(h) {
						writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Invalid Host header")
						return
					}
				}
			} else {
				if !isLoopbackHost(remoteHost) {
					writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Only localhost connections are allowed")
					return
				}

				if r.Host != "" && !isLoopbackHost(extractHost(r.Host)) {
					writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Invalid Host header")
					return
				}
			}
		}

		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Cross-origin requests are not allowed")
				return
			}
			if !opts.AllowRemote {
				if allowLAN {
					if !isLoopbackHost(u.Hostname()) && !isLANIPHost(u.Hostname()) {
						writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Cross-origin requests are not allowed")
						return
					}
				} else if !isLoopbackHost(u.Hostname()) {
					writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Cross-origin requests are not allowed")
					return
				}
			}
			sameHost := r.Host != "" && strings.EqualFold(u.Host, r.Host)
			samePublic := pubOrigin != "" && strings.EqualFold(strings.TrimRight(origin, "/"), pubOrigin)
			if !sameHost && !samePublic {
				writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Cross-origin requests are not allowed")
				return
			}
		}

		if fetchSite := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); strings.EqualFold(fetchSite, "cross-site") {
			writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Cross-site requests are not allowed")
			return
		}

		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
			ct := strings.TrimSpace(r.Header.Get("Content-Type"))
			if ct != "" {
				mediaType, _, err := mime.ParseMediaType(ct)
				if err != nil || !strings.EqualFold(mediaType, "application/json") {
					writeJSONError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
					return
				}
			} else if r.ContentLength > 0 {
				// Block body-bearing requests without Content-Type (e.g. CORS simple requests).
				writeJSONError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	return h == "127.0.0.1" || h == "::1" || h == "localhost"
}

func isLANIPHost(host string) bool {
	h := strings.Trim(host, "[]")
	if i := strings.IndexByte(h, '%'); i >= 0 {
		h = h[:i]
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func extractHost(hostPort string) string {
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		return h
	}
	return hostPort
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": msg},
	})
}
