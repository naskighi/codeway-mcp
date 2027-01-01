package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naskighi/codeway-mcp/internal/codemode"
	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/httpguard"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
	"github.com/naskighi/codeway-mcp/internal/updater"
)

const defaultSessionTTL = 30 * time.Minute

type sessionEntry struct {
	info     domain.SessionInfo
	lastSeen time.Time
}

// Server exposes the Code Mode MCP Gateway over Streamable HTTP.
type Server struct {
	store        *config.Store
	sup          *supervisor.Supervisor
	logs         *logstore.Store
	sandbox      *codemode.Sandbox
	httpSrv      *http.Server
	mu           sync.RWMutex
	sessions     map[string]sessionEntry
	sessionTTL   time.Duration
	stopCh       chan struct{}
	allowRemote  bool
	publicOrigin string
}

// New creates a new Code Mode Gateway Server.
func New(store *config.Store, sup *supervisor.Supervisor, logs *logstore.Store) *Server {
	return &Server{
		store:      store,
		sup:        sup,
		logs:       logs,
		sandbox:    codemode.NewSandbox(store, sup, logs),
		sessions:   make(map[string]sessionEntry),
		sessionTTL: defaultSessionTTL,
		stopCh:     make(chan struct{}),
	}
}

// SetRemoteConfig configures remote exposure and CORS public origin for Cloud mode.
func (s *Server) SetRemoteConfig(allowRemote bool, publicOrigin string) {
	s.mu.Lock()
	s.allowRemote = allowRemote
	s.publicOrigin = publicOrigin
	s.mu.Unlock()
}

// Handler returns the HTTP handler (useful for tests and HTTP server).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/", s.handleMCP)
	s.mu.RLock()
	opts := httpguard.Options{AllowRemote: s.allowRemote, PublicOrigin: s.publicOrigin}
	s.mu.RUnlock()
	return httpguard.LocalhostOnly(opts, mux)
}

// Start binds and serves the Gateway HTTP server on 127.0.0.1:port.
func (s *Server) Start(port int) error {
	return s.StartAt("127.0.0.1", port)
}

// StartAt binds and serves the Gateway HTTP server on host:port.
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
	go s.sessionCleanupLoop()
	return nil
}

// Stop gracefully shuts down the Gateway HTTP server.
func (s *Server) Stop(ctx context.Context) error {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) sessionCleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.pruneExpiredSessions(time.Now().UTC())
		}
	}
}

func (s *Server) pruneExpiredSessions(now time.Time) {
	if s.sessionTTL <= 0 {
		return
	}
	s.mu.Lock()
	for id, sess := range s.sessions {
		if now.Sub(sess.lastSeen) > s.sessionTTL {
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()
}

// GetActiveSessions returns all currently tracked MCP client sessions.
func (s *Server) GetActiveSessions() []domain.SessionInfo {
	now := time.Now().UTC()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.SessionInfo, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if s.sessionTTL > 0 && now.Sub(sess.lastSeen) > s.sessionTTL {
			continue
		}
		out = append(out, sess.info)
	}
	return out
}

// HasActiveSessionsForProfile returns true if any client is currently connected to profileName.
func (s *Server) HasActiveSessionsForProfile(profileName string) bool {
	now := time.Now().UTC()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sess := range s.sessions {
		if s.sessionTTL > 0 && now.Sub(sess.lastSeen) > s.sessionTTL {
			continue
		}
		if sess.info.ProfileName == profileName {
			return true
		}
	}
	return false
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	profileName := strings.TrimPrefix(r.URL.Path, "/mcp/")
	profileName = strings.Trim(profileName, "/")
	if profileName == "" || strings.Contains(profileName, "/") {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "Invalid profile path")
		return
	}

	profile, ok := s.store.GetProfile(profileName)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Profile %q does not exist", profileName))
		return
	}

	s.mu.RLock()
	requireAuth := s.allowRemote
	s.mu.RUnlock()
	if requireAuth {
		tok := extractBearerToken(r.Header.Get("Authorization"))
		if !config.VerifyTokenHash(tok, profile.TokenHash) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Valid Bearer token required")
			return
		}
	}

	switch r.Method {
	case http.MethodDelete:
		sid := r.Header.Get("Mcp-Session-Id")
		if sid == "" {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
			return
		}
		s.mu.Lock()
		_, exists := s.sessions[sid]
		delete(s.sessions, sid)
		s.mu.Unlock()
		if !exists {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
			return
		}
		if s.logs != nil {
			s.logs.Record(logstore.LogEntry{
				Type:     "connection",
				Profile:  profileName,
				Event:    "disconnect",
				ClientID: sid,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))

	case http.MethodGet:
		sid := r.Header.Get("Mcp-Session-Id")
		if sid == "" || !s.touchSession(sid, profileName) {
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "No valid session. Use POST to initialize.")
			return
		}
		// Streamable HTTP SSE channel kept open for server-initiated notifications
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()

	case http.MethodPost:
		var req mcpproto.RPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeRPCError(w, nil, -32700, "Parse error")
			return
		}

		sid := r.Header.Get("Mcp-Session-Id")
		if sid == "" && req.Method == "initialize" {
			sid = uuid.NewString()
			now := time.Now().UTC()
			s.mu.Lock()
			s.sessions[sid] = sessionEntry{
				info: domain.SessionInfo{
					ClientID:    sid,
					ProfileName: profileName,
					ConnectedAt: now,
					RemoteAddr:  r.RemoteAddr,
				},
				lastSeen: now,
			}
			s.mu.Unlock()
			if s.logs != nil {
				s.logs.Record(logstore.LogEntry{
					Type:     "connection",
					Profile:  profileName,
					Event:    "connect",
					ClientID: sid,
				})
			}
		} else if sid != "" {
			if !s.touchSession(sid, profileName) {
				writeJSONError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found or expired")
				return
			}
		}
		if sid != "" {
			w.Header().Set("Mcp-Session-Id", sid)
		}

		// Handle notifications (no ID)
		if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		result, rpcErr := s.dispatchRPC(r.Context(), profile, req)
		if rpcErr != nil {
			writeRPCError(w, req.ID, rpcErr.Code, rpcErr.Message)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
	}
}

func (s *Server) dispatchRPC(ctx context.Context, profile domain.Profile, req mcpproto.RPCRequest) (any, *mcpproto.RPCError) {
	switch req.Method {
	case "initialize":
		instructions := "This MCP gateway operates exclusively in Code Mode. " +
			"1) Call search_tools to discover available servers, instances, resources, prompts, workflows, and compact TypeScript signatures. " +
			"2) Call execute with a TypeScript/JavaScript script that orchestrates multiple tool calls, loops, filters, and transformations in a single inference.\n\n" +
			"Sandbox helpers: mcp.call(server, tool, args?, instance?), mcp.readResource(server, uri, instance?), mcp.getPrompt(server, name, args?, instance?), " +
			"mcp.retry(fn, { attempts?, backoffMs? }), mcp.parallel(items, concurrency, fn), and sleep(ms). " +
			"Per-server shortcuts: await <server>.<tool>(args), <server>.with(\"<instance>\").<tool>(args), <server>.$readResource(uri), and <server>.$getPrompt(name, args?).\n\n" +
			"Reusable Workflows: Saved workflows (when present) appear in search_tools under the `workflows` namespace and are invoked via `await workflows.<name>(args)`."
		if profile.SelfManagement == domain.SelfMgmtAdmin && profile.AllowWorkflowWrite {
			instructions += " You are authorized to create, update, and delete reusable workflows via `codeway_mcp.save_workflow` and `codeway_mcp.delete_workflow` (workflow bodies receive input parameters in the global `args` object)."
		}
		if !s.store.GetSettings().SkillsDisabled && (profile.SelfManagement == domain.SelfMgmtReadOnly || profile.SelfManagement == domain.SelfMgmtAdmin) {
			instructions += " Shared procedural Skills (SKILL.md) can be read via `codeway_mcp.list_skills` / `codeway_mcp.get_skill` or MCP resources `skill://<name>`."
			if profile.SelfManagement == domain.SelfMgmtAdmin && profile.AllowSkillWrite {
				instructions += " You may propose/update Skills via `codeway_mcp.save_skill` (saved as draft for human approval)."
			}
		}
		if len(profile.AllowedProfiles) > 0 {
			var lines []string
			for _, pName := range s.delegableProfileEnum(profile) {
				if pName == profile.Name {
					desc := strings.TrimSpace(profile.Description)
					if desc == "" {
						desc = "default connected profile"
					}
					lines = append(lines, fmt.Sprintf("- %s: %s", pName, desc))
					continue
				}
				if target, ok := s.store.GetProfile(pName); ok {
					desc := strings.TrimSpace(target.Description)
					if desc == "" {
						desc = "delegable profile"
					}
					lines = append(lines, fmt.Sprintf("- %s: %s", pName, desc))
				}
			}
			if len(lines) > 0 {
				instructions += "\n\nDynamic profile routing is enabled on this endpoint. Pass the \"profile\" argument to search_tools and execute based on user context:\n" + strings.Join(lines, "\n")
			}
		}
		return map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "codeway-mcp",
				"version": updater.Version,
			},
			"instructions": instructions,
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		searchProps := map[string]any{
			"query":  map[string]any{"type": "string", "description": "Search keywords or '*' to list all"},
			"server": map[string]any{"type": "string", "description": "Optional server name filter"},
			"limit":  map[string]any{"type": "integer", "description": "Max tools to return (default 30)"},
			"detail": map[string]any{"type": "string", "enum": []string{"signatures", "servers"}, "description": "Use 'servers' to list only available servers/instances without tool signatures, or 'signatures' (default) for TypeScript tool signatures"},
		}
		execProps := map[string]any{
			"code":      map[string]any{"type": "string", "description": "TypeScript or JavaScript async script body. Use return to output final result."},
			"timeoutMs": map[string]any{"type": "integer", "description": "Optional timeout override in milliseconds"},
		}
		execReq := []string{"code"}

		if len(profile.AllowedProfiles) > 0 {
			enum := s.delegableProfileEnum(profile)
			profileProp := map[string]any{
				"type":        "string",
				"enum":        enum,
				"description": "Target profile to use based on task context",
			}
			searchProps["profile"] = profileProp
			execProps["profile"] = profileProp
		}

		return map[string]any{
			"tools": []map[string]any{
				{
					"name":        "search_tools",
					"description": "Search available MCP servers, instances, and tools for this profile. Returns compact TypeScript signatures.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": searchProps,
					},
				},
				{
					"name":        "execute",
					"description": "Execute a TypeScript/JavaScript script in an isolated sandbox to orchestrate MCP tools across authorized servers and instances in one inference.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": execProps,
						"required":   execReq,
					},
				},
			},
		}, nil

	case "tools/call":
		rawBytes, _ := json.Marshal(req.Params)
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(rawBytes, &params); err != nil {
			return nil, &mcpproto.RPCError{Code: -32602, Message: "Invalid tools/call params"}
		}

		switch params.Name {
		case "search_tools":
			start := time.Now()
			reqBytes, _ := json.Marshal(params.Arguments)
			requestedProf, _ := params.Arguments["profile"].(string)
			targetProf, errMsg := s.resolveTargetProfile(profile, requestedProf)
			if errMsg != "" {
				if s.logs != nil {
					s.logs.Record(logstore.LogEntry{
						Type:            "search_tools",
						Profile:         profile.Name,
						Tool:            "search_tools",
						Event:           "access_denied",
						Result:          "error",
						DurationMs:      time.Since(start).Milliseconds(),
						RequestPayload:  string(reqBytes),
						ResponsePayload: errMsg,
					})
				}
				return map[string]any{
					"content": []map[string]any{{"type": "text", "text": errMsg}},
					"isError": true,
				}, nil
			}
			query, _ := params.Arguments["query"].(string)
			srvFilter, _ := params.Arguments["server"].(string)
			detail, _ := params.Arguments["detail"].(string)
			limit := 30
			if l, ok := params.Arguments["limit"].(float64); ok && l > 0 {
				limit = int(l)
			}
			res := codemode.SearchToolsDetailed(s.store, s.sup, targetProf, query, srvFilter, limit, detail)
			if s.logs != nil {
				s.logs.Record(logstore.LogEntry{
					Type:            "search_tools",
					Profile:         targetProf.Name,
					Server:          srvFilter,
					Tool:            "search_tools",
					Event:           fmt.Sprintf("matches=%d servers=%d", res.MatchCount, res.Servers),
					Result:          "success",
					DurationMs:      time.Since(start).Milliseconds(),
					RequestPayload:  string(reqBytes),
					ResponsePayload: res.Signatures,
				})
			}
			return map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": res.Signatures},
				},
			}, nil

		case "execute":
			requestedProf, _ := params.Arguments["profile"].(string)
			targetProf, errMsg := s.resolveTargetProfile(profile, requestedProf)
			if errMsg != "" {
				return map[string]any{
					"content": []map[string]any{{"type": "text", "text": errMsg}},
					"isError": true,
				}, nil
			}
			code, _ := params.Arguments["code"].(string)
			timeoutMs := 0
			if tm, ok := params.Arguments["timeoutMs"].(float64); ok && tm > 0 {
				timeoutMs = int(tm)
			}
			res, err := s.sandbox.Execute(ctx, targetProf, codemode.ExecRequest{
				Code:      code,
				TimeoutMs: timeoutMs,
			})
			if err != nil {
				if res != nil && (len(res.Logs) > 0 || len(res.Traces) > 0) {
					outBytes, _ := json.MarshalIndent(res, "", "  ")
					return map[string]any{
						"content": []map[string]any{{"type": "text", "text": string(outBytes)}},
						"isError": true,
					}, nil
				}
				return map[string]any{
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
					"isError": true,
				}, nil
			}
			outBytes, _ := json.MarshalIndent(res, "", "  ")
			return map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(outBytes)}},
			}, nil

		default:
			return map[string]any{
				"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("Unknown gateway tool %q. Only search_tools and execute are available in Code Mode.", params.Name)}},
				"isError": true,
			}, nil
		}

	case "resources/list":
		return map[string]any{"resources": s.listAuthorizedResources(profile)}, nil

	case "resources/read":
		rawBytes, _ := json.Marshal(req.Params)
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(rawBytes, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return nil, &mcpproto.RPCError{Code: -32602, Message: "Invalid resources/read params: uri required"}
		}
		if strings.HasPrefix(params.URI, "skill://") {
			if s.store.GetSettings().SkillsDisabled {
				return nil, &mcpproto.RPCError{Code: -32602, Message: "Skills feature is disabled globally"}
			}
			skillName := strings.TrimPrefix(params.URI, "skill://")
			sk, ok := s.store.GetSkill(skillName)
			if !ok || !sk.IsActive() || !sk.AllowsProfile(profile.Name) {
				return nil, &mcpproto.RPCError{Code: -32602, Message: fmt.Sprintf("Skill %q not found or not authorized for profile %q", skillName, profile.Name)}
			}
			return map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": "text/markdown",
					"text":     sk.Raw,
				}},
			}, nil
		}
		srv, inst, rawURI, ok := s.resolveAuthorizedResource(profile, params.URI)
		if !ok {
			return nil, &mcpproto.RPCError{Code: -32602, Message: fmt.Sprintf("Resource %q not found or not authorized for profile %q", params.URI, profile.Name)}
		}
		res, err := s.sup.ReadResource(ctx, srv, inst, rawURI)
		if err != nil {
			return nil, &mcpproto.RPCError{Code: -32000, Message: err.Error()}
		}
		return res, nil

	case "prompts/list":
		return map[string]any{"prompts": s.listAuthorizedPrompts(profile)}, nil

	case "prompts/get":
		rawBytes, _ := json.Marshal(req.Params)
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(rawBytes, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return nil, &mcpproto.RPCError{Code: -32602, Message: "Invalid prompts/get params: name required"}
		}
		if strings.HasPrefix(params.Name, "skill/") {
			if s.store.GetSettings().SkillsDisabled {
				return nil, &mcpproto.RPCError{Code: -32602, Message: "Skills feature is disabled globally"}
			}
			skillName := strings.TrimPrefix(params.Name, "skill/")
			sk, ok := s.store.GetSkill(skillName)
			if !ok || !sk.IsActive() || !sk.AllowsProfile(profile.Name) {
				return nil, &mcpproto.RPCError{Code: -32602, Message: fmt.Sprintf("Skill prompt %q not found or not authorized for profile %q", skillName, profile.Name)}
			}
			return map[string]any{
				"description": sk.Description,
				"messages": []map[string]any{{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": sk.Content,
					},
				}},
			}, nil
		}
		srv, inst, promptName, ok := s.resolveAuthorizedPrompt(profile, params.Name)
		if !ok {
			return nil, &mcpproto.RPCError{Code: -32602, Message: fmt.Sprintf("Prompt %q not found or not authorized for profile %q", params.Name, profile.Name)}
		}
		res, err := s.sup.GetPrompt(ctx, srv, inst, promptName, params.Arguments)
		if err != nil {
			return nil, &mcpproto.RPCError{Code: -32000, Message: err.Error()}
		}
		return res, nil

	default:
		return nil, &mcpproto.RPCError{Code: -32601, Message: fmt.Sprintf("Method %q not found", req.Method)}
	}
}

func (s *Server) delegableProfileEnum(connected domain.Profile) []string {
	var out []string
	if len(connected.Access) > 0 || domain.SelfMgmtRank(connected.SelfManagement) > 0 {
		out = append(out, connected.Name)
	}
	callerRank := domain.SelfMgmtRank(connected.SelfManagement)
	for _, pName := range connected.AllowedProfiles {
		if pName == connected.Name {
			continue
		}
		if target, ok := s.store.GetProfile(pName); ok {
			if domain.SelfMgmtRank(target.SelfManagement) <= callerRank {
				out = append(out, pName)
			}
		}
	}
	if len(out) == 0 {
		return []string{connected.Name}
	}
	return out
}

func (s *Server) resolveTargetProfile(connected domain.Profile, requested string) (domain.Profile, string) {
	reqName := strings.TrimSpace(requested)
	if reqName == "" {
		if len(connected.Access) == 0 && domain.SelfMgmtRank(connected.SelfManagement) == 0 && len(connected.AllowedProfiles) > 0 {
			return domain.Profile{}, fmt.Sprintf("PROFILE_REQUIRED: profile %q is a router profile; pass \"profile\" among: %s", connected.Name, strings.Join(s.delegableProfileEnum(connected), ", "))
		}
		return connected, ""
	}
	if reqName == connected.Name {
		return connected, ""
	}
	if !connected.CanDelegateTo(reqName) {
		return domain.Profile{}, fmt.Sprintf("ACCESS_DENIED: profile %q is not authorized to use profile %q", connected.Name, reqName)
	}
	target, ok := s.store.GetProfile(reqName)
	if !ok {
		return domain.Profile{}, fmt.Sprintf("NOT_FOUND: target profile %q does not exist", reqName)
	}
	if domain.SelfMgmtRank(target.SelfManagement) > domain.SelfMgmtRank(connected.SelfManagement) {
		return domain.Profile{}, fmt.Sprintf("PRIVILEGE_ESCALATION: profile %q cannot delegate to higher selfManagement profile %q", connected.Name, reqName)
	}
	return target, ""
}

func (s *Server) touchSession(sid, profileName string) bool {
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, exists := s.sessions[sid]
	if !exists || sess.info.ProfileName != profileName {
		return false
	}
	if s.sessionTTL > 0 && now.Sub(sess.lastSeen) > s.sessionTTL {
		delete(s.sessions, sid)
		return false
	}
	sess.lastSeen = now
	s.sessions[sid] = sess
	return true
}

func extractBearerToken(authHeader string) string {
	const prefix = "Bearer "
	if len(authHeader) > len(prefix) && strings.EqualFold(authHeader[:len(prefix)], prefix) {
		return strings.TrimSpace(authHeader[len(prefix):])
	}
	return ""
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": msg},
	})
}

func writeRPCError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": msg},
	})
}

func (s *Server) listAuthorizedResources(profile domain.Profile) []domain.ResourceInfo {
	defaultIdle := s.store.GetSettings().DefaultIdleMinutes * 60
	var out []domain.ResourceInfo
	seen := make(map[string]bool)

	if !s.store.GetSettings().SkillsDisabled {
		for _, sk := range s.store.GetSkills() {
			if !sk.IsActive() || !sk.AllowsProfile(profile.Name) {
				continue
			}
			out = append(out, domain.ResourceInfo{
				URI:         "skill://" + sk.Name,
				Name:        "[skill] " + sk.Name,
				Description: sk.Description,
				MimeType:    "text/markdown",
			})
		}
	}

	for _, srv := range s.store.GetServers() {
		if srv.Disabled {
			continue
		}
		for _, eff := range srv.ResolveInstances(defaultIdle) {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			cat, ok := s.sup.GetCatalog(srv.Name, eff.InstanceName)
			if !ok {
				continue
			}
			for _, r := range cat.Resources {
				dedupKey := srv.Name + "::" + r.URI
				if seen[dedupKey] {
					continue
				}
				seen[dedupKey] = true
				cp := r
				if cp.Name != "" {
					cp.Name = fmt.Sprintf("[%s] %s", srv.Name, cp.Name)
				} else {
					cp.Name = fmt.Sprintf("[%s] %s", srv.Name, r.URI)
				}
				out = append(out, cp)
			}
		}
	}
	if out == nil {
		return []domain.ResourceInfo{}
	}
	return out
}

func (s *Server) resolveAuthorizedResource(profile domain.Profile, uri string) (string, string, string, bool) {
	defaultIdle := s.store.GetSettings().DefaultIdleMinutes * 60
	for _, srv := range s.store.GetServers() {
		if srv.Disabled {
			continue
		}
		for _, eff := range srv.ResolveInstances(defaultIdle) {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			cat, ok := s.sup.GetCatalog(srv.Name, eff.InstanceName)
			if !ok {
				continue
			}
			for _, r := range cat.Resources {
				if r.URI == uri {
					return srv.Name, eff.InstanceName, r.URI, true
				}
			}
		}
	}
	return "", "", "", false
}

func (s *Server) listAuthorizedPrompts(profile domain.Profile) []domain.PromptInfo {
	defaultIdle := s.store.GetSettings().DefaultIdleMinutes * 60
	var out []domain.PromptInfo
	seen := make(map[string]bool)

	if !s.store.GetSettings().SkillsDisabled {
		for _, sk := range s.store.GetSkills() {
			if !sk.IsActive() || !sk.AllowsProfile(profile.Name) {
				continue
			}
			out = append(out, domain.PromptInfo{
				Name:        "skill/" + sk.Name,
				Description: sk.Description,
			})
		}
	}

	for _, srv := range s.store.GetServers() {
		if srv.Disabled {
			continue
		}
		for _, eff := range srv.ResolveInstances(defaultIdle) {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			cat, ok := s.sup.GetCatalog(srv.Name, eff.InstanceName)
			if !ok {
				continue
			}
			for _, p := range cat.Prompts {
				namespaced := srv.Name + "/" + p.Name
				if seen[namespaced] {
					continue
				}
				seen[namespaced] = true
				cp := p
				cp.Name = namespaced
				out = append(out, cp)
			}
		}
	}
	if out == nil {
		return []domain.PromptInfo{}
	}
	return out
}

func (s *Server) resolveAuthorizedPrompt(profile domain.Profile, name string) (string, string, string, bool) {
	defaultIdle := s.store.GetSettings().DefaultIdleMinutes * 60
	var wantSrv, wantPrompt string
	if idx := strings.Index(name, "/"); idx > 0 {
		wantSrv = name[:idx]
		wantPrompt = name[idx+1:]
	} else {
		wantPrompt = name
	}

	for _, srv := range s.store.GetServers() {
		if srv.Disabled || (wantSrv != "" && srv.Name != wantSrv) {
			continue
		}
		for _, eff := range srv.ResolveInstances(defaultIdle) {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			cat, ok := s.sup.GetCatalog(srv.Name, eff.InstanceName)
			if !ok {
				continue
			}
			for _, p := range cat.Prompts {
				if p.Name == wantPrompt {
					return srv.Name, eff.InstanceName, p.Name, true
				}
			}
		}
	}
	return "", "", "", false
}
