package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Options configures external HTTP client SSRF protections.
type Options struct {
	AllowLoopback bool
}

// ValidateExternalURL validates that raw is an http(s) URL not targeting blocked internal hosts/IPs.
func ValidateExternalURL(raw string, opts Options) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("URL inválida %q: informe um endereço http:// ou https://", raw)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL inválida %q: host ausente", raw)
	}
	if !opts.AllowLoopback && strings.EqualFold(host, "localhost") {
		return fmt.Errorf("SSRF_BLOCKED: acesso a %q não é permitido", host)
	}
	if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip, opts) {
		return fmt.Errorf("SSRF_BLOCKED: acesso ao endereço interno %q não é permitido", host)
	}
	return nil
}

// IsBlockedIP reports whether ip is loopback, private, link-local, multicast, or unspecified.
func IsBlockedIP(ip net.IP, opts Options) bool {
	if ip == nil {
		return true
	}
	if opts.AllowLoopback && ip.IsLoopback() {
		return false
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// NewSafeExternalClient returns an *http.Client that blocks SSRF targets at dial time and on redirects,
// and strips sensitive headers on cross-origin redirects.
func NewSafeExternalClient(timeout time.Duration, opts Options) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if IsBlockedIP(ipAddr.IP, opts) {
					return nil, fmt.Errorf("SSRF_BLOCKED: acesso ao IP interno %s (%s) não é permitido", ipAddr.IP.String(), host)
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("muitos redirecionamentos")
			}
			if err := ValidateExternalURL(req.URL.String(), opts); err != nil {
				return err
			}
			if len(via) > 0 {
				prev := via[len(via)-1].URL
				if !strings.EqualFold(prev.Scheme, req.URL.Scheme) || !strings.EqualFold(prev.Host, req.URL.Host) {
					req.Header.Del("Authorization")
					req.Header.Del("Cookie")
					req.Header.Del("X-Api-Key")
				}
			}
			return nil
		},
	}
}
