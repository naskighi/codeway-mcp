package adminapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naskighi/codeway-mcp/internal/aiextract"
	"github.com/naskighi/codeway-mcp/internal/codemode"
	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/desktop"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/httpguard"
	"github.com/naskighi/codeway-mcp/internal/i18n"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/registry"
	"github.com/naskighi/codeway-mcp/internal/selfrestart"
	"github.com/naskighi/codeway-mcp/internal/oauth"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
	"github.com/naskighi/codeway-mcp/internal/updater"
	"github.com/naskighi/codeway-mcp/internal/webui"
)

// MaskedSecret is returned instead of plaintext API keys over HTTP.
const MaskedSecret = domain.MaskedSecret

type loginFailEntry struct {
	count       int
	lockedUntil time.Time
}

type bearerCacheEntry struct {
	hashSnapshot string
	expiresAt    time.Time
}

const bearerCacheTTL = 5 * time.Minute

// Server exposes the Admin REST API and SSE streams.
type Server struct {
	store         *config.Store
	sup           *supervisor.Supervisor
	logs          *logstore.Store
	gw            *gateway.Server
	sandbox       *codemode.Sandbox
	startedAt     time.Time
	httpSrv       *http.Server
	onStop        func()
	gatewayPort   int
	adminPort     int
	allowRemote   bool
	publicOrigin  string
	authMu        sync.Mutex
	adminSessions map[string]time.Time
	bearerCache   map[string]bearerCacheEntry
	loginFails    map[string]loginFailEntry
	lanMu         sync.Mutex
	lanEnabled    bool
	lanHTTP       *http.Server
	regOnce       sync.Once
	reg           *registry.Client
	lanIP         string
	lanPort       int
	lanPairToken  string
	lanPairExp    time.Time
	lanSessions   map[string]time.Time
}

// New creates a new Admin API Server.
func New(store *config.Store, sup *supervisor.Supervisor, logs *logstore.Store, gw *gateway.Server, onStop func()) *Server {
	return &Server{
		store:         store,
		sup:           sup,
		logs:          logs,
		gw:            gw,
		sandbox:       codemode.NewSandbox(store, sup, logs),
		startedAt:     time.Now(),
		onStop:        onStop,
		adminSessions: make(map[string]time.Time),
		bearerCache:   make(map[string]bearerCacheEntry),
		loginFails:    make(map[string]loginFailEntry),
		lanSessions:   make(map[string]time.Time),
	}
}

// SetRemoteConfig configures remote exposure, public origin, and mandatory authentication.
func (s *Server) SetRemoteConfig(allowRemote bool, publicOrigin string) {
	s.authMu.Lock()
	s.allowRemote = allowRemote
	s.publicOrigin = publicOrigin
	s.authMu.Unlock()
}

// SetPorts records the actual ports in use (called after Start).
func (s *Server) SetPorts(gatewayPort, adminPort int) {
	s.gatewayPort = gatewayPort
	s.adminPort = adminPort
}

// Handler returns the HTTP handler for testing or embedding.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", webui.Handler())
	mux.HandleFunc("/api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/auth/pair", s.handleAuthPair)
	mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("/api/mobile-access", s.handleMobileAccessStatus)
	mux.HandleFunc("/api/mobile-access/enable", s.handleMobileAccessEnable)
	mux.HandleFunc("/api/mobile-access/disable", s.handleMobileAccessDisable)
	mux.HandleFunc("/api/mobile-access/refresh-token", s.handleMobileAccessRefresh)
	mux.HandleFunc("/api/system/status", s.handleSystemStatus)
	mux.HandleFunc("/api/system/runtimes", s.handleSystemRuntimes)
	mux.HandleFunc("/api/system/restart", s.handleSystemRestart)
	mux.HandleFunc("/api/system/self-restart", s.handleSelfRestart)
	mux.HandleFunc("/api/system/shutdown", s.handleSystemShutdown)
	mux.HandleFunc("/api/system/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/api/system/update/apply", s.handleUpdateApply)

	mux.HandleFunc("/api/servers", s.handleServers)
	mux.HandleFunc("/api/servers/import", s.handleServersImport)
	mux.HandleFunc("/api/servers/extract-url", s.handleServersExtractURL)
	mux.HandleFunc("/api/servers/", s.handleServerByName)

	mux.HandleFunc("/api/profiles", s.handleProfiles)
	mux.HandleFunc("/api/profiles/", s.handleProfileByName)

	mux.HandleFunc("/api/workflows", s.handleWorkflows)
	mux.HandleFunc("/api/workflows/", s.handleWorkflowByName)

	mux.HandleFunc("/api/skills", s.handleSkills)
	mux.HandleFunc("/api/skills/", s.handleSkillByName)

	mux.HandleFunc("/api/connections", s.handleConnections)
	mux.HandleFunc("/api/codemode/search", s.handleCodeModeSearch)
	mux.HandleFunc("/api/codemode/execute", s.handleCodeModeExecute)

	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/logs/stream", s.handleLogStream)
	mux.HandleFunc("/api/logs/", s.handleLogByID)
	mux.HandleFunc("/api/metrics/activity", s.handleActivityMetrics)
	mux.HandleFunc("/api/events", s.handleServerEvents)

	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/secret-providers/", s.handleSecretProviderAction)
	mux.HandleFunc("/api/registries/", s.handleRegistries)
	mux.HandleFunc("/api/i18n", s.handleI18n)
	mux.HandleFunc("/api/config/export", s.handleConfigExport)
	mux.HandleFunc("/api/config/import", s.handleConfigImport)

	s.authMu.Lock()
	opts := httpguard.Options{
		AllowRemote:  s.allowRemote,
		AllowLANFunc: s.isLANEnabled,
		PublicOrigin: s.publicOrigin,
	}
	s.authMu.Unlock()
	return httpguard.LocalhostOnly(opts, s.requireAdminAuth(mux))
}

// Start binds and serves the Admin API on 127.0.0.1:port.
func (s *Server) Start(port int) error {
	return s.StartAt("127.0.0.1", port)
}

// StartAt binds and serves the Admin API on host:port.
func (s *Server) StartAt(host string, port int) error {
	if strings.TrimSpace(host) == "" {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.httpSrv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return nil
}

// Stop shuts down the Admin API server.
func (s *Server) Stop(ctx context.Context) error {
	s.lanMu.Lock()
	lanSrv := s.lanHTTP
	s.lanHTTP = nil
	s.lanEnabled = false
	s.lanMu.Unlock()
	if lanSrv != nil {
		_ = lanSrv.Shutdown(ctx)
	}
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) handleServersExtractURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	var body struct {
		URL     string `json:"url"`
		Name    string `json:"name"`
		Install bool   `json:"install"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	aiCfg := s.store.GetSettings().AI
	resolvedKey, keyErr := s.sup.Secrets().Resolve(r.Context(), aiCfg.APIKey)
	if keyErr != nil {
		writeErr(w, http.StatusBadGateway, "SECRET_RESOLUTION_FAILED", keyErr.Error())
		return
	}
	aiCfg.APIKey = resolvedKey
	cfg, err := aiextract.ExtractServerFromURL(r.Context(), aiCfg, body.URL)
	if err != nil {
		code := "AI_EXTRACT_ERROR"
		if strings.Contains(err.Error(), "AI_NOT_CONFIGURED") {
			code = "AI_NOT_CONFIGURED"
		}
		writeErr(w, http.StatusBadRequest, code, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) != "" {
		cfg.Name = strings.TrimSpace(body.Name)
	}
	if err := domain.ValidateSlug(cfg.Name); err != nil {
		writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if !body.Install {
		writeJSON(w, http.StatusOK, map[string]any{"server": cfg, "installed": false})
		return
	}
	servers := s.store.GetServers()
	for _, existing := range servers {
		if existing.Name == cfg.Name {
			writeErr(w, http.StatusConflict, "CONFLICT", fmt.Sprintf("Server %q already exists", cfg.Name))
			return
		}
	}
	servers = append(servers, cfg)
	if err := s.store.SaveServers(servers); err != nil {
		writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
		return
	}
	s.sup.SyncFromConfig()
	writeJSON(w, http.StatusCreated, map[string]any{"server": cfg, "installed": true})
}

func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"version":     updater.Version,
		"uptimeSec":   int64(time.Since(s.startedAt).Seconds()),
		"instances":   s.sup.GetStatuses(),
		"connections": len(s.gw.GetActiveSessions()),
		"gatewayPort": s.gatewayPort,
		"adminPort":   s.adminPort,
	})
}

func (s *Server) handleSystemRuntimes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	writeJSON(w, http.StatusOK, supervisor.CheckRuntimes(s.store.GetServers()))
}

func (s *Server) handleSystemRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	s.sup.Shutdown()
	s.sup.StartAlwaysOn(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleSelfRestart restarts the whole process so that an installed update takes effect.
// Unlike /api/system/restart (which only restarts MCP server instances) this reloads the binary.
//
// mode "respawn": a detached copy of the executable is started (it waits for the ports to be freed),
// then this process shuts down. mode "exit": this process only exits and its supervisor
// (Docker, systemd) starts the new binary.
func (s *Server) handleSelfRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if s.onStop == nil {
		writeErr(w, http.StatusNotImplemented, "RESTART_UNAVAILABLE", "this process cannot be restarted from the API")
		return
	}
	mode := selfrestart.Mode()
	if mode == selfrestart.ModeRespawn {
		if err := selfrestart.Respawn(s.gatewayPort, s.adminPort); err != nil {
			writeErr(w, http.StatusInternalServerError, "RESTART_FAILED", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": mode})
	go func() {
		time.Sleep(300 * time.Millisecond)
		s.onStop()
	}()
}

func (s *Server) handleSystemShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	if s.onStop != nil {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.onStop()
		}()
	}
}

func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		servers := s.store.GetServers()
		statuses := s.sup.GetStatuses()
		bySrv := make(map[string][]domain.InstanceStatus)
		for _, st := range statuses {
			bySrv[st.ServerName] = append(bySrv[st.ServerName], st)
		}
		type serverWithStatus struct {
			domain.ServerConfig
			InstanceStatuses []domain.InstanceStatus `json:"instanceStatuses"`
		}
		out := make([]serverWithStatus, 0, len(servers))
		for _, srv := range servers {
			out = append(out, serverWithStatus{
				ServerConfig:     domain.MaskServerConfig(srv),
				InstanceStatuses: bySrv[srv.Name],
			})
		}
		writeJSON(w, http.StatusOK, out)

	case http.MethodPost:
		var cfg domain.ServerConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		if err := domain.ValidateSlug(cfg.Name); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		servers := s.store.GetServers()
		for _, existing := range servers {
			if existing.Name == cfg.Name {
				writeErr(w, http.StatusConflict, "CONFLICT", fmt.Sprintf("Server %q already exists", cfg.Name))
				return
			}
		}
		if cfg.SourceURL == "" {
			cfg.SourceURL = config.DetectSourceURL(cfg)
		}
		servers = append(servers, cfg)
		if err := s.store.SaveServers(servers); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		s.sup.SyncFromConfig()
		if cfg.Lifecycle == domain.LifecycleAlwaysOn && !cfg.Disabled {
			go func() {
				_ = s.sup.EnsureOnline(context.Background(), cfg.Name, "default")
			}()
		}
		writeJSON(w, http.StatusCreated, cfg)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or POST required")
	}
}

func (s *Server) handleServersImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	var body struct {
		RawJSON string `json:"rawJson"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	parsed, err := config.ParseFlexibleImport(body.RawJSON, body.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "IMPORT_PARSE_ERROR", err.Error())
		return
	}
	servers := s.store.GetServers()
	existing := make(map[string]bool)
	for _, srv := range servers {
		existing[srv.Name] = true
	}
	type itemRes struct {
		Name  string `json:"name"`
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	var results []itemRes
	for _, srv := range parsed {
		if existing[srv.Name] {
			results = append(results, itemRes{Name: srv.Name, OK: false, Error: "already exists"})
			continue
		}
		servers = append(servers, srv)
		existing[srv.Name] = true
		results = append(results, itemRes{Name: srv.Name, OK: true})
	}
	if err := s.store.SaveServers(servers); err != nil {
		writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
		return
	}
	s.sup.SyncFromConfig()
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleServerByName(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/servers/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server name missing")
		return
	}
	srvName := parts[0]

	// Sub-routes: /api/servers/{name}/instances[/{inst}]
	if len(parts) >= 2 && parts[1] == "instances" {
		s.handleServerInstances(w, r, srvName, parts[2:])
		return
	}

	// Sub-route: /api/servers/{name}/oauth/start
	if len(parts) == 3 && parts[1] == "oauth" && parts[2] == "start" {
		s.handleServerOAuthStart(w, r, srvName)
		return
	}

	// Sub-route: /api/servers/{name}/tools/{tool}/run
	if len(parts) == 4 && parts[1] == "tools" && parts[3] == "run" {
		s.handleServerRunTool(w, r, srvName, parts[2])
		return
	}

	// Sub-routes: /api/servers/{name}/{action}
	if len(parts) == 2 {
		inst := r.URL.Query().Get("instance")
		if inst == "" {
			inst = "default"
		}
		switch parts[1] {
		case "start":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
				return
			}
			if err := s.sup.StartInstance(r.Context(), srvName, inst); err != nil {
				writeErr(w, http.StatusBadRequest, "START_ERROR", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		case "stop":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
				return
			}
			if err := s.sup.StopInstance(srvName, inst); err != nil {
				writeErr(w, http.StatusBadRequest, "STOP_ERROR", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		case "refresh":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
				return
			}
			cat, err := s.sup.RefreshCatalog(r.Context(), srvName, inst)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "REFRESH_ERROR", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, cat)
			return
		case "logs":
			if r.Method != http.MethodGet {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"lines": s.sup.GetInstanceLogs(srvName, inst),
			})
			return
		case "catalog":
			if r.Method != http.MethodGet {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
				return
			}
			if r.URL.Query().Get("refresh") == "1" {
				_, _ = s.sup.RefreshCatalog(r.Context(), srvName, inst)
			}
			cat, ok := s.sup.GetCatalog(srvName, inst)
			if !ok {
				writeJSON(w, http.StatusOK, map[string]any{
					"catalog": domain.ServerCatalog{
						Tools:     []domain.ToolInfo{},
						Resources: []domain.ResourceInfo{},
						Prompts:   []domain.PromptInfo{},
					},
					"signature": "",
				})
				return
			}
			instSummaries := s.buildServerInstanceSummaries(srvName, inst)
			sig := codemode.RenderServerSignature(srvName, cat.Description, instSummaries, cat.Tools)
			writeJSON(w, http.StatusOK, map[string]any{"catalog": cat, "signature": sig})
			return
		case "rename":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
				return
			}
			var body struct {
				NewName string `json:"newName"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
				return
			}
			if err := domain.ValidateSlug(body.NewName); err != nil {
				writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
				return
			}
			servers := s.store.GetServers()
			idx := -1
			for i, srv := range servers {
				if srv.Name == body.NewName && body.NewName != srvName {
					writeErr(w, http.StatusConflict, "CONFLICT", "Target name already exists")
					return
				}
				if srv.Name == srvName {
					idx = i
				}
			}
			if idx == -1 {
				writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server not found")
				return
			}
			servers[idx].Name = body.NewName
			if err := s.store.SaveServers(servers); err != nil {
				writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
				return
			}
			// Cascade rename to profiles
			profiles := s.store.GetProfiles()
			changed := false
			for i, p := range profiles {
				if acc, ok := p.Access[srvName]; ok {
					delete(profiles[i].Access, srvName)
					profiles[i].Access[body.NewName] = acc
					changed = true
				}
			}
			if changed {
				_ = s.store.SaveProfiles(profiles)
			}
			s.sup.SyncFromConfig()
			writeJSON(w, http.StatusOK, domain.MaskServerConfig(servers[idx]))
			return
		}
	}

	switch r.Method {
	case http.MethodGet:
		srv, ok := s.store.GetServer(srvName)
		if !ok {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server not found")
			return
		}
		writeJSON(w, http.StatusOK, domain.MaskServerConfig(srv))

	case http.MethodPut:
		var updated domain.ServerConfig
		if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		servers := s.store.GetServers()
		idx := -1
		for i, srv := range servers {
			if srv.Name == srvName {
				idx = i
				break
			}
		}
		if idx == -1 {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server not found")
			return
		}
		updated.Name = srvName
		updated = domain.MergeMaskedServerSecrets(updated, servers[idx])
		servers[idx] = updated
		if err := s.store.SaveServers(servers); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		s.sup.SyncFromConfig()
		writeJSON(w, http.StatusOK, domain.MaskServerConfig(updated))

	case http.MethodDelete:
		servers := s.store.GetServers()
		var next []domain.ServerConfig
		found := false
		for _, srv := range servers {
			if srv.Name == srvName {
				found = true
				continue
			}
			next = append(next, srv)
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server not found")
			return
		}
		if err := s.store.SaveServers(next); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		profiles := s.store.GetProfiles()
		profChanged := false
		for i, p := range profiles {
			if _, has := p.Access[srvName]; has {
				delete(profiles[i].Access, srvName)
				profChanged = true
			}
		}
		if profChanged {
			_ = s.store.SaveProfiles(profiles)
		}
		s.sup.SyncFromConfig()
		w.WriteHeader(http.StatusNoContent)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Unsupported method")
	}
}

func (s *Server) handleServerInstances(w http.ResponseWriter, r *http.Request, srvName string, tail []string) {
	servers := s.store.GetServers()
	idx := -1
	for i, srv := range servers {
		if srv.Name == srvName {
			idx = i
			break
		}
	}
	if idx == -1 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Server not found")
		return
	}

	if len(tail) == 0 && r.Method == http.MethodPost {
		var inst domain.InstanceConfig
		if err := json.NewDecoder(r.Body).Decode(&inst); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		if err := domain.ValidateSlug(inst.Name); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		for _, existing := range servers[idx].Instances {
			if existing.Name == inst.Name {
				writeErr(w, http.StatusConflict, "CONFLICT", "Instance already exists")
				return
			}
		}
		servers[idx].Instances = append(servers[idx].Instances, inst)
		if err := s.store.SaveServers(servers); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		s.sup.SyncFromConfig()
		writeJSON(w, http.StatusCreated, inst)
		return
	}

	if len(tail) == 1 && r.Method == http.MethodPut {
		instName := tail[0]
		var updated domain.InstanceConfig
		if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		updated.Name = instName
		found := false
		for i, existing := range servers[idx].Instances {
			if existing.Name == instName {
				updated = domain.MergeMaskedInstanceSecrets(updated, existing)
				servers[idx].Instances[i] = updated
				found = true
				break
			}
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Instance not found")
			return
		}
		if err := s.store.SaveServers(servers); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		s.sup.SyncFromConfig()
		writeJSON(w, http.StatusOK, domain.MaskInstanceConfig(updated))
		return
	}

	if len(tail) == 1 && r.Method == http.MethodDelete {
		instName := tail[0]
		var next []domain.InstanceConfig
		found := false
		for _, existing := range servers[idx].Instances {
			if existing.Name == instName {
				found = true
				continue
			}
			next = append(next, existing)
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Instance not found")
			return
		}
		servers[idx].Instances = next
		if err := s.store.SaveServers(servers); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		s.sup.SyncFromConfig()
		w.WriteHeader(http.StatusNoContent)
		return
	}

	writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid instance request")
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, domain.MaskProfiles(s.store.GetProfiles()))

	case http.MethodPost:
		var prof domain.Profile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		if err := domain.ValidateSlug(prof.Name); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		profiles := s.store.GetProfiles()
		for _, existing := range profiles {
			if existing.Name == prof.Name {
				writeErr(w, http.StatusConflict, "CONFLICT", "Profile already exists")
				return
			}
		}
		if prof.Access == nil {
			prof.Access = make(map[string]domain.ProfileServerAccess)
		}
		if prof.SelfManagement == "" {
			prof.SelfManagement = domain.SelfMgmtDisabled
		}
		if err := config.ValidateAllowedProfiles(&prof, profiles); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		profiles = append(profiles, prof)
		if err := s.store.SaveProfiles(profiles); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, domain.MaskProfile(prof))

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or POST required")
	}
}

func (s *Server) handleProfileByName(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/profiles/"), "/")
	if rest == "" {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile name required")
		return
	}
	parts := strings.Split(rest, "/")
	name := parts[0]
	if len(parts) == 2 && parts[1] == "token" {
		s.handleProfileToken(w, r, name)
		return
	}
	if len(parts) == 2 && parts[1] == "clients" {
		s.handleProfileClients(w, r, name)
		return
	}
	if len(parts) == 2 && parts[1] == "connect-client" {
		s.handleProfileConnectClient(w, r, name)
		return
	}
	if len(parts) > 1 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Unknown profile sub-route")
		return
	}

	switch r.Method {
	case http.MethodGet:
		prof, ok := s.store.GetProfile(name)
		if !ok {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
			return
		}
		writeJSON(w, http.StatusOK, domain.MaskProfile(prof))

	case http.MethodPut:
		var updated domain.Profile
		if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		profiles := s.store.GetProfiles()
		idx := -1
		for i, p := range profiles {
			if p.Name == name {
				idx = i
				break
			}
		}
		if idx == -1 {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
			return
		}
		updated.Name = name
		updated.TokenHash = profiles[idx].TokenHash
		if updated.Access == nil {
			updated.Access = profiles[idx].Access
		}
		if updated.SelfManagement == "" {
			updated.SelfManagement = profiles[idx].SelfManagement
		}
		if err := config.ValidateAllowedProfiles(&updated, profiles); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		profiles[idx] = updated
		if err := s.store.SaveProfiles(profiles); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, domain.MaskProfile(updated))

	case http.MethodDelete:
		if s.gw.HasActiveSessionsForProfile(name) {
			writeErr(w, http.StatusConflict, "CONFLICT", fmt.Sprintf("Cannot delete profile %q: active client sessions connected", name))
			return
		}
		profiles := s.store.GetProfiles()
		var next []domain.Profile
		found := false
		for _, p := range profiles {
			if p.Name == name {
				found = true
				continue
			}
			next = append(next, p)
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
			return
		}
		// Remove deleted profile from other profiles' AllowedProfiles
		for i := range next {
			if len(next[i].AllowedProfiles) == 0 {
				continue
			}
			var filtered []string
			for _, ap := range next[i].AllowedProfiles {
				if ap != name {
					filtered = append(filtered, ap)
				}
			}
			next[i].AllowedProfiles = filtered
		}
		if err := s.store.SaveProfiles(next); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Unsupported method")
	}
}

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	writeJSON(w, http.StatusOK, s.gw.GetActiveSessions())
}

func (s *Server) handleCodeModeSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	var body struct {
		Profile string `json:"profile"`
		Query   string `json:"query"`
		Server  string `json:"server"`
		Limit   int    `json:"limit"`
		Detail  string `json:"detail"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	prof, ok := s.store.GetProfile(body.Profile)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Profile %q not found", body.Profile))
		return
	}
	res := codemode.SearchToolsDetailed(s.store, s.sup, prof, body.Query, body.Server, body.Limit, body.Detail)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeModeExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	var body struct {
		Profile   string `json:"profile"`
		Code      string `json:"code"`
		TimeoutMs int    `json:"timeoutMs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	prof, ok := s.store.GetProfile(body.Profile)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Profile %q not found", body.Profile))
		return
	}
	res, err := s.sandbox.Execute(r.Context(), prof, codemode.ExecRequest{
		Code:      body.Code,
		TimeoutMs: body.TimeoutMs,
	})
	if err != nil {
		if res != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":  map[string]string{"code": "EXECUTION_ERROR", "message": err.Error()},
				"result": res,
			})
			return
		}
		writeErr(w, http.StatusBadRequest, "EXECUTION_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	entries, err := s.logs.Query(logstore.QueryFilters{
		Profile: q.Get("profile"),
		Server:  q.Get("server"),
		Type:    q.Get("type"),
		Result:  q.Get("result"),
		From:    q.Get("from"),
		To:      q.Get("to"),
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "LOG_QUERY_ERROR", err.Error())
		return
	}
	if entries == nil {
		entries = []domain.LogEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleActivityMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	metrics, err := s.logs.QueryActivityMetrics(r.URL.Query().Get("range"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "METRICS_QUERY_ERROR", err.Error())
		return
	}
	if metrics.TokenSavings != nil && s.sup != nil {
		maxToolsByServer := make(map[string]int)
		schemaBytesByServer := make(map[string]int64)
		for _, st := range s.sup.GetStatuses() {
			if st.ToolCount > maxToolsByServer[st.ServerName] {
				maxToolsByServer[st.ServerName] = st.ToolCount
			}
			if _, seen := schemaBytesByServer[st.ServerName]; !seen {
				if cat, ok := s.sup.GetCatalog(st.ServerName, st.InstanceName); ok && len(cat.Tools) > 0 {
					if raw, mErr := json.Marshal(cat.Tools); mErr == nil {
						schemaBytesByServer[st.ServerName] = int64(len(raw))
					}
				}
			}
		}
		indexedTools := 0
		for _, count := range maxToolsByServer {
			indexedTools += count
		}
		var totalSchemaBytes int64
		for _, b := range schemaBytesByServer {
			totalSchemaBytes += b
		}
		metrics.TokenSavings.IndexedTools = indexedTools
		if indexedTools > 2 && metrics.TotalOneShot > 0 {
			const gatewayMetaToolsTokens = 360 // search_tools + execute schemas
			var schemaTokensPerTurn int64
			if totalSchemaBytes > 0 {
				schemaTokensPerTurn = (totalSchemaBytes / 4) - gatewayMetaToolsTokens
			} else if indexedTools > 4 {
				const avgTokensPerSchema = 180
				schemaTokensPerTurn = int64(indexedTools-4) * avgTokensPerSchema
			}
			if schemaTokensPerTurn > 0 {
				metrics.TokenSavings.SchemaTokensSaved = schemaTokensPerTurn * int64(metrics.TotalOneShot)
				metrics.TokenSavings.TotalTokensSaved = metrics.TokenSavings.PayloadTokensSaved + metrics.TokenSavings.SchemaTokensSaved
			}
		}
	}
	writeJSON(w, http.StatusOK, metrics)
}

func (s *Server) handleServerOAuthStart(w http.ResponseWriter, r *http.Request, srvName string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	srv, ok := s.store.GetServer(srvName)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Server %q not found", srvName))
		return
	}
	var body struct {
		Instance string `json:"instance"`
		ClientID string `json:"clientId"`
		Scope    string `json:"scope"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	instName := strings.TrimSpace(body.Instance)
	if instName == "" {
		instName = "default"
	}

	targetURL := srv.URL
	var oa *domain.OAuthConfig
	if len(srv.Instances) == 0 || instName == "default" {
		if srv.OAuth != nil {
			cp := *srv.OAuth
			oa = &cp
		}
	} else {
		for _, inst := range srv.Instances {
			if inst.Name == instName {
				if inst.URL != "" {
					targetURL = inst.URL
				}
				if inst.OAuth != nil {
					cp := *inst.OAuth
					oa = &cp
				}
				break
			}
		}
	}
	if targetURL == "" {
		writeErr(w, http.StatusBadRequest, "INVALID_TRANSPORT", "OAuth 2.1 requires a remote HTTP/SSE server URL")
		return
	}
	if oa == nil {
		oa = &domain.OAuthConfig{Enabled: true}
	}
	if body.ClientID != "" {
		oa.ClientID = body.ClientID
	}
	if body.Scope != "" {
		oa.Scope = body.Scope
	}

	authURL, doneCh, err := oauth.StartPKCEFlow(context.Background(), targetURL, oa, func(updated *domain.OAuthConfig) {
		cur, found := s.store.GetServer(srvName)
		if !found {
			return
		}
		if len(cur.Instances) == 0 || instName == "default" {
			cur.OAuth = updated
		} else {
			for i := range cur.Instances {
				if cur.Instances[i].Name == instName {
					cur.Instances[i].OAuth = updated
					break
				}
			}
		}
		_ = s.store.UpsertServer(cur)
		s.sup.SyncFromConfig()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, _ = s.sup.RefreshCatalog(ctx, srvName, instName)
		}()
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, "OAUTH_START_ERROR", err.Error())
		return
	}
	go func() {
		<-doneCh
	}()

	writeJSON(w, http.StatusOK, map[string]any{
		"authUrl":  authURL,
		"server":   srvName,
		"instance": instName,
	})
}

func (s *Server) handleLogByID(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/logs/"), "/")
	if id == "" {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Log ID required")
		return
	}
	entry, err := s.logs.GetByID(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "LOG_ERROR", err.Error())
		return
	}
	if entry == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Log entry not found")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush()
	}

	ch, unsub := s.logs.Subscribe()
	defer unsub()

	for {
		select {
		case <-r.Context().Done():
			return
		case entry, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(entry)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

func (s *Server) handleServerEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush()
	}

	ch, unsub := s.sup.Subscribe()
	defer unsub()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

func maskSettings(cfg domain.AppSettings) domain.AppSettings {
	cfg.AdminPasswordHash = ""
	if cfg.AI.APIKey != "" {
		cfg.AI.HasAPIKey = true
		cfg.AI.APIKey = domain.MaskSecretValue(cfg.AI.APIKey)
	} else {
		cfg.AI.HasAPIKey = false
	}
	cfg.SecretProviders = maskSecretProviders(cfg.SecretProviders)
	cfg.Registries = maskRegistries(cfg.Registries)
	return cfg
}

func (s *Server) buildServerInstanceSummaries(srvName, fallbackInst string) []codemode.InstanceSummary {
	srv, ok := s.store.GetServer(srvName)
	if !ok {
		return []codemode.InstanceSummary{{Name: fallbackInst, State: domain.StateOnline}}
	}
	stateByInst := make(map[string]domain.InstanceState)
	for _, st := range s.sup.GetStatuses() {
		if st.ServerName == srvName {
			stateByInst[st.InstanceName] = st.State
		}
	}
	effs := srv.ResolveInstances(s.store.GetSettings().DefaultIdleMinutes * 60)
	out := make([]codemode.InstanceSummary, 0, len(effs))
	for _, eff := range effs {
		st := stateByInst[eff.InstanceName]
		if st == "" {
			st = domain.StateHibernated
		}
		out = append(out, codemode.InstanceSummary{
			Name:        eff.InstanceName,
			Description: eff.Description,
			State:       st,
		})
	}
	return out
}

func (s *Server) handleServerRunTool(w http.ResponseWriter, r *http.Request, srvName, toolName string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	inst := r.URL.Query().Get("instance")
	if inst == "" {
		inst = "default"
	}
	var body struct {
		Arguments map[string]any `json:"arguments"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	if body.Arguments == nil {
		body.Arguments = map[string]any{}
	}

	timeoutMs := s.store.GetSettings().Sandbox.ToolTimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	reqBytes, _ := json.Marshal(body.Arguments)
	start := time.Now()
	res, err := s.sup.CallTool(ctx, srvName, inst, toolName, body.Arguments)
	dur := time.Since(start).Milliseconds()

	if err != nil {
		if s.logs != nil {
			s.logs.Record(logstore.LogEntry{
				Type:            "tool_call",
				Profile:         "manual-ui",
				Server:          srvName,
				Instance:        inst,
				Tool:            toolName,
				Result:          "error",
				DurationMs:      dur,
				Details:         err.Error(),
				RequestPayload:  string(reqBytes),
				ResponsePayload: fmt.Sprintf(`{"error":%q}`, err.Error()),
			})
		}
		writeErr(w, http.StatusBadRequest, "TOOL_RUN_ERROR", err.Error())
		return
	}

	respBytes, _ := json.Marshal(res)
	resultState := "success"
	if res != nil && res.IsError {
		resultState = "error"
	}
	if s.logs != nil {
		s.logs.Record(logstore.LogEntry{
			Type:            "tool_call",
			Profile:         "manual-ui",
			Server:          srvName,
			Instance:        inst,
			Tool:            toolName,
			Result:          resultState,
			DurationMs:      dur,
			Details:         fmt.Sprintf("Run Tool: %s/%s -> %s", srvName, inst, toolName),
			RequestPayload:  string(reqBytes),
			ResponsePayload: string(respBytes),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"result":     res,
		"durationMs": dur,
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, maskSettings(s.store.GetSettings()))
	case http.MethodPut:
		var cfg domain.AppSettings
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		prev := s.store.GetSettings()
		switch cfg.AI.APIKey {
		case "__CLEAR__":
			cfg.AI.APIKey = ""
		case "", MaskedSecret:
			cfg.AI.APIKey = prev.AI.APIKey
		}
		cfg.AI.HasAPIKey = false
		cfg.AdminPasswordHash = prev.AdminPasswordHash
		restoreMaskedProviderSecrets(cfg.SecretProviders, prev.SecretProviders)
		if err := domain.ValidateSecretProviders(cfg.SecretProviders); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_SECRET_PROVIDER", err.Error())
			return
		}
		restoreRegistrySettings(&cfg, prev)
		if err := domain.ValidateRegistries(cfg.Registries); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_REGISTRY", err.Error())
			return
		}
		// Apply autostart setting to Windows registry
		if cfg.AutoStart != prev.AutoStart {
			_ = desktop.SetAutoStart(cfg.AutoStart)
		}
		if err := s.store.SaveSettings(cfg); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		if cfg.Language != "" {
			i18n.SetActive(s.store.Dir(), cfg.Language)
		}
		s.sup.SyncFromConfig()
		writeJSON(w, http.StatusOK, maskSettings(cfg))
	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or PUT required")
	}
}

func (s *Server) handleI18n(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	if lang == "" {
		lang = s.store.GetSettings().Language
	}
	norm := i18n.Normalize(lang)
	writeJSON(w, http.StatusOK, map[string]any{
		"language":   norm,
		"localesDir": i18n.LocalesDir(s.store.Dir()),
		"available":  i18n.Available(s.store.Dir()),
		"messages":   i18n.Load(s.store.Dir(), norm),
	})
}

func (s *Server) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"servers":   domain.MaskServers(s.store.GetServers()),
			"profiles":  domain.MaskProfiles(s.store.GetProfiles()),
			"workflows": s.store.GetWorkflows(),
			"settings":  maskSettings(s.store.GetSettings()),
		})
	case http.MethodPost:
		var body struct {
			IncludeSecrets bool   `json:"includeSecrets"`
			Password       string `json:"password"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
				writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
				return
			}
		}
		if !body.IncludeSecrets {
			writeJSON(w, http.StatusOK, map[string]any{
				"servers":   domain.MaskServers(s.store.GetServers()),
				"profiles":  domain.MaskProfiles(s.store.GetProfiles()),
				"workflows": s.store.GetWorkflows(),
				"settings":  maskSettings(s.store.GetSettings()),
			})
			return
		}
		if strings.TrimSpace(body.Password) == "" {
			writeErr(w, http.StatusBadRequest, "PASSWORD_REQUIRED", "Informe uma senha para criptografar o backup com segredos.")
			return
		}
		plainBytes, err := json.MarshalIndent(map[string]any{
			"servers":   s.store.GetServers(),
			"profiles":  s.store.GetProfiles(),
			"workflows": s.store.GetWorkflows(),
			"settings":  s.store.GetSettings(),
		}, "", "  ")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "EXPORT_ERROR", err.Error())
			return
		}
		encBytes, err := config.EncryptBackup(plainBytes, body.Password)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "ENCRYPT_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encBytes)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or POST required")
	}
}

func (s *Server) handleConfigImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "READ_ERROR", err.Error())
		return
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	// Support wrapped { "backup": ..., "password": "..." } or direct encrypted envelope
	var password string
	if pwRaw, ok := rawMap["password"]; ok {
		_ = json.Unmarshal(pwRaw, &password)
	}
	if bRaw, ok := rawMap["backup"]; ok {
		rawBody = bRaw
		rawMap = nil
		if err := json.Unmarshal(rawBody, &rawMap); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	if config.IsEncryptedBackup(rawBody) {
		if strings.TrimSpace(password) == "" {
			writeErr(w, http.StatusBadRequest, "PASSWORD_REQUIRED", "Backup criptografado: informe a senha para descriptografar.")
			return
		}
		plainBytes, decErr := config.DecryptBackup(rawBody, password)
		if decErr != nil {
			writeErr(w, http.StatusBadRequest, "DECRYPT_FAILED", decErr.Error())
			return
		}
		rawBody = plainBytes
		rawMap = nil
		if err := json.Unmarshal(rawBody, &rawMap); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}

	srvCount := 0
	profCount := 0
	settingsImported := false

	// 1. Servers: supports "servers" array (backup) OR "mcpServers"/"mcp_servers" map
	if srvRaw, ok := rawMap["servers"]; ok {
		var srvArr []domain.ServerConfig
		if err := json.Unmarshal(srvRaw, &srvArr); err == nil {
			for i, srv := range srvArr {
				if err := domain.ValidateSlug(srv.Name); err != nil {
					writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("server[%d]: %v", i, err))
					return
				}
				for _, inst := range srv.Instances {
					if err := domain.ValidateSlug(inst.Name); err != nil {
						writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("server %q instance: %v", srv.Name, err))
						return
					}
				}
			}
			if err := s.store.SaveServers(srvArr); err != nil {
				writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
				return
			}
			srvCount = len(srvArr)
		} else if parsed, pErr := config.ParseFlexibleImport(string(rawBody), ""); pErr == nil {
			srvCount = s.upsertServers(parsed)
		} else {
			writeErr(w, http.StatusBadRequest, "INVALID_SERVERS", err.Error())
			return
		}
	} else if _, hasMCP := rawMap["mcpServers"]; hasMCP || rawMap["mcp_servers"] != nil {
		parsed, err := config.ParseFlexibleImport(string(rawBody), "")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "IMPORT_PARSE_ERROR", err.Error())
			return
		}
		srvCount = s.upsertServers(parsed)
	}

	// 2. Profiles: supports "profiles" array (backup) OR "profiles" map { "name": { ... } }
	if profRaw, ok := rawMap["profiles"]; ok {
		var profArr []domain.Profile
		if err := json.Unmarshal(profRaw, &profArr); err == nil {
			for i, p := range profArr {
				if err := domain.ValidateSlug(p.Name); err != nil {
					writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("profile[%d]: %v", i, err))
					return
				}
			}
			if err := s.store.SaveProfiles(profArr); err != nil {
				writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
				return
			}
			profCount = len(profArr)
		} else {
			var profMap map[string]domain.Profile
			if err := json.Unmarshal(profRaw, &profMap); err != nil {
				writeErr(w, http.StatusBadRequest, "INVALID_PROFILES", err.Error())
				return
			}
			existing := s.store.GetProfiles()
			byName := make(map[string]int, len(existing))
			for i, p := range existing {
				byName[p.Name] = i
			}
			for k, p := range profMap {
				p.Name = config.SanitizeName(k)
				if p.Name == "" {
					continue
				}
				if p.Access == nil {
					p.Access = make(map[string]domain.ProfileServerAccess)
				}
				if p.SelfManagement == "" {
					p.SelfManagement = domain.SelfMgmtDisabled
				}
				if idx, exists := byName[p.Name]; exists {
					existing[idx] = p
				} else {
					byName[p.Name] = len(existing)
					existing = append(existing, p)
				}
				profCount++
			}
			if err := s.store.SaveProfiles(existing); err != nil {
				writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
				return
			}
		}
	}

	// 2b. Workflows: optional in backup JSON
	if wfRaw, ok := rawMap["workflows"]; ok {
		var wfArr []domain.Workflow
		if err := json.Unmarshal(wfRaw, &wfArr); err == nil {
			existing := s.store.GetWorkflows()
			byName := make(map[string]int, len(existing))
			for i, w := range existing {
				byName[w.Name] = i
			}
			for _, wf := range wfArr {
				if domain.ValidateSlug(wf.Name) != nil || strings.TrimSpace(wf.Code) == "" {
					continue
				}
				if idx, exists := byName[wf.Name]; exists {
					existing[idx] = wf
				} else {
					byName[wf.Name] = len(existing)
					existing = append(existing, wf)
				}
			}
			_ = s.store.SaveWorkflows(existing)
		}
	}

	// 3. Settings: optional in backup JSON; preserve existing AI.APIKey when masked/empty
	if setRaw, ok := rawMap["settings"]; ok {
		var cfg domain.AppSettings
		if err := json.Unmarshal(setRaw, &cfg); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_SETTINGS", err.Error())
			return
		}
		prev := s.store.GetSettings()
		switch cfg.AI.APIKey {
		case "__CLEAR__":
			cfg.AI.APIKey = ""
		case "", MaskedSecret:
			cfg.AI.APIKey = prev.AI.APIKey
		}
		cfg.AI.HasAPIKey = false
		restoreMaskedProviderSecrets(cfg.SecretProviders, prev.SecretProviders)
		if err := domain.ValidateSecretProviders(cfg.SecretProviders); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_SECRET_PROVIDER", err.Error())
			return
		}
		restoreRegistrySettings(&cfg, prev)
		if err := domain.ValidateRegistries(cfg.Registries); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_REGISTRY", err.Error())
			return
		}
		if err := s.store.SaveSettings(cfg); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		settingsImported = true
	}

	if srvCount == 0 && profCount == 0 && !settingsImported && rawMap["servers"] == nil && rawMap["profiles"] == nil {
		writeErr(w, http.StatusBadRequest, "INVALID_BACKUP", "Nenhum servidor, perfil ou configuração reconhecido no JSON (suporta 'mcpServers', 'servers', 'profiles' e 'settings').")
		return
	}

	s.sup.SyncFromConfig()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"serversImported":  srvCount,
		"profilesImported": profCount,
		"settingsImported": settingsImported,
	})
}

func (s *Server) upsertServers(incoming []domain.ServerConfig) int {
	existing := s.store.GetServers()
	byName := make(map[string]int, len(existing))
	for i, srv := range existing {
		byName[srv.Name] = i
	}
	count := 0
	for _, srv := range incoming {
		if idx, exists := byName[srv.Name]; exists {
			existing[idx] = srv
		} else {
			byName[srv.Name] = len(existing)
			existing = append(existing, srv)
		}
		count++
	}
	_ = s.store.SaveServers(existing)
	return count
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}

	info, err := updater.CheckForUpdate(r.Context())
	if err != nil {
		if strings.Contains(err.Error(), "rate limit") {
			writeErr(w, http.StatusTooManyRequests, "RATE_LIMITED", err.Error())
			return
		}
		writeErr(w, http.StatusBadGateway, "UPDATE_CHECK_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}

	var body struct {
		Force bool `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}

	info, err := updater.CheckForUpdate(r.Context())
	if err != nil {
		if strings.Contains(err.Error(), "rate limit") {
			writeErr(w, http.StatusTooManyRequests, "RATE_LIMITED", err.Error())
			return
		}
		writeErr(w, http.StatusBadGateway, "UPDATE_CHECK_ERROR", err.Error())
		return
	}

	if !info.UpdateAvailable && !body.Force {
		writeJSON(w, http.StatusOK, map[string]any{
			"updated":        false,
			"currentVersion": info.CurrentVersion,
			"message":        "Already at latest version",
		})
		return
	}

	if info.DownloadURL == "" {
		writeErr(w, http.StatusNotFound, "NO_BINARY", "No binary available for this platform")
		return
	}

	downloadPath, err := updater.DownloadUpdate(r.Context(), info, nil)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "DOWNLOAD_ERROR", err.Error())
		return
	}

	if err := updater.ApplyUpdate(downloadPath); err != nil {
		writeErr(w, http.StatusInternalServerError, "APPLY_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"updated":        true,
		"previousVersion": info.CurrentVersion,
		"newVersion":     info.LatestVersion,
		"message":        "Update applied. Restart required.",
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": msg},
	})
}

const adminSessionCookieName = "cw_admin_session"
const adminSessionTTL = 24 * time.Hour

func (s *Server) requireAdminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.authMu.Lock()
		remote := s.allowRemote
		s.authMu.Unlock()
		lanActive := s.isLANEnabled() && !isLoopbackRequest(r)
		if !remote && !lanActive {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") ||
			p == "/api/auth/status" ||
			p == "/api/auth/login" ||
			p == "/api/auth/pair" ||
			p == "/api/auth/logout" ||
			p == "/api/i18n" {
			next.ServeHTTP(w, r)
			return
		}
		if !s.isAuthenticated(r) {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	s.authMu.Lock()
	remote := s.allowRemote
	s.authMu.Unlock()
	if !remote {
		if isLoopbackRequest(r) {
			return true
		}
		if !s.isLANEnabled() {
			return false
		}
		if c, err := r.Cookie(adminSessionCookieName); err == nil && c.Value != "" {
			now := time.Now()
			s.lanMu.Lock()
			exp, ok := s.lanSessions[c.Value]
			if ok && now.After(exp) {
				delete(s.lanSessions, c.Value)
				ok = false
			} else if ok {
				s.lanSessions[c.Value] = now.Add(adminSessionTTL)
			}
			s.lanMu.Unlock()
			if ok {
				return true
			}
		}
		return false
	}

	if c, err := r.Cookie(adminSessionCookieName); err == nil && c.Value != "" {
		now := time.Now()
		s.authMu.Lock()
		exp, ok := s.adminSessions[c.Value]
		if ok && now.After(exp) {
			delete(s.adminSessions, c.Value)
			ok = false
		} else if ok {
			s.adminSessions[c.Value] = now.Add(adminSessionTTL)
		}
		s.authMu.Unlock()
		if ok {
			return true
		}
	}

	if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		tok := strings.TrimSpace(auth[7:])
		hash := s.store.GetSettings().AdminPasswordHash
		if hash != "" && tok != "" {
			ip := clientIP(r)
			now := time.Now()
			tokDigest := config.HashToken(tok)

			s.authMu.Lock()
			if fail, ok := s.loginFails[ip]; ok && now.Before(fail.lockedUntil) {
				s.authMu.Unlock()
				return false
			}
			if cached, ok := s.bearerCache[tokDigest]; ok && cached.hashSnapshot == hash && now.Before(cached.expiresAt) {
				s.authMu.Unlock()
				return true
			}
			s.authMu.Unlock()

			if config.VerifyPassword(tok, hash) {
				s.authMu.Lock()
				delete(s.loginFails, ip)
				if len(s.bearerCache) > 256 {
					for k, v := range s.bearerCache {
						if now.After(v.expiresAt) {
							delete(s.bearerCache, k)
						}
					}
				}
				s.bearerCache[tokDigest] = bearerCacheEntry{
					hashSnapshot: hash,
					expiresAt:    now.Add(bearerCacheTTL),
				}
				s.authMu.Unlock()
				return true
			}

			s.authMu.Lock()
			s.recordLoginFailLocked(ip, now)
			s.authMu.Unlock()
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func (s *Server) recordLoginFailLocked(ip string, now time.Time) {
	if len(s.loginFails) > 1024 {
		for k, v := range s.loginFails {
			if !v.lockedUntil.IsZero() && now.After(v.lockedUntil) {
				delete(s.loginFails, k)
			}
		}
	}
	fail := s.loginFails[ip]
	fail.count++
	if fail.count >= 5 {
		fail.lockedUntil = now.Add(30 * time.Second)
		fail.count = 0
	}
	s.loginFails[ip] = fail
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	s.authMu.Lock()
	remote := s.allowRemote
	s.authMu.Unlock()
	authRequired := remote || (s.isLANEnabled() && !isLoopbackRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"authRequired":  authRequired,
		"authenticated": s.isAuthenticated(r),
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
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
	s.authMu.Unlock()

	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	hash := s.store.GetSettings().AdminPasswordHash
	if hash == "" || !config.VerifyPassword(body.Password, hash) {
		s.authMu.Lock()
		fail = s.loginFails[ip]
		fail.count++
		if fail.count >= 5 {
			fail.lockedUntil = now.Add(30 * time.Second)
			fail.count = 0
		}
		s.loginFails[ip] = fail
		s.authMu.Unlock()
		writeErr(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Senha inválida")
		return
	}

	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	sid := base64.RawURLEncoding.EncodeToString(buf)

	s.authMu.Lock()
	delete(s.loginFails, ip)
	s.adminSessions[sid] = now.Add(adminSessionTTL)
	s.authMu.Unlock()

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

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if c, err := r.Cookie(adminSessionCookieName); err == nil && c.Value != "" {
		s.authMu.Lock()
		delete(s.adminSessions, c.Value)
		s.authMu.Unlock()
		s.lanMu.Lock()
		delete(s.lanSessions, c.Value)
		s.lanMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleProfileToken(w http.ResponseWriter, r *http.Request, profileName string) {
	switch r.Method {
	case http.MethodPost:
		plain, hash, err := config.GenerateProfileToken()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "TOKEN_ERROR", err.Error())
			return
		}
		found := false
		if err := s.store.UpdateProfiles(func(profiles []domain.Profile) ([]domain.Profile, error) {
			for i := range profiles {
				if profiles[i].Name == profileName {
					profiles[i].TokenHash = hash
					found = true
					return profiles, nil
				}
			}
			return nil, fmt.Errorf("profile %q not found", profileName)
		}); err != nil {
			if !found {
				writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"profile": profileName,
			"token":   plain,
		})

	case http.MethodDelete:
		found := false
		if err := s.store.UpdateProfiles(func(profiles []domain.Profile) ([]domain.Profile, error) {
			for i := range profiles {
				if profiles[i].Name == profileName {
					profiles[i].TokenHash = ""
					found = true
					return profiles, nil
				}
			}
			return nil, fmt.Errorf("profile %q not found", profileName)
		}); err != nil {
			if !found {
				writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST or DELETE required")
	}
}
