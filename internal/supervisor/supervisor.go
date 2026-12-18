package supervisor

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/oauth"
)

const (
	maxConsecutiveFailures = 5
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
	startedAt           *time.Time
	lastUsedAt          *time.Time
	consecutiveFailures int
	stopping            bool
	mu                  sync.Mutex // serializes start/stop/wake transitions for this instance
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
}

// New creates a Supervisor bound to ConfigStore and LogStore.
func New(store *config.Store, logs *logstore.Store) *Supervisor {
	return &Supervisor{
		store:     store,
		logs:      logs,
		instances: make(map[string]*managedInstance),
		subs:      make(map[string]chan ServerEvent),
		stopCh:    make(chan struct{}),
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
			mi.cfg = eff
			if eff.Disabled && (mi.status.State == domain.StateOnline || mi.status.State == domain.StateStarting) {
				mi.mu.Unlock()
				go s.stopManaged(mi)
			} else {
				mi.mu.Unlock()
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
		if mi.status.State == domain.StateOnline && mi.cfg.Transport == domain.TransportStdio {
			if mi.status.PID > 0 && !isProcessAlive(mi.status.PID) {
				srv, inst := mi.cfg.ServerName, mi.cfg.InstanceName
				mi.mu.Unlock()
				s.handleCrash(mi, "Health check failed: process not running")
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
		mi.mu.Lock()
		shouldHibernate := mi.status.State == domain.StateOnline &&
			mi.cfg.Lifecycle == domain.LifecycleLazy &&
			mi.lastUsedAt != nil &&
			time.Since(*mi.lastUsedAt) >= time.Duration(mi.cfg.IdleTimeoutSec)*time.Second
		mi.mu.Unlock()

		if shouldHibernate {
			s.stopManagedWithState(mi, domain.StateHibernated)
			s.emit(mi.cfg.ServerName, mi.cfg.InstanceName, "hibernated")
			if s.logs != nil {
				s.logs.Record(logstore.LogEntry{
					Type:     "process",
					Server:   mi.cfg.ServerName,
					Instance: mi.cfg.InstanceName,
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
	targetState := domain.StateOffline
	if mi.cfg.Lifecycle == domain.LifecycleLazy && !mi.cfg.Disabled {
		targetState = domain.StateHibernated
	}
	s.stopManagedWithState(mi, targetState)
	s.emit(serverName, instanceName, "stopped")
	return nil
}

// CallTool wakes the instance if needed and invokes an MCP tool.
func (s *Supervisor) CallTool(ctx context.Context, serverName, instanceName, toolName string, args map[string]any) (*mcpproto.ToolCallResult, error) {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return nil, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	if err := s.ensureStarted(ctx, mi); err != nil {
		return nil, err
	}
	mi.mu.Lock()
	client := mi.client
	now := time.Now()
	mi.lastUsedAt = &now
	mi.status.LastUsedAt = &now
	mi.mu.Unlock()

	if client == nil {
		return nil, fmt.Errorf("instance %s/%s has no active MCP client", serverName, instanceName)
	}
	return client.CallTool(ctx, toolName, args)
}

// ReadResource wakes the instance if needed and reads an MCP resource.
func (s *Supervisor) ReadResource(ctx context.Context, serverName, instanceName, uri string) (*mcpproto.ReadResourceResult, error) {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return nil, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	if err := s.ensureStarted(ctx, mi); err != nil {
		return nil, err
	}
	mi.mu.Lock()
	client := mi.client
	now := time.Now()
	mi.lastUsedAt = &now
	mi.status.LastUsedAt = &now
	mi.mu.Unlock()
	return client.ReadResource(ctx, uri)
}

// GetPrompt wakes the instance if needed and fetches an MCP prompt.
func (s *Supervisor) GetPrompt(ctx context.Context, serverName, instanceName, promptName string, args map[string]string) (*mcpproto.GetPromptResult, error) {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return nil, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
	if err := s.ensureStarted(ctx, mi); err != nil {
		return nil, err
	}
	mi.mu.Lock()
	client := mi.client
	now := time.Now()
	mi.lastUsedAt = &now
	mi.status.LastUsedAt = &now
	mi.mu.Unlock()
	return client.GetPrompt(ctx, promptName, args)
}

// RefreshCatalog connects/wakes the instance and refreshes its tool/resource/prompt catalog atomically.
func (s *Supervisor) RefreshCatalog(ctx context.Context, serverName, instanceName string) (*domain.ServerCatalog, error) {
	mi, ok := s.getManaged(serverName, instanceName)
	if !ok {
		return nil, fmt.Errorf("instance %s/%s not found", serverName, instanceName)
	}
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
	mi.mu.Lock()
	defer mi.mu.Unlock()

	if mi.cfg.Disabled {
		return fmt.Errorf("instance %s/%s is disabled", mi.cfg.ServerName, mi.cfg.InstanceName)
	}
	if mi.status.State == domain.StateOnline && mi.client != nil {
		return nil
	}

	mi.stopping = false
	mi.status.State = domain.StateStarting
	mi.status.LastError = ""
	mi.status.MissingRuntime = ""

	var client *mcpproto.Client
	if mi.cfg.Transport == domain.TransportSSE || mi.cfg.Transport == domain.TransportStreamableHTTP {
		resolvedEnv := resolveEnvMap(mi.cfg.Env)
		headers := make(map[string]string, len(mi.cfg.Headers)+1)
		for k, v := range mi.cfg.Headers {
			headers[k] = expandBracedEnv(v, resolvedEnv)
		}
		if mi.cfg.OAuth != nil && mi.cfg.OAuth.Enabled {
			tok, refreshed, err := oauth.EnsureValidToken(ctx, mi.cfg.OAuth)
			if err != nil {
				mi.status.State = domain.StateOffline
				mi.status.LastError = err.Error()
				return err
			}
			headers["Authorization"] = "Bearer " + tok
			if refreshed {
				s.persistOAuth(mi.cfg.ServerName, mi.cfg.InstanceName, mi.cfg.OAuth)
			}
		}
		targetURL := expandBracedEnv(mi.cfg.URL, resolvedEnv)
		tr := mcpproto.NewHTTPTransport(targetURL, headers)
		client = mcpproto.NewClient(tr)
	} else {
		resolvedEnv := resolveEnvMap(mi.cfg.Env)
		expandedArgs := make([]string, len(mi.cfg.Args))
		for i, a := range mi.cfg.Args {
			expandedArgs[i] = expandBracedEnv(a, resolvedEnv)
		}
		cmd, err := prepareCommand(mi.cfg.Command, expandedArgs)
		if err != nil {
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			return err
		}
		env := os.Environ()
		for k, v := range resolvedEnv {
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = env

		stdin, err := cmd.StdinPipe()
		if err != nil {
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			return err
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			return err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			return err
		}

		if err := cmd.Start(); err != nil {
			mi.status.State = domain.StateOffline
			mi.status.LastError = err.Error()
			if _, lookErr := exec.LookPath(mi.cfg.Command); lookErr != nil {
				mi.status.MissingRuntime = runtimeHint(mi.cfg.Command)
			}
			return err
		}

		handle, _ := attachProcessGroup(cmd)
		mi.cmd = cmd
		mi.procHandle = handle
		mi.status.PID = cmd.Process.Pid

		var stderrMu sync.Mutex
		var stderrLines []string
		go func(r io.Reader) {
			buf := make([]byte, 4096)
			for {
				n, err := r.Read(buf)
				if n > 0 {
					text := strings.TrimSpace(string(buf[:n]))
					if text != "" {
						stderrMu.Lock()
						stderrLines = append(stderrLines, text)
						if len(stderrLines) > 10 {
							stderrLines = stderrLines[len(stderrLines)-10:]
						}
						stderrMu.Unlock()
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
					_, _ = s.RefreshCatalog(c, mi.cfg.ServerName, mi.cfg.InstanceName)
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
	var srvName, srvVer, srvDesc string
	var hsErr error
	for attempt := 0; attempt < 3; attempt++ {
		hsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		srvName, srvVer, srvDesc, hsErr = client.Initialize(hsCtx)
		cancel()
		if hsErr == nil {
			break
		}
		time.Sleep(time.Duration(attempt+1) * 400 * time.Millisecond)
	}
	if hsErr != nil {
		_ = client.Close()
		terminateProcessGroup(mi.cmd, mi.procHandle)
		mi.cmd = nil
		mi.procHandle = nil
		mi.status.PID = 0
		mi.status.State = domain.StateOffline
		mi.status.LastError = fmt.Sprintf("handshake failed: %v", hsErr)
		return hsErr
	}

	listCtx, listCancel := context.WithTimeout(ctx, 15*time.Second)
	tools, toolErr := client.ListTools(listCtx)
	resources, _ := client.ListResources(listCtx)
	prompts, _ := client.ListPrompts(listCtx)
	listCancel()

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
		_ = s.store.SaveCatalog(mi.cfg.ServerName, mi.cfg.InstanceName, cat)
	}

	now := time.Now()
	mi.client = client
	mi.startedAt = &now
	mi.lastUsedAt = &now
	mi.status.LastUsedAt = &now
	mi.status.State = domain.StateOnline
	mi.status.LastError = ""

	if s.logs != nil {
		s.logs.Record(logstore.LogEntry{
			Type:     "process",
			Server:   mi.cfg.ServerName,
			Instance: mi.cfg.InstanceName,
			Event:    "started",
		})
	}
	s.emit(mi.cfg.ServerName, mi.cfg.InstanceName, "started")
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

	if lifecycle == domain.LifecycleAlwaysOn && failures <= maxConsecutiveFailures {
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
