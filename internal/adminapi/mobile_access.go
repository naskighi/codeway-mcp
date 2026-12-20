package adminapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const lanPairTokenTTL = 15 * time.Minute

type mobileAccessStatus struct {
	Enabled        bool     `json:"enabled"`
	AllowRemote    bool     `json:"allowRemote"`
	IP             string   `json:"ip"`
	Port           int      `json:"port"`
	BaseURL        string   `json:"baseUrl"`
	URL            string   `json:"url"`
	PairToken      string   `json:"pairToken,omitempty"`
	PairExpiresAt  string   `json:"pairExpiresAt,omitempty"`
	ActiveSessions int      `json:"activeSessions"`
	AvailableIPs   []string `json:"availableIps"`
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.Trim(host, "[]")
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) isLANEnabled() bool {
	s.lanMu.Lock()
	enabled := s.lanEnabled
	s.lanMu.Unlock()
	return enabled
}

func (s *Server) activeAdminPort() int {
	if s.adminPort > 0 {
		return s.adminPort
	}
	return s.store.GetSettings().AdminPort
}

func detectLANIPs() (string, []string) {
	seen := make(map[string]struct{})
	var ips []string

	addIP := func(ip net.IP) {
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsUnspecified() {
			return
		}
		if !v4.IsPrivate() && !v4.IsLinkLocalUnicast() {
			return
		}
		str := v4.String()
		if _, ok := seen[str]; !ok {
			seen[str] = struct{}{}
			ips = append(ips, str)
		}
	}

	var preferred string
	if conn, err := net.DialTimeout("udp4", "1.1.1.1:80", 200*time.Millisecond); err == nil {
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
			if v4 := addr.IP.To4(); v4 != nil && !v4.IsLoopback() {
				preferred = v4.String()
				addIP(v4)
			}
		}
		_ = conn.Close()
	}

	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				switch v := a.(type) {
				case *net.IPNet:
					addIP(v.IP)
				case *net.IPAddr:
					addIP(v.IP)
				}
			}
		}
	}

	ipRank := func(ip string) int {
		switch {
		case ip == preferred:
			return 0
		case strings.HasPrefix(ip, "192.168."):
			return 1
		case strings.HasPrefix(ip, "10."):
			return 2
		case strings.HasPrefix(ip, "172."):
			return 3
		case strings.HasPrefix(ip, "169.254."):
			return 5
		default:
			return 4
		}
	}

	sort.SliceStable(ips, func(i, j int) bool {
		ri, rj := ipRank(ips[i]), ipRank(ips[j])
		if ri != rj {
			return ri < rj
		}
		return ips[i] < ips[j]
	})

	if preferred == "" && len(ips) > 0 {
		preferred = ips[0]
	}
	return preferred, ips
}

func generatePairToken() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func (s *Server) buildMobileAccessStatusLocked() mobileAccessStatus {
	primaryIP, allIPs := detectLANIPs()

	s.authMu.Lock()
	remote := s.allowRemote
	s.authMu.Unlock()

	now := time.Now()
	for k, exp := range s.lanSessions {
		if now.After(exp) {
			delete(s.lanSessions, k)
		}
	}

	ip := s.lanIP
	if ip == "" {
		ip = primaryIP
	}
	port := s.lanPort
	if port <= 0 {
		port = s.activeAdminPort()
	}

	enabled := s.lanEnabled || remote
	st := mobileAccessStatus{
		Enabled:        enabled,
		AllowRemote:    remote,
		IP:             ip,
		Port:           port,
		ActiveSessions: len(s.lanSessions),
		AvailableIPs:   allIPs,
	}

	if enabled && ip != "" && port > 0 {
		st.BaseURL = fmt.Sprintf("http://%s", net.JoinHostPort(ip, strconv.Itoa(port)))
		if s.lanPairToken != "" && now.Before(s.lanPairExp) {
			st.PairToken = s.lanPairToken
			st.PairExpiresAt = s.lanPairExp.UTC().Format(time.RFC3339)
			st.URL = fmt.Sprintf("%s/?pair=%s", st.BaseURL, s.lanPairToken)
		} else {
			st.URL = st.BaseURL
		}
	}
	return st
}

func (s *Server) handleMobileAccessStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	if !isLoopbackRequest(r) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "Acesso móvel só pode ser gerenciado localmente")
		return
	}
	s.lanMu.Lock()
	st := s.buildMobileAccessStatusLocked()
	s.lanMu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleMobileAccessEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if !isLoopbackRequest(r) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "Acesso móvel só pode ser gerenciado localmente")
		return
	}

	var body struct {
		IP string `json:"ip"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}

	primaryIP, allIPs := detectLANIPs()
	targetIP := strings.TrimSpace(body.IP)
	if targetIP != "" {
		valid := false
		for _, cand := range allIPs {
			if cand == targetIP {
				valid = true
				break
			}
		}
		if !valid {
			writeErr(w, http.StatusBadRequest, "INVALID_IP", "Endereço IP não pertence a uma interface de rede local ativa")
			return
		}
	} else {
		targetIP = primaryIP
	}

	if targetIP == "" {
		writeErr(w, http.StatusServiceUnavailable, "NO_LAN_IP", "Nenhuma interface de rede local (Wi-Fi/Ethernet) encontrada")
		return
	}

	s.authMu.Lock()
	remote := s.allowRemote
	s.authMu.Unlock()

	s.lanMu.Lock()
	defer s.lanMu.Unlock()

	// If remote mode is already listening on 0.0.0.0, just issue a pairing token.
	if remote {
		s.lanIP = targetIP
		s.lanPort = s.activeAdminPort()
		s.lanPairToken = generatePairToken()
		s.lanPairExp = time.Now().Add(lanPairTokenTTL)
		writeJSON(w, http.StatusOK, s.buildMobileAccessStatusLocked())
		return
	}

	// If already enabled on the requested IP, refresh token without restarting listener.
	if s.lanEnabled && s.lanHTTP != nil && s.lanIP == targetIP {
		s.lanPairToken = generatePairToken()
		s.lanPairExp = time.Now().Add(lanPairTokenTTL)
		writeJSON(w, http.StatusOK, s.buildMobileAccessStatusLocked())
		return
	}

	// If switching IP while already enabled, stop the previous listener first.
	if s.lanHTTP != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.lanHTTP.Shutdown(ctx)
		cancel()
		s.lanHTTP = nil
		s.lanEnabled = false
	}

	port := s.activeAdminPort()
	if port <= 0 {
		port = 3848
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(targetIP, strconv.Itoa(port)))
	if err != nil {
		// Fallback to an ephemeral port on the same LAN IP if the admin port is occupied on this address.
		ln, err = net.Listen("tcp", net.JoinHostPort(targetIP, "0"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "LISTEN_ERROR", fmt.Sprintf("Falha ao abrir porta na rede local (%s): %v", targetIP, err))
			return
		}
	}

	actualPort := port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	s.lanEnabled = true
	s.lanHTTP = srv
	s.lanIP = targetIP
	s.lanPort = actualPort
	s.lanPairToken = generatePairToken()
	s.lanPairExp = time.Now().Add(lanPairTokenTTL)

	writeJSON(w, http.StatusOK, s.buildMobileAccessStatusLocked())
}

func (s *Server) handleMobileAccessDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if !isLoopbackRequest(r) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "Acesso móvel só pode ser gerenciado localmente")
		return
	}

	s.lanMu.Lock()
	srv := s.lanHTTP
	s.lanHTTP = nil
	s.lanEnabled = false
	s.lanIP = ""
	s.lanPort = 0
	s.lanPairToken = ""
	s.lanPairExp = time.Time{}
	clear(s.lanSessions)
	st := s.buildMobileAccessStatusLocked()
	s.lanMu.Unlock()

	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}

	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleMobileAccessRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if !isLoopbackRequest(r) {
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "Acesso móvel só pode ser gerenciado localmente")
		return
	}

	s.authMu.Lock()
	remote := s.allowRemote
	s.authMu.Unlock()

	s.lanMu.Lock()
	defer s.lanMu.Unlock()

	if !s.lanEnabled && !remote {
		writeErr(w, http.StatusBadRequest, "NOT_ENABLED", "Ative o acesso móvel primeiro")
		return
	}

	s.lanPairToken = generatePairToken()
	s.lanPairExp = time.Now().Add(lanPairTokenTTL)
	writeJSON(w, http.StatusOK, s.buildMobileAccessStatusLocked())
}

func (s *Server) handleAuthPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	now := time.Now()

	s.authMu.Lock()
	fail := s.loginFails[ip]
	if now.Before(fail.lockedUntil) {
		s.authMu.Unlock()
		writeErr(w, http.StatusTooManyRequests, "RATE_LIMITED", "Muitas tentativas. Aguarde antes de tentar novamente.")
		return
	}
	remote := s.allowRemote
	s.authMu.Unlock()

	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	tok := strings.TrimSpace(body.Token)

	s.lanMu.Lock()
	valid := (s.lanEnabled || remote) &&
		s.lanPairToken != "" &&
		now.Before(s.lanPairExp) &&
		subtle.ConstantTimeCompare([]byte(tok), []byte(s.lanPairToken)) == 1
	if valid {
		// Single-use QR pairing token: consume immediately.
		s.lanPairToken = ""
		s.lanPairExp = time.Time{}
	}
	s.lanMu.Unlock()

	if !valid {
		s.authMu.Lock()
		fail = s.loginFails[ip]
		fail.count++
		if fail.count >= 5 {
			fail.lockedUntil = now.Add(30 * time.Second)
			fail.count = 0
		}
		s.loginFails[ip] = fail
		s.authMu.Unlock()
		writeErr(w, http.StatusUnauthorized, "INVALID_PAIR_TOKEN", "Código de pareamento inválido ou expirado. Gere um novo QR Code no computador.")
		return
	}

	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	sid := base64.RawURLEncoding.EncodeToString(buf)

	s.authMu.Lock()
	delete(s.loginFails, ip)
	if remote {
		s.adminSessions[sid] = now.Add(adminSessionTTL)
	}
	s.authMu.Unlock()

	if !remote {
		s.lanMu.Lock()
		s.lanSessions[sid] = now.Add(adminSessionTTL)
		s.lanMu.Unlock()
	}

	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecure,
		MaxAge:   int(adminSessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
