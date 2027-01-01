package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/oauth"
	"github.com/naskighi/codeway-mcp/internal/secrets"
)

const (
	maxConsecutiveFailures = 5
	maxConcurrentStarts    = 6
	healthCheckInterval    = 30 * time.Second
	idleSweepInterval      = 30 * time.Second
	stableUptimeReset      = 60 * time.Second
)

// ServerEvent is emitted on state or catalog transitions for real-time UI/SSE.
type ServerEvent struct {
	Server    string `json:"server"`
	Instance  string `json:"instance"`
	Event     string `json:"event"`
	Timestamp string `json:"timestamp"`
}

type managedInstance struct {
	cfg                 domain.EffectiveInstance
	status              domain.InstanceStatus
	cmd                 *exec.Cmd
	procHandle          *processHandle
	client              *mcpproto.Client
	catalog             *domain.ServerCatalog
	stderrLines         []string
	startedAt           *time.Time
	lastUsedAt          *time.Time
	consecutiveFailures int
	inFlight            atomic.Int32
	stopping            bool
	startMu             sync.Mutex // serializes ensureStarted and stopManagedWithState without blocking GetStatuses
	oauthMu             sync.Mutex // serializes OAuth token refresh for this instance
	mu                  sync.Mutex // protects status, cfg, client, cmd, catalog fields
}

// Supervisor manages lifecycle, lazy start, hibernation, health checks, backoff and MCP calls across all server instances.
type Supervisor struct {
	store     *config.Store
	logs      *logstore.Store
	mu        sync.RWMutex
	instances map[string]*managedInstance // key: "server/instance"
	subsMu    sync.RWMutex
	subs      map[string]chan ServerEvent
	stopCh    chan struct{}
	startSem  chan struct{}
	secrets   *secrets.Manager
}

// New creates a Supervisor bound to ConfigStore and LogStore.
func New(store *config.Store, logs *logstore.Store) *Supervisor {
	return &Supervisor{
		store:     store,
		logs:      logs,
		instances: make(map[string]*managedInstance),
		subs:      make(map[string]chan ServerEvent),
		stopCh:    make(chan struct{}),
		startSem:  make(chan struct{}, maxConcurrentStarts),
		secrets: secrets.NewManager(func() map[string]domain.SecretProviderConfig {
			return store.GetSettings().SecretProviders
		}),
	}
}

func instKey(serverName, instanceName string) string {
	if instanceName == "" {
		instanceName = "default"
	}
	return serverName + "/" + instanceName
}

// SyncFromConfig reconciles managed instances with current servers.json.
func (s *Supervisor) SyncFromConfig() {
	settings := s.store.GetSettings()
	defaultIdleSec := settings.DefaultIdleMinutes * 60
	servers := s.store.GetServers()

	desired := make(map[string]domain.EffectiveInstance)
	for _, srv := range servers {
		for _, eff := range srv.ResolveInstances(defaultIdleSec) {
			desired[instKey(eff.ServerName, eff.InstanceName)] = eff
		}
	}

	s.mu.Lock()
	// Remove or stop removed instances
	for k, mi := range s.instances {
		if _, ok := desired[k]; !ok {
			delete(s.instances, k)
			go s.stopManaged(mi)
		}
	}
	// Add or update desired instances
	for k, eff := range desired {
		if mi, exists := s.instances[k]; exists {
			mi.mu.Lock()
			prevCfg := mi.cfg
			mi.cfg = eff
			isActive := mi.status.State == domain.StateOnline || mi.status.State == domain.StateStarting
			cfgChanged := runtimeConfigChanged(prevCfg, eff)
			mi.mu.Unlock()
			if eff.Disabled && isActive {
				go s.stopManaged(mi)
			} else if cfgChanged && isActive {
				if eff.Lifecycle == domain.LifecycleAlwaysOn {
					go func(m *managedInstance) {
						s.stopManaged(m)
						_ = s.ensureStarted(context.Background(), m)
					}(mi)
				} else {
					go s.stopManagedWithState(mi, domain.StateHibernated)
				}
			}
		} else {
			initialState := domain.StateHibernated
			if eff.Disabled {
				initialState = domain.StateOffline
			}
			var cachedCat *domain.ServerCatalog
			toolCount := 0
			if cat, ok := s.store.GetCatalog(eff.ServerName, eff.InstanceName); ok {
				cp := cat
				cachedCat = &cp
				toolCount = len(cat.Tools)
			}
			s.instances[k] = &managedInstance{
				cfg:     eff,
				catalog: cachedCat,
				status: domain.InstanceStatus{
					ServerName:   eff.ServerName,
					InstanceName: eff.InstanceName,
					State:        initialState,
					ToolCount:    toolCount,
				},
			}
		}
	}
	s.mu.Unlock()
}

// StartAlwaysOn starts all enabled always-on instances in the background and starts health/idle loops.
func (s *Supervisor) StartAlwaysOn(ctx context.Context) {
	s.SyncFromConfig()

	s.mu.RLock()
	var toStart []*managedInstance
	for _, mi := range s.instances {
		if !mi.cfg.Disabled && mi.cfg.Lifecycle == domain.LifecycleAlwaysOn {
			toStart = append(toStart, mi)
		}
	}
	s.mu.RUnlock()

	for _, mi := range toStart {
		go func(m *managedInstance) {
			_ = s.ensureStarted(ctx, m)
		}(mi)
	}

	go s.maintenanceLoop()
}

func (s *Supervisor) maintenanceLoop() {
	hcTicker := time.NewTicker(healthCheckInterval)
	idleTicker := time.NewTicker(idleSweepInterval)
	defer hcTicker.Stop()
	defer idleTicker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-hcTicker.C:
			s.runHealthChecks()
		case <-idleTicker.C:
			s.sweepIdleInstances()
		}
	}
}

func (s *Supervisor) runHealthChecks() {
	s.mu.RLock()
	list := make([]*managedInstance, 0, len(s.instances))
	for _, mi := range s.instances {
		list = append(list, mi)
	}
	s.mu.RUnlock()

	for _, mi := range list {
		mi.mu.Lock()
		if mi.status.State == domain.StateOnline {
			if mi.cfg.Transport == domain.TransportStdio && mi.status.PID > 0 && !isProcessAlive(mi.status.PID) {
				srv, inst := mi.cfg.ServerName, mi.cfg.InstanceName
				mi.mu.Unlock()
				s.handleCrash(mi, "Health check failed: process not running")
				s.emit(srv, inst, "crashed")
				continue
			}
			if mi.client != nil && mi.client.IsClosed() {
				srv, inst := mi.cfg.ServerName, mi.cfg.InstanceName
				mi.mu.Unlock()
				s.handleCrash(mi, "Remote transport disconnected")
				s.emit(srv, inst, "crashed")
				continue
			}
			if mi.startedAt != nil && time.Since(*mi.startedAt) >= stableUptimeReset {
				mi.consecutiveFailures = 0
				mi.status.RestartCount = 0
			}
		}
		mi.mu.Unlock()
	}
}

func (s *Supervisor) sweepIdleInstances() {
	s.mu.RLock()
	list := make([]*managedInstance, 0, len(s.instances))
	for _, mi := range s.instances {
		list = append(list, mi)
	}
	s.mu.RUnlock()

	for _, mi := range list {
		if mi.inFlight.Load() > 0 {
			continue
		}
		mi.mu.Lock()
		shouldHibernate := mi.status.State == domain.StateOnline &&
			mi.cfg.Lifecycle == domain.LifecycleLazy &&
			mi.inFlight.Load() == 0 &&
			mi.lastUsedAt != nil &&
			time.Since(*mi.lastUsedAt) >= time.Duration(mi.cfg.IdleTimeoutSec)*time.Second
		srvName, instName := mi.cfg.ServerName, mi.cfg.InstanceName
		mi.mu.Unlock()

		if shouldHibernate {
			s.stopManagedWithState(mi, domain.StateHibernated)
			s.emit(srvName, instName, "hibernated")
			if s.logs != nil {
				s.logs.Record(logstore.LogEntry{
					Type:     "process",
					Server:   srvName,
					Instance: instName,
					Event:    "hibernated",
					Details:  "Idle timeout reached",
				})
			}
		}
	}
}

// EnsureOnline wakes up a lazy/offline instance if enabled, performs handshake and populates catalog.
func (s *Supervisor) EnsureOnline(ctx context.Context, serverName, instanceName string) error {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	return s.ensureStarted(ctx, mi)
}

// StartInstance explicitly starts (or restarts) an instance.
func (s *Supervisor) StartInstance(ctx context.Context, serverName, instanceName string) error {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	s.stopManaged(mi)
	return s.ensureStarted(ctx, mi)
}

// StopInstance stops a running instance.
func (s *Supervisor) StopInstance(serverName, instanceName string) error {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	mi.mu.Lock()
	targetState := domain.StateOffline
	if mi.cfg.Lifecycle == domain.LifecycleLazy && !mi.cfg.Disabled {
		targetState = domain.StateHibernated
	}
	mi.mu.Unlock()
	s.stopManagedWithState(mi, targetState)
	s.emit(serverName, instanceName, "stopped")
	return nil
}

// CallTool wakes the instance if needed and invokes an MCP tool.
func (s *Supervisor) CallTool(ctx context.Context, serverName, instanceName, toolName string, args map[string]any) (*mcpproto.ToolCallResult, error) {
	return withClientRetry(s, ctx, serverName, instanceName, func(client *mcpproto.Client) (*mcpproto.ToolCallResult, error) {
		return client.CallTool(ctx, toolName, args)
	})
}

// ReadResource wakes the instance if needed and reads an MCP resource.
func (s *Supervisor) ReadResource(ctx context.Context, serverName, instanceName, uri string) (*mcpproto.ReadResourceResult, error) {
	return withClientRetry(s, ctx, serverName, instanceName, func(client *mcpproto.Client) (*mcpproto.ReadResourceResult, error) {
		return client.ReadResource(ctx, uri)
	})
}

// GetPrompt wakes the instance if needed and fetches an MCP prompt.
func (s *Supervisor) GetPrompt(ctx context.Context, serverName, instanceName, promptName string, args map[string]string) (*mcpproto.GetPromptResult, error) {
	return withClientRetry(s, ctx, serverName, instanceName, func(client *mcpproto.Client) (*mcpproto.GetPromptResult, error) {
		return client.GetPrompt(ctx, promptName, args)
	})
}

func withClientRetry[T any](s *Supervisor, ctx context.Context, serverName, instanceName string, fn func(*mcpproto.Client) (T, error)) (T, error) {
	var zero T
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return zero, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	mi.inFlight.Add(1)
	defer mi.inFlight.Add(-1)

	for attempt := 0; attempt < 2; attempt++ {
		if err := s.ensureStarted(ctx, mi); err != nil {
			return zero, err
		}
		mi.mu.Lock()
		client := mi.client
		now := time.Now()
		mi.lastUsedAt = &now
		mi.status.LastUsedAt = &now
		mi.mu.Unlock()

		if client == nil {
			return zero, fmt.Errorf("instance %s/%s has no active MCP client", serverName, instanceName)
		}

		res, err := fn(client)

		mi.mu.Lock()
		endNow := time.Now()
		mi.lastUsedAt = &endNow
		mi.status.LastUsedAt = &endNow
		mi.mu.Unlock()

		if err == nil {
			return res, nil
		}
		if attempt == 0 && ctx.Err() == nil && isReconnectableError(err, client) {
			s.invalidateClient(mi, client)
			continue
		}
		return zero, err
	}
	return zero, fmt.Errorf("instance %s/%s call failed", serverName, instanceName)
}

func (s *Supervisor) invalidateClient(mi *managedInstance, failedClient *mcpproto.Client) {
	mi.mu.Lock()
	if mi.client == failedClient {
		_ = mi.client.Close()
		mi.client = nil
		if mi.cmd != nil {
			terminateProcessGroup(mi.cmd, mi.procHandle)
			mi.cmd = nil
			mi.procHandle = nil
		}
		mi.startedAt = nil
		mi.status.PID = 0
		mi.status.State = domain.StateOffline
	}
	mi.mu.Unlock()
}

func isReconnectableError(err error, client *mcpproto.Client) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, mcpproto.ErrSessionExpired) || errors.Is(err, mcpproto.ErrUnauthorized) {
		return true
	}
	if client != nil && client.IsClosed() {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "transport closed") ||
		strings.Contains(msg, "EOF") ||
		strings.Contains(msg, "broken pipe")
}

// RefreshCatalog connects/wakes the instance and refreshes its tool/resource/prompt catalog atomically.
func (s *Supervisor) RefreshCatalog(ctx context.Context, serverName, instanceName string) (*domain.ServerCatalog, error) {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return nil, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	mi.inFlight.Add(1)
	defer mi.inFlight.Add(-1)
	if err := s.ensureStarted(ctx, mi); err != nil {
		return nil, err
	}
	mi.mu.Lock()
	client := mi.client
	mi.mu.Unlock()

	tools, err := client.ListTools(ctx)
	if err != nil {
		return nil, err // preserves existing catalog on failure
	}
	resources, _ := client.ListResources(ctx)
	prompts, _ := client.ListPrompts(ctx)

	cat := domain.ServerCatalog{
		Tools:     tools,
		Resources: resources,
		Prompts:   prompts,
		UpdatedAt: time.Now().UTC(),
	}
	mi.mu.Lock()
	if mi.catalog != nil {
		cat.ServerName = mi.catalog.ServerName
		cat.Version = mi.catalog.Version
		cat.Description = mi.catalog.Description
	}
	mi.catalog = &cat
	mi.status.ToolCount = len(tools)
	mi.mu.Unlock()
	_ = s.store.SaveCatalog(serverName, instanceName, cat)
	s.emit(serverName, instanceName, "catalog_updated")
	return &cat, nil
}

// GetCatalog returns the cached or live catalog for an instance.
func (s *Supervisor) GetCatalog(serverName, instanceName string) (domain.ServerCatalog, bool) {
	if mi, ok := s.getManaged(serverName, instanceName); ok {
		mi.mu.Lock()
		cat := mi.catalog
		mi.mu.Unlock()
		if cat != nil {
			return *cat, true
		}
	}
	return s.store.GetCatalog(serverName, instanceName)
}

// GetInstanceLogs returns the buffered stderr lines for a managed instance.
func (s *Supervisor) GetInstanceLogs(serverName, instanceName string) []string {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return []string{}
	}
	mi.mu.Lock()
	defer mi.mu.Unlock()
	if len(mi.stderrLines) == 0 {
		return []string{}
	}
	out := make([]string, len(mi.stderrLines))
	copy(out, mi.stderrLines)
	return out
}

// GetStatuses returns runtime status for all managed instances.
func (s *Supervisor) GetStatuses() []domain.InstanceStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.InstanceStatus, 0, len(s.instances))
	for _, mi := range s.instances {
		mi.mu.Lock()
		st := mi.status
		if mi.startedAt != nil && st.State == domain.StateOnline {
			st.UptimeMs = time.Since(*mi.startedAt).Milliseconds()
		}
		mi.mu.Unlock()
		out = append(out, st)
	}
	return out
}

// Subscribe returns a channel of real-time server/instance lifecycle events.
func (s *Supervisor) Subscribe() (<-chan ServerEvent, func()) {
	id := fmt.Sprintf("sub-%d", time.Now().UnixNano())
	ch := make(chan ServerEvent, 64)
	s.subsMu.Lock()
	s.subs[id] = ch
	s.subsMu.Unlock()
	return ch, func() {
		s.subsMu.Lock()
		if c, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(c)
		}
		s.subsMu.Unlock()
	}
}

// Shutdown gracefully stops all running instances and background loops.
func (s *Supervisor) Shutdown() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}

	s.mu.RLock()
	list := make([]*managedInstance, 0, len(s.instances))
	for _, mi := range s.instances {
		list = append(list, mi)
	}
	s.mu.RUnlock()

	var wg sync.WaitGroup
	for _, mi := range list {
		wg.Add(1)
		go func(m *managedInstance) {
			defer wg.Done()
			s.stopManaged(m)
		}(mi)
	}
	wg.Wait()
}

func (s *Supervisor) getManaged(serverName, instanceName string) (*managedInstance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mi, ok := s.instances[instKey(serverName, instanceName)]
	return mi, ok
}

func (s *Supervisor) ensureStarted(ctx context.Context, mi *managedInstance) error {
	mi.startMu.Lock()
	defer mi.startMu.Unlock()

	mi.mu.Lock()
	if mi.cfg.Disabled {
		cfg := mi.cfg
		mi.mu.Unlock()
		return fmt.Errorf("instance %s/%s is disabled", cfg.ServerName, cfg.InstanceName)
	}
	if mi.status.State == domain.StateOnline && mi.client != nil && !mi.client.IsClosed() {
		mi.mu.Unlock()
		return nil
	}
	if mi.client != nil && mi.client.IsClosed() {
		_ = mi.client.Close()
		mi.client = nil
	}
	mi.mu.Unlock()

	if s.startSem != nil {
		select {
		case s.startSem <- struct{}{}:
			defer func() { <-s.startSem }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	mi.mu.Lock()
	// Re-check after waiting on semaphore in case state changed while queued.
	if mi.cfg.Disabled {
		cfg := mi.cfg
		mi.mu.Unlock()
		return fmt.Errorf("instance %s/%s is disabled", cfg.ServerName, cfg.InstanceName)
	}
	if mi.status.State == domain.StateOnline && mi.client != nil && !mi.client.IsClosed() {
		mi.mu.Unlock()
		return nil
	}
	mi.stopping = false
	mi.stderrLines = nil
	mi.status.State = domain.StateStarting
	mi.status.LastError = ""
	mi.status.MissingRuntime = ""
	cfg := mi.cfg
	mi.mu.Unlock()

	var client *mcpproto.Client
	var startedCmd *exec.Cmd
	var startedProcHandle *processHandle

	if cfg.Transport == domain.TransportSSE || cfg.Transport == domain.TransportStreamableHTTP {
		resolvedEnv := resolveEnvMap(cfg.Env)
		headers := make(map[string]string, len(cfg.Headers)+1)
		for k, v := range cfg.Headers {
			hv, vErr := s.vaultString(ctx, expandBracedEnv(v, resolvedEnv))
			if vErr != nil {
				return s.failStart(mi, vErr)
			}
			headers[k] = hv
		}
		var headerFn mcpproto.HeaderProvider
		if cfg.OAuth != nil && cfg.OAuth.Enabled {
			oaCopy := *cfg.OAuth
			tok, refreshed, err := oauth.EnsureValidToken(ctx, &oaCopy)
			if err != nil {
				mi.mu.Lock()
				mi.status.State = domain.StateOffline
				mi.status.LastError = err.Error()
				mi.mu.Unlock()
				return err
			}
			headers["Authorization"] = "Bearer " + tok
			if refreshed {
				s.persistOAuth(cfg.ServerName, cfg.InstanceName, &oaCopy)
			}
			headerFn = func(hCtx context.Context) (map[string]string, error) {
				mi.oauthMu.Lock()
				defer mi.oauthMu.Unlock()
				t, ref, err := oauth.EnsureValidToken(hCtx, &oaCopy)
				if err != nil {
					return nil, err
				}
				if ref {
					s.persistOAuth(cfg.ServerName, cfg.InstanceName, &oaCopy)
				}
				return map[string]string{"Authorization": "Bearer " + t}, nil
			}
		}
		targetURL, vErr := s.vaultString(ctx, expandBracedEnv(cfg.URL, resolvedEnv))
		if vErr != nil {
			return s.failStart(mi, vErr)
		}
		var tr mcpproto.Transport
		if cfg.Transport == domain.TransportSSE {
			tr = mcpproto.NewSSETransportWithHeaders(targetURL, headers, headerFn, func(method string) {
				if method == "notifications/tools/list_changed" {
					go func() {
						c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						_, _ = s.RefreshCatalog(c, cfg.ServerName, cfg.InstanceName)
					}()
				}
			})
		} else {
			tr = mcpproto.NewHTTPTransportWithHeaders(targetURL, headers, headerFn)
		}
		client = mcpproto.NewClient(tr)
	} else {
		resolvedEnv := resolveEnvMap(cfg.Env)
		expandedArgs := make([]string, len(cfg.Args))
		for i, a := range cfg.Args {
			expandedArgs[i] = expandBracedEnv(a, resolvedEnv)
		}
		expandedArgs, vErr := s.vaultSlice(ctx, expandedArgs)
		if vErr != nil {
			return s.failStart(mi, vErr)
		}
		resolvedEnv, vErr = s.vaultMap(ctx, resolvedEnv)
		if vErr != nil {
			return s.failStart(mi, vErr)
		}
		pathEnv := augmentedPath(os.Getenv("PATH"))
		if customPath, hasCustom := resolvedEnv["PATH"]; hasCustom && customPath != "" {
			pathEnv = augmentedPath(customPath)
		}
		cmd, err := prepareCommand(cfg.Command, expandedArgs, pathEnv)
		if err != nil {
			mi.mu.Lock()
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			mi.mu.Unlock()
			return err
		}
		if strings.TrimSpace(cfg.Cwd) != "" {
			cwdStr, vErr := s.vaultString(ctx, expandBracedEnv(strings.TrimSpace(cfg.Cwd), resolvedEnv))
			if vErr != nil {
				return s.failStart(mi, vErr)
			}
			cmd.Dir = cwdStr
		}
		env := os.Environ()
		hasPathOverride := false
		for k, v := range resolvedEnv {
			if strings.EqualFold(k, "PATH") {
				hasPathOverride = true
			}
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
		if !hasPathOverride && pathEnv != "" {
			env = append(env, "PATH="+pathEnv)
		}
		cmd.Env = env

		stdin, err := cmd.StdinPipe()
		if err != nil {
			mi.mu.Lock()
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			mi.mu.Unlock()
			return err
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			mi.mu.Lock()
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			mi.mu.Unlock()
			return err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			mi.mu.Lock()
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			mi.mu.Unlock()
			return err
		}

		if err := cmd.Start(); err != nil {
			mi.mu.Lock()
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			if _, lookErr := lookPathWithEnv(cfg.Command, pathEnv); lookErr != nil {
				mi.status.MissingRuntime = runtimeHint(cfg.Command)
			}
			mi.mu.Unlock()
			return err
		}

		handle, _ := attachProcessGroup(cmd)
		startedCmd = cmd
		startedProcHandle = handle
		mi.mu.Lock()
		mi.cmd = cmd
		mi.procHandle = handle
		mi.status.PID = cmd.Process.Pid
		mi.mu.Unlock()

		var stderrMu sync.Mutex
		var stderrLines []string
		go func(r io.Reader) {
			buf := make([]byte, 4096)
			for {
				n, err := r.Read(buf)
				if n > 0 {
					raw := strings.ReplaceAll(string(buf[:n]), "\r\n", "\n")
					ts := time.Now().Format("15:04:05")
					var newLines []string
					for _, ln := range strings.Split(raw, "\n") {
						ln = strings.TrimSpace(ln)
						if ln != "" {
							newLines = append(newLines, fmt.Sprintf("[%s] %s", ts, ln))
						}
					}
					if len(newLines) > 0 {
						stderrMu.Lock()
						stderrLines = append(stderrLines, newLines...)
						if len(stderrLines) > 10 {
							stderrLines = stderrLines[len(stderrLines)-10:]
						}
						stderrMu.Unlock()

						mi.mu.Lock()
						mi.stderrLines = append(mi.stderrLines, newLines...)
						if len(mi.stderrLines) > 200 {
							mi.stderrLines = mi.stderrLines[len(mi.stderrLines)-200:]
						}
						mi.mu.Unlock()
					}
				}
				if err != nil {
					return
				}
			}
		}(stderr)

		tr := mcpproto.NewStdioTransport(stdin, stdout, func(method string) {
			if method == "notifications/tools/list_changed" {
				go func() {
					c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					_, _ = s.RefreshCatalog(c, cfg.ServerName, cfg.InstanceName)
				}()
			}
		})
		client = mcpproto.NewClient(tr)

		// Watch process exit for unexpected crash recovery
		go func(watchedCmd *exec.Cmd) {
			err := watchedCmd.Wait()
			mi.mu.Lock()
			if mi.stopping || mi.cmd != watchedCmd {
				mi.mu.Unlock()
				return
			}
			stderrMu.Lock()
			errDetail := strings.Join(stderrLines, "\n")
			stderrMu.Unlock()
			msg := "process exited"
			if err != nil {
				msg = err.Error()
			}
			if errDetail != "" {
				msg = msg + "\n" + errDetail
			}
			mi.mu.Unlock()
			s.handleCrash(mi, msg)
		}(cmd)
	}

	// MCP handshake + tool discovery with retries for slow npx/uvx startups
	attemptTimeout := 15 * time.Second
	if cfg.StartupTimeoutSec > 0 {
		attemptTimeout = time.Duration(cfg.StartupTimeoutSec) * time.Second
	}
	var srvName, srvVer, srvDesc string
	var hsErr error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			hsErr = ctx.Err()
			break
		}
		hsCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		srvName, srvVer, srvDesc, hsErr = client.Initialize(hsCtx)
		cancel()
		if hsErr == nil {
			break
		}
		select {
		case <-ctx.Done():
			hsErr = ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 400 * time.Millisecond):
		}
	}
	if hsErr != nil {
		_ = client.Close()
		mi.mu.Lock()
		terminateProcessGroup(startedCmd, startedProcHandle)
		if mi.cmd == startedCmd {
			mi.cmd = nil
			mi.procHandle = nil
			mi.status.PID = 0
		}
		mi.status.State = domain.StateOffline
		mi.status.LastError = fmt.Sprintf("handshake failed: %v", hsErr)
		mi.mu.Unlock()
		return hsErr
	}

	listCtx, listCancel := context.WithTimeout(ctx, 15*time.Second)
	tools, toolErr := client.ListTools(listCtx)
	resources, _ := client.ListResources(listCtx)
	prompts, _ := client.ListPrompts(listCtx)
	listCancel()

	now := time.Now()
	mi.mu.Lock()
	if toolErr == nil {
		cat := domain.ServerCatalog{
			Tools:       tools,
			Resources:   resources,
			Prompts:     prompts,
			ServerName:  srvName,
			Version:     srvVer,
			Description: srvDesc,
			UpdatedAt:   time.Now().UTC(),
		}
		mi.catalog = &cat
		mi.status.ToolCount = len(tools)
		_ = s.store.SaveCatalog(cfg.ServerName, cfg.InstanceName, cat)
	}
	mi.client = client
	mi.startedAt = &now
	mi.lastUsedAt = &now
	mi.status.LastUsedAt = &now
	mi.status.State = domain.StateOnline
	mi.status.LastError = ""
	mi.mu.Unlock()

	if s.logs != nil {
		s.logs.Record(logstore.LogEntry{
			Type:     "process",
			Server:   cfg.ServerName,
			Instance: cfg.InstanceName,
			Event:    "started",
		})
	}
	s.emit(cfg.ServerName, cfg.InstanceName, "started")
	return nil
}

func (s *Supervisor) handleCrash(mi *managedInstance, detail string) {
	mi.mu.Lock()
	if mi.stopping {
		mi.mu.Unlock()
		return
	}
	if mi.client != nil {
		_ = mi.client.Close()
		mi.client = nil
	}
	mi.cmd = nil
	mi.procHandle = nil
	mi.startedAt = nil
	mi.status.PID = 0
	mi.status.State = domain.StateOffline
	mi.status.LastError = detail
	mi.consecutiveFailures++
	mi.status.RestartCount++
	failures := mi.consecutiveFailures
	lifecycle := mi.cfg.Lifecycle
	srv, inst := mi.cfg.ServerName, mi.cfg.InstanceName
	mi.mu.Unlock()

	if s.logs != nil {
		s.logs.Record(logstore.LogEntry{
			Type:     "process",
			Server:   srv,
			Instance: inst,
			Event:    "crashed",
			Result:   "error",
			Details:  detail,
		})
	}
	s.emit(srv, inst, "crashed")

	if s.store.GetSettings().AutoBackoff && lifecycle == domain.LifecycleAlwaysOn && failures <= maxConsecutiveFailures {
		delay := time.Duration(math.Pow(2, float64(failures-1))) * time.Second
		if delay > 16*time.Second {
			delay = 16 * time.Second
		}
		go func() {
			select {
			case <-s.stopCh:
				return
			case <-time.After(delay):
				_ = s.ensureStarted(context.Background(), mi)
			}
		}()
	}
}

func (s *Supervisor) stopManaged(mi *managedInstance) {
	s.stopManagedWithState(mi, domain.StateOffline)
}

func (s *Supervisor) stopManagedWithState(mi *managedInstance, finalState domain.InstanceState) {
	mi.startMu.Lock()
	defer mi.startMu.Unlock()
	mi.mu.Lock()
	mi.stopping = true
	if mi.client != nil {
		_ = mi.client.Close()
		mi.client = nil
	}
	if mi.cmd != nil {
		terminateProcessGroup(mi.cmd, mi.procHandle)
		mi.cmd = nil
		mi.procHandle = nil
	}
	mi.startedAt = nil
	mi.status.PID = 0
	mi.status.UptimeMs = 0
	mi.status.State = finalState
	mi.stopping = false
	mi.mu.Unlock()
}

func (s *Supervisor) emit(server, instance, event string) {
	ev := ServerEvent{
		Server:    server,
		Instance:  instance,
		Event:     event,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
	}
	s.subsMu.RLock()
	for _, ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	s.subsMu.RUnlock()
}

func (s *Supervisor) persistOAuth(serverName, instanceName string, oa *domain.OAuthConfig) {
	srv, ok := s.store.GetServer(serverName)
	if !ok {
		return
	}
	if len(srv.Instances) == 0 || instanceName == "default" {
		srv.OAuth = oa
	} else {
		for i := range srv.Instances {
			if srv.Instances[i].Name == instanceName {
				srv.Instances[i].OAuth = oa
				break
			}
		}
	}
	_ = s.store.UpsertServer(srv)
}

// resolveEnvMap expands ${VAR} in server/instance Env values against OS env.
func resolveEnvMap(cfgEnv map[string]string) map[string]string {
	out := make(map[string]string, len(cfgEnv))
	for k, v := range cfgEnv {
		out[k] = expandBracedEnv(v, nil)
	}
	return out
}

// expandBracedEnv replaces ${VAR} using cfgEnv first (instance/server), then os.LookupEnv.
// Bare $VAR without braces is left untouched.
func expandBracedEnv(s string, cfgEnv map[string]string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == '$' && s[i+1] == '{' {
			if end := strings.IndexByte(s[i+2:], '}'); end > 0 {
				key := s[i+2 : i+2+end]
				if domain.IsVaultRefToken(key) {
					// ${provider:ref} is resolved later by the secrets manager.
					b.WriteString(s[i : i+2+end+1])
					i += 2 + end + 1
					continue
				}
				if val, ok := cfgEnv[key]; ok {
					b.WriteString(val)
				} else if val, ok := os.LookupEnv(key); ok {
					b.WriteString(val)
				}
				i += 2 + end + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func runtimeConfigChanged(a, b domain.EffectiveInstance) bool {
	return a.Transport != b.Transport ||
		a.Command != b.Command ||
		a.Cwd != b.Cwd ||
		a.URL != b.URL ||
		!reflect.DeepEqual(a.Args, b.Args) ||
		!reflect.DeepEqual(a.Env, b.Env) ||
		!reflect.DeepEqual(a.Headers, b.Headers) ||
		!reflect.DeepEqual(a.OAuth, b.OAuth)
}
