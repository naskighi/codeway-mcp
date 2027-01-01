package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

// Store manages atomic persistence and hot-reloading of servers, profiles, settings and catalog cache.
type Store struct {
	dir        string
	mu         sync.RWMutex
	servers    []domain.ServerConfig
	profiles   []domain.Profile
	workflows  []domain.Workflow
	skills     []domain.Skill
	settings   domain.AppSettings
	catalogs   map[string]domain.ServerCatalog // key: "server/instance"
	watcher      *fsnotify.Watcher
	writing      map[string]bool
	onExternal   func(file string)
	stopCh       chan struct{}
	catalogTimer *time.Timer
	catalogDirty bool
}

// NewStore creates a new Store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{
		dir:      dir,
		settings: domain.DefaultSettings(),
		catalogs: make(map[string]domain.ServerCatalog),
		writing:  make(map[string]bool),
		stopCh:   make(chan struct{}),
	}
}

// Dir returns the configuration directory path.
func (s *Store) Dir() string {
	return s.dir
}

// Load initializes the directory, creates missing files, loads data and starts watching for external changes.
func (s *Store) Load() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	if err := s.ensureFiles(); err != nil {
		return err
	}
	if err := s.loadServers(); err != nil {
		return err
	}
	if err := s.loadProfiles(); err != nil {
		return err
	}
	if err := s.loadWorkflows(); err != nil {
		return err
	}
	if err := s.loadSkills(); err != nil {
		return err
	}
	if err := s.loadSettings(); err != nil {
		return err
	}
	_ = s.loadCatalogs() // best-effort
	s.startWatcher()
	return nil
}

// OnExternalChange registers a callback invoked when servers.json, profiles.json or settings.json is modified externally.
func (s *Store) OnExternalChange(fn func(file string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onExternalChangeSafe(fn)
}

func (s *Store) onExternalChangeSafe(fn func(file string)) {
	s.onExternal = fn
}

// Close flushes pending catalog writes and stops file watchers.
func (s *Store) Close() {
	select {
	case <-s.stopCh:
		return
	default:
		close(s.stopCh)
	}
	s.mu.Lock()
	if s.catalogTimer != nil {
		s.catalogTimer.Stop()
		s.catalogTimer = nil
	}
	if s.catalogDirty {
		_ = s.flushCatalogsLocked()
	}
	s.mu.Unlock()
	if s.watcher != nil {
		_ = s.watcher.Close()
	}
}

func (s *Store) GetServers() []domain.ServerConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ServerConfig, len(s.servers))
	copy(out, s.servers)
	return out
}

func (s *Store) GetServer(name string) (domain.ServerConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, srv := range s.servers {
		if srv.Name == name {
			return srv, true
		}
	}
	return domain.ServerConfig{}, false
}

func (s *Store) SaveServers(servers []domain.ServerConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveServersLocked(servers)
}

func (s *Store) saveServersLocked(servers []domain.ServerConfig) error {
	data, err := json.MarshalIndent(map[string]any{"mcpServers": serversToMap(servers)}, "", "  ")
	if err != nil {
		return err
	}
	if err := s.atomicWrite(filepath.Join(s.dir, "servers.json"), data); err != nil {
		return err
	}
	s.servers = append([]domain.ServerConfig(nil), servers...)
	return nil
}

// UpdateServers atomically reads, transforms, and persists servers.json under a single write lock.
func (s *Store) UpdateServers(fn func(servers []domain.ServerConfig) ([]domain.ServerConfig, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]domain.ServerConfig, len(s.servers))
	copy(cp, s.servers)
	next, err := fn(cp)
	if err != nil {
		return err
	}
	return s.saveServersLocked(next)
}

// UpsertServer inserts or replaces a ServerConfig by name and persists servers.json.
func (s *Store) UpsertServer(srv domain.ServerConfig) error {
	return s.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
		for i := range servers {
			if servers[i].Name == srv.Name {
				servers[i] = srv
				return servers, nil
			}
		}
		return append(servers, srv), nil
	})
}

func (s *Store) GetProfiles() []domain.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Profile, len(s.profiles))
	copy(out, s.profiles)
	return out
}

func (s *Store) GetProfile(name string) (domain.Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profiles {
		if p.Name == name {
			return p, true
		}
	}
	return domain.Profile{}, false
}

func (s *Store) SaveProfiles(profiles []domain.Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveProfilesLocked(profiles)
}

func (s *Store) saveProfilesLocked(profiles []domain.Profile) error {
	m := make(map[string]domain.Profile, len(profiles))
	for _, p := range profiles {
		cp := p
		cp.Name = ""
		m[p.Name] = cp
	}
	data, err := json.MarshalIndent(map[string]any{"profiles": m}, "", "  ")
	if err != nil {
		return err
	}
	if err := s.atomicWrite(filepath.Join(s.dir, "profiles.json"), data); err != nil {
		return err
	}
	s.profiles = append([]domain.Profile(nil), profiles...)
	return nil
}

// UpdateProfiles atomically reads, transforms, and persists profiles.json under a single write lock.
func (s *Store) UpdateProfiles(fn func(profiles []domain.Profile) ([]domain.Profile, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]domain.Profile, len(s.profiles))
	copy(cp, s.profiles)
	next, err := fn(cp)
	if err != nil {
		return err
	}
	return s.saveProfilesLocked(next)
}

func (s *Store) GetWorkflows() []domain.Workflow {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Workflow, len(s.workflows))
	copy(out, s.workflows)
	return out
}

func (s *Store) GetWorkflow(name string) (domain.Workflow, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, wf := range s.workflows {
		if wf.Name == name {
			return wf, true
		}
	}
	return domain.Workflow{}, false
}

func (s *Store) SaveWorkflows(workflows []domain.Workflow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveWorkflowsLocked(workflows)
}

func (s *Store) saveWorkflowsLocked(workflows []domain.Workflow) error {
	m := make(map[string]domain.Workflow, len(workflows))
	for _, wf := range workflows {
		cp := wf
		cp.Name = ""
		m[wf.Name] = cp
	}
	data, err := json.MarshalIndent(map[string]any{"workflows": m}, "", "  ")
	if err != nil {
		return err
	}
	if err := s.atomicWrite(filepath.Join(s.dir, "workflows.json"), data); err != nil {
		return err
	}
	s.workflows = append([]domain.Workflow(nil), workflows...)
	return nil
}

// UpdateWorkflows atomically reads, transforms, and persists workflows.json under a single write lock.
func (s *Store) UpdateWorkflows(fn func(workflows []domain.Workflow) ([]domain.Workflow, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]domain.Workflow, len(s.workflows))
	copy(cp, s.workflows)
	next, err := fn(cp)
	if err != nil {
		return err
	}
	return s.saveWorkflowsLocked(next)
}

func (s *Store) GetSettings() domain.AppSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *Store) SaveSettings(settings domain.AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := s.atomicWrite(filepath.Join(s.dir, "settings.json"), data); err != nil {
		return err
	}
	s.settings = settings
	return nil
}

func (s *Store) GetCatalog(serverName, instanceName string) (domain.ServerCatalog, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cat, ok := s.catalogs[catalogKey(serverName, instanceName)]
	return cat, ok
}

func (s *Store) SaveCatalog(serverName, instanceName string, cat domain.ServerCatalog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.catalogs[catalogKey(serverName, instanceName)] = cat
	s.catalogDirty = true
	if s.catalogTimer != nil {
		s.catalogTimer.Stop()
	}
	s.catalogTimer = time.AfterFunc(400*time.Millisecond, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.catalogDirty {
			return
		}
		_ = s.flushCatalogsLocked()
	})
	return nil
}

func (s *Store) flushCatalogsLocked() error {
	data, err := json.MarshalIndent(s.catalogs, "", "  ")
	if err != nil {
		return err
	}
	s.catalogDirty = false
	return s.atomicWrite(filepath.Join(s.dir, "catalog_cache.json"), data)
}

func catalogKey(serverName, instanceName string) string {
	if instanceName == "" {
		instanceName = "default"
	}
	return serverName + "/" + instanceName
}

func (s *Store) ensureFiles() error {
	defaults := map[string]any{
		"servers.json":   map[string]any{"mcpServers": map[string]any{}},
		"profiles.json":  map[string]any{"profiles": map[string]any{}},
		"workflows.json": map[string]any{"workflows": map[string]any{}},
		"settings.json":  domain.DefaultSettings(),
	}
	for name, val := range defaults {
		p := filepath.Join(s.dir, name)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			data, _ := json.MarshalIndent(val, "", "  ")
			if err := os.WriteFile(p, data, 0o600); err != nil {
				return fmt.Errorf("init %s: %w", name, err)
			}
		}
	}
	return nil
}

func (s *Store) loadServers() error {
	p := filepath.Join(s.dir, "servers.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var wrapper struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return fmt.Errorf("parse servers.json: %w", err)
	}
	servers := make([]domain.ServerConfig, 0, len(wrapper.MCPServers))
	for name, item := range wrapper.MCPServers {
		var cfg domain.ServerConfig
		if err := json.Unmarshal(item, &cfg); err != nil {
			continue
		}
		cfg.Name = name
		if cfg.SourceURL == "" {
			cfg.SourceURL = DetectSourceURL(cfg)
		}
		servers = append(servers, cfg)
	}
	s.mu.Lock()
	s.servers = servers
	s.mu.Unlock()
	return nil
}

func (s *Store) loadProfiles() error {
	p := filepath.Join(s.dir, "profiles.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var wrapper struct {
		Profiles map[string]json.RawMessage `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return fmt.Errorf("parse profiles.json: %w", err)
	}
	profiles := make([]domain.Profile, 0, len(wrapper.Profiles))
	for name, item := range wrapper.Profiles {
		var prof domain.Profile
		if err := json.Unmarshal(item, &prof); err != nil {
			continue
		}
		prof.Name = name
		if prof.Access == nil {
			// Support legacy-style {"servers": {"fs": true}} gracefully
			var compat struct {
				Servers map[string]bool `json:"servers"`
			}
			if err := json.Unmarshal(item, &compat); err == nil && len(compat.Servers) > 0 {
				prof.Access = make(map[string]domain.ProfileServerAccess, len(compat.Servers))
				for srv, en := range compat.Servers {
					prof.Access[srv] = domain.ProfileServerAccess{Enabled: en}
				}
			} else {
				prof.Access = make(map[string]domain.ProfileServerAccess)
			}
		}
		if prof.SelfManagement == "" {
			prof.SelfManagement = domain.SelfMgmtDisabled
		}
		profiles = append(profiles, prof)
	}
	s.mu.Lock()
	s.profiles = profiles
	s.mu.Unlock()
	return nil
}

func (s *Store) loadWorkflows() error {
	p := filepath.Join(s.dir, "workflows.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var wrapper struct {
		Workflows map[string]json.RawMessage `json:"workflows"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return fmt.Errorf("parse workflows.json: %w", err)
	}
	workflows := make([]domain.Workflow, 0, len(wrapper.Workflows))
	for name, item := range wrapper.Workflows {
		var wf domain.Workflow
		if err := json.Unmarshal(item, &wf); err != nil {
			continue
		}
		wf.Name = name
		workflows = append(workflows, wf)
	}
	s.mu.Lock()
	s.workflows = workflows
	s.mu.Unlock()
	return nil
}

func (s *Store) loadSettings() error {
	p := filepath.Join(s.dir, "settings.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	cfg := domain.DefaultSettings()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse settings.json: %w", err)
	}
	if cfg.GatewayPort <= 0 {
		cfg.GatewayPort = 3847
	}
	if cfg.AdminPort <= 0 {
		cfg.AdminPort = 3848
	}
	if cfg.DefaultIdleMinutes <= 0 {
		cfg.DefaultIdleMinutes = 15
	}
	if cfg.LogRetentionDays <= 0 {
		cfg.LogRetentionDays = 30
	}
	if cfg.Sandbox.ScriptTimeoutMs <= 0 {
		cfg.Sandbox = domain.DefaultSandboxLimits()
	}
	s.mu.Lock()
	s.settings = cfg
	s.mu.Unlock()
	return nil
}

func (s *Store) loadCatalogs() error {
	p := filepath.Join(s.dir, "catalog_cache.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var cats map[string]domain.ServerCatalog
	if err := json.Unmarshal(raw, &cats); err != nil {
		return err
	}
	s.mu.Lock()
	s.catalogs = cats
	s.mu.Unlock()
	return nil
}

func (s *Store) atomicWrite(filePath string, data []byte) error {
	tmpPath := filePath + ".tmp"
	s.writing[filePath] = true
	defer func() {
		go func(fp string) {
			time.Sleep(150 * time.Millisecond)
			s.mu.Lock()
			delete(s.writing, fp)
			s.mu.Unlock()
		}(filePath)
	}()

	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	var lastErr error
	for i := 0; i < 4; i++ {
		if err := os.Rename(tmpPath, filePath); err == nil {
			return nil
		} else {
			lastErr = err
			time.Sleep(50 * time.Millisecond)
		}
	}
	_ = os.Remove(tmpPath)
	return fmt.Errorf("atomic write %s: %w", filepath.Base(filePath), lastErr)
}

func (s *Store) startWatcher() {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	if err := w.Add(s.dir); err != nil {
		_ = w.Close()
		return
	}
	s.watcher = w

	go func() {
		var debounceTimer *time.Timer
		pending := make(map[string]bool)
		var pMu sync.Mutex

		flush := func() {
			pMu.Lock()
			files := make([]string, 0, len(pending))
			for f := range pending {
				files = append(files, f)
			}
			pending = make(map[string]bool)
			pMu.Unlock()

			for _, f := range files {
				switch f {
				case "servers":
					_ = s.loadServers()
				case "profiles":
					_ = s.loadProfiles()
				case "workflows":
					_ = s.loadWorkflows()
				case "settings":
					_ = s.loadSettings()
				}
				s.mu.RLock()
				cb := s.onExternal
				s.mu.RUnlock()
				if cb != nil {
					cb(f)
				}
			}
		}

		for {
			select {
			case <-s.stopCh:
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
					continue
				}
				base := filepath.Base(ev.Name)
				var key string
				switch base {
				case "servers.json":
					key = "servers"
				case "profiles.json":
					key = "profiles"
				case "workflows.json":
					key = "workflows"
				case "settings.json":
					key = "settings"
				default:
					continue
				}

				s.mu.RLock()
				isSelfWrite := s.writing[ev.Name]
				s.mu.RUnlock()
				if isSelfWrite {
					continue
				}

				pMu.Lock()
				pending[key] = true
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				debounceTimer = time.AfterFunc(200*time.Millisecond, flush)
				pMu.Unlock()
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
			}
		}
	}()
}

func serversToMap(servers []domain.ServerConfig) map[string]domain.ServerConfig {
	m := make(map[string]domain.ServerConfig, len(servers))
	for _, srv := range servers {
		cp := srv
		cp.Name = ""
		m[srv.Name] = cp
	}
	return m
}

var ghRegex = regexp.MustCompile(`(?i)github\.com[/:]([^/\s]+/[^/\s#?.]+)`)

// DetectSourceURL extracts a GitHub repository URL from command or args if present.
func DetectSourceURL(cfg domain.ServerConfig) string {
	parts := append([]string{cfg.Command}, cfg.Args...)
	joined := strings.Join(parts, " ")
	if m := ghRegex.FindStringSubmatch(joined); len(m) == 2 {
		repo := strings.TrimSuffix(m[1], ".git")
		return "https://github.com/" + repo
	}
	return ""
}

// ValidateAllowedProfiles normalizes and validates AllowedProfiles on p against existing profiles,
// preventing unknown targets, self-references, duplicates, and selfManagement privilege escalation.
func ValidateAllowedProfiles(p *domain.Profile, all []domain.Profile) error {
	if len(p.AllowedProfiles) == 0 {
		return nil
	}
	byName := make(map[string]domain.Profile, len(all))
	for _, item := range all {
		byName[item.Name] = item
	}
	callerRank := domain.SelfMgmtRank(p.SelfManagement)
	seen := make(map[string]bool, len(p.AllowedProfiles))
	cleaned := make([]string, 0, len(p.AllowedProfiles))
	for _, targetName := range p.AllowedProfiles {
		targetName = strings.TrimSpace(targetName)
		if targetName == "" || targetName == p.Name {
			continue
		}
		if err := domain.ValidateSlug(targetName); err != nil {
			return fmt.Errorf("invalid allowedProfile %q: %w", targetName, err)
		}
		if seen[targetName] {
			continue
		}
		targetProf, ok := byName[targetName]
		if !ok {
			return fmt.Errorf("allowedProfile %q does not exist", targetName)
		}
		if domain.SelfMgmtRank(targetProf.SelfManagement) > callerRank {
			return fmt.Errorf("PRIVILEGE_ESCALATION: profile %q (%s) cannot delegate to %q (%s)", p.Name, p.SelfManagement, targetName, targetProf.SelfManagement)
		}
		seen[targetName] = true
		cleaned = append(cleaned, targetName)
	}
	p.AllowedProfiles = cleaned
	return nil
}
