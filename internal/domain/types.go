package domain

import (
	"fmt"
	"regexp"
	"time"
)

var slugRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ValidateSlug checks if a server, instance or profile name is valid.
func ValidateSlug(name string) error {
	if !slugRegex.MatchString(name) {
		return fmt.Errorf("invalid name %q: must be 1-64 alphanumeric, hyphen, or underscore characters", name)
	}
	return nil
}

// TransportType defines how the manager connects to an MCP server.
type TransportType string

const (
	TransportStdio          TransportType = "stdio"
	TransportSSE            TransportType = "sse"
	TransportStreamableHTTP TransportType = "streamable-http"
)

// LifecycleMode defines when an MCP server instance is started/stopped.
type LifecycleMode string

const (
	LifecycleLazy     LifecycleMode = "lazy"
	LifecycleAlwaysOn LifecycleMode = "always-on"
)

// SelfManagementLevel controls whether the profile can access internal codeway-mcp tools.
type SelfManagementLevel string

const (
	SelfMgmtDisabled SelfManagementLevel = "disabled"
	SelfMgmtReadOnly SelfManagementLevel = "readonly"
	SelfMgmtAdmin    SelfManagementLevel = "admin"
)

// OAuthConfig stores OAuth 2.1 PKCE metadata and tokens for remote HTTP/SSE MCP servers.
type OAuthConfig struct {
	Enabled               bool   `json:"enabled,omitempty"`
	ClientID              string `json:"clientId,omitempty"`
	ClientSecret          string `json:"clientSecret,omitempty"`
	Scope                 string `json:"scope,omitempty"`
	AuthorizationEndpoint string `json:"authorizationEndpoint,omitempty"`
	TokenEndpoint         string `json:"tokenEndpoint,omitempty"`
	RegistrationEndpoint  string `json:"registrationEndpoint,omitempty"`
	AccessToken           string `json:"accessToken,omitempty"`
	RefreshToken          string `json:"refreshToken,omitempty"`
	ExpiresAt             int64  `json:"expiresAt,omitempty"`
}

// InstanceConfig overrides base server configuration for a specific named instance.
type InstanceConfig struct {
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Env               map[string]string `json:"env,omitempty"`
	PublicEnv         []string          `json:"publicEnv,omitempty"`
	URL               string            `json:"url,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	OAuth          *OAuthConfig      `json:"oauth,omitempty"`
	Disabled       bool              `json:"disabled,omitempty"`
	Lifecycle         LifecycleMode     `json:"lifecycle,omitempty"`
	IdleTimeoutSec    int               `json:"idleTimeoutSec,omitempty"`
	StartupTimeoutSec int               `json:"startupTimeoutSec,omitempty"`
}

// ServerConfig represents a base MCP server definition and its optional named instances.
// When Instances is empty, an implicit "default" instance is derived from the base fields.
type ServerConfig struct {
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	SourceURL      string            `json:"sourceUrl,omitempty"`
	Type           TransportType     `json:"type,omitempty"`
	Command        string            `json:"command,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Env               map[string]string `json:"env,omitempty"`
	PublicEnv         []string          `json:"publicEnv,omitempty"`
	URL               string            `json:"url,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	OAuth          *OAuthConfig      `json:"oauth,omitempty"`
	Disabled       bool              `json:"disabled,omitempty"`
	Lifecycle         LifecycleMode     `json:"lifecycle,omitempty"`
	IdleTimeoutSec    int               `json:"idleTimeoutSec,omitempty"`
	StartupTimeoutSec int               `json:"startupTimeoutSec,omitempty"`
	Instances         []InstanceConfig  `json:"instances,omitempty"`
}

// EffectiveInstance represents a resolved runnable instance (base merged with override).
type EffectiveInstance struct {
	ServerName     string            `json:"serverName"`
	InstanceName   string            `json:"instanceName"`
	IsDefault      bool              `json:"isDefault"`
	Description    string            `json:"description,omitempty"`
	SourceURL      string            `json:"sourceUrl,omitempty"`
	Transport      TransportType     `json:"transport"`
	Command        string            `json:"command,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Env               map[string]string `json:"env,omitempty"`
	PublicEnv         []string          `json:"publicEnv,omitempty"`
	URL               string            `json:"url,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	OAuth          *OAuthConfig      `json:"oauth,omitempty"`
	Disabled       bool              `json:"disabled"`
	Lifecycle         LifecycleMode     `json:"lifecycle"`
	IdleTimeoutSec    int               `json:"idleTimeoutSec"`
	StartupTimeoutSec int               `json:"startupTimeoutSec,omitempty"`
}

// ResolveInstances expands a ServerConfig into its effective runnable instances.
func (s ServerConfig) ResolveInstances(defaultIdleSec int) []EffectiveInstance {
	transport := s.Type
	if transport == "" {
		transport = TransportStdio
	}
	baseLifecycle := s.Lifecycle
	if baseLifecycle == "" {
		baseLifecycle = LifecycleLazy
	}
	baseIdle := s.IdleTimeoutSec
	if baseIdle <= 0 {
		if defaultIdleSec > 0 {
			baseIdle = defaultIdleSec
		} else {
			baseIdle = 900
		}
	}

	if len(s.Instances) == 0 {
		return []EffectiveInstance{{
			ServerName:     s.Name,
			InstanceName:   "default",
			IsDefault:      true,
			Description:    s.Description,
			SourceURL:      s.SourceURL,
			Transport:      transport,
			Command:        s.Command,
			Cwd:            s.Cwd,
			Args:           append([]string(nil), s.Args...),
			Env:            cloneMap(s.Env),
			URL:            s.URL,
			Headers:        cloneMap(s.Headers),
			OAuth:          s.OAuth,
			Disabled:          s.Disabled,
			Lifecycle:         baseLifecycle,
			IdleTimeoutSec:    baseIdle,
			StartupTimeoutSec: s.StartupTimeoutSec,
		}}
	}

	out := make([]EffectiveInstance, 0, len(s.Instances))
	for _, inst := range s.Instances {
		mergedEnv := cloneMap(s.Env)
		for k, v := range inst.Env {
			if mergedEnv == nil {
				mergedEnv = make(map[string]string)
			}
			mergedEnv[k] = v
		}
		mergedHeaders := cloneMap(s.Headers)
		for k, v := range inst.Headers {
			if mergedHeaders == nil {
				mergedHeaders = make(map[string]string)
			}
			mergedHeaders[k] = v
		}
		args := append([]string(nil), s.Args...)
		if len(inst.Args) > 0 {
			args = append(args, inst.Args...)
		}
		url := s.URL
		if inst.URL != "" {
			url = inst.URL
		}
		cwd := s.Cwd
		if inst.Cwd != "" {
			cwd = inst.Cwd
		}
		desc := inst.Description
		if desc == "" {
			desc = s.Description
		}
		lc := inst.Lifecycle
		if lc == "" {
			lc = baseLifecycle
		}
		idle := inst.IdleTimeoutSec
		if idle <= 0 {
			idle = baseIdle
		}
		startupTimeout := inst.StartupTimeoutSec
		if startupTimeout <= 0 {
			startupTimeout = s.StartupTimeoutSec
		}
		oauthCfg := s.OAuth
		if inst.OAuth != nil {
			oauthCfg = inst.OAuth
		}
		out = append(out, EffectiveInstance{
			ServerName:     s.Name,
			InstanceName:   inst.Name,
			IsDefault:      false,
			Description:    desc,
			SourceURL:      s.SourceURL,
			Transport:      transport,
			Command:        s.Command,
			Cwd:            cwd,
			Args:           args,
			Env:            mergedEnv,
			URL:            url,
			Headers:        mergedHeaders,
			OAuth:          oauthCfg,
			Disabled:          s.Disabled || inst.Disabled,
			Lifecycle:         lc,
			IdleTimeoutSec:    idle,
			StartupTimeoutSec: startupTimeout,
		})
	}
	return out
}

// ProfileServerAccess controls whether a server (and which instances) are exposed in a profile.
type ProfileServerAccess struct {
	Enabled   bool     `json:"enabled"`
	Instances []string `json:"instances,omitempty"` // empty = all instances when Enabled is true
}

// Profile defines access control and Code Mode governance for connected clients.
type Profile struct {
	Name            string                         `json:"name"`
	Description     string                         `json:"description,omitempty"`
	Access             map[string]ProfileServerAccess `json:"access"`
	SelfManagement     SelfManagementLevel            `json:"selfManagement,omitempty"`
	AllowWorkflowWrite bool                           `json:"allowWorkflowWrite,omitempty"`
	AllowSkillWrite    bool                           `json:"allowSkillWrite,omitempty"`
	SandboxLimits      *SandboxLimits                 `json:"sandboxLimits,omitempty"`
	AllowedProfiles []string                       `json:"allowedProfiles,omitempty"`
	TokenHash       string                         `json:"tokenHash,omitempty"`
	HasToken        bool                           `json:"hasToken,omitempty"`
}

// SelfMgmtRank returns an ordered privilege rank for anti-escalation checks.
func SelfMgmtRank(level SelfManagementLevel) int {
	switch level {
	case SelfMgmtAdmin:
		return 2
	case SelfMgmtReadOnly:
		return 1
	default:
		return 0
	}
}

// CanDelegateTo reports whether p is authorized to execute in targetProfileName.
func (p Profile) CanDelegateTo(targetProfileName string) bool {
	if targetProfileName == "" || targetProfileName == p.Name {
		return true
	}
	for _, allowed := range p.AllowedProfiles {
		if allowed == targetProfileName {
			return true
		}
	}
	return false
}

// AllowsInstance checks whether a specific (server, instance) is accessible in the profile.
func (p Profile) AllowsInstance(serverName, instanceName string) bool {
	acc, ok := p.Access[serverName]
	if !ok || !acc.Enabled {
		return false
	}
	if len(acc.Instances) == 0 {
		return true
	}
	for _, allowed := range acc.Instances {
		if allowed == instanceName {
			return true
		}
	}
	return false
}

// SandboxLimits governs Code Mode script execution safety bounds.
type SandboxLimits struct {
	ScriptTimeoutMs int `json:"scriptTimeoutMs"`
	ToolTimeoutMs   int `json:"toolTimeoutMs"`
	MaxMemoryMB     int `json:"maxMemoryMb"`
	MaxToolCalls    int `json:"maxToolCalls"`
	MaxOutputBytes  int `json:"maxOutputBytes"`
}

// DefaultSandboxLimits returns the approved v0.1 sandbox defaults.
func DefaultSandboxLimits() SandboxLimits {
	return SandboxLimits{
		ScriptTimeoutMs: 60000,
		ToolTimeoutMs:   30000,
		MaxMemoryMB:     64,
		MaxToolCalls:    50,
		MaxOutputBytes:  262144,
	}
}

// AIProviderConfig configures an OpenAI-compatible API used to extract MCP server configs from URLs.
type AIProviderConfig struct {
	BaseURL   string `json:"baseUrl"`
	APIKey    string `json:"apiKey,omitempty"`
	HasAPIKey bool   `json:"hasApiKey,omitempty"`
	Model     string `json:"model"`
}

// Secret provider types supported by the built-in secrets manager.
const (
	SecretProviderInfisical = "infisical"
	SecretProviderExec      = "exec"
)

// SecretProviderConfig describes a named external vault used by ${provider:ref} references.
//
// For type "infisical" the fields SiteURL, ProjectID, ClientID and ClientSecret are required.
// ClientID and ClientSecret accept a literal value or a ${VAR} OS-environment reference, but
// never a ${provider:...} vault reference (it would be circular).
// For type "exec" Command is required and any "{ref}" in Args is replaced by the reference.
type SecretProviderConfig struct {
	Type         string   `json:"type"`
	SiteURL      string   `json:"siteUrl,omitempty"`
	ProjectID    string   `json:"projectId,omitempty"`
	Environment  string   `json:"environment,omitempty"`
	ClientID     string   `json:"clientId,omitempty"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	CacheTTLSec  int      `json:"cacheTtlSec,omitempty"`
	Command      string   `json:"command,omitempty"`
	Args         []string `json:"args,omitempty"`
}

// OfficialRegistryURL is the base URL of the official MCP Registry (API v0.1).
const OfficialRegistryURL = "https://registry.modelcontextprotocol.io"

// RegistryConfig is an MCP Registry (API v0.1 compatible) the user can browse to discover servers.
// Header values accept a literal, ${VAR} or a ${provider:ref} vault reference.
type RegistryConfig struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is "registry" (default, API v0.1) or "catalog" (static JSON / YAML / Markdown file).
	Type     string            `json:"type,omitempty"`
	BaseURL  string            `json:"baseUrl"`
	Disabled bool              `json:"disabled,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

// Registry source types.
const (
	RegistryTypeRegistry = "registry"
	RegistryTypeCatalog  = "catalog"
)

// DefaultRegistries returns the registries configured on a fresh install.
func DefaultRegistries() []RegistryConfig {
	return []RegistryConfig{{ID: "official", Name: "MCP Registry (oficial)", BaseURL: OfficialRegistryURL}}
}

// AppSettings holds global application preferences.
type AppSettings struct {
	GatewayPort        int              `json:"gatewayPort"`
	AdminPort          int              `json:"adminPort"`
	AutoStart          bool             `json:"autoStart"`
	MinimizeToTray     bool             `json:"minimizeToTray"`
	AutoBackoff        bool             `json:"autoBackoff"`
	Theme              string           `json:"theme"`
	Language           string           `json:"language,omitempty"`
	DefaultIdleMinutes int              `json:"defaultIdleMinutes"`
	LogRetentionDays   int              `json:"logRetentionDays"`
	Sandbox            SandboxLimits    `json:"sandbox"`
	AI                 AIProviderConfig `json:"ai"`
	// SecretProviders maps a provider name (the prefix in ${name:ref}) to its configuration.
	SecretProviders map[string]SecretProviderConfig `json:"secretProviders,omitempty"`
	// Registries are MCP Registry endpoints shown in the Explore screen. No omitempty: an empty
	// list must stay empty (a missing key means "use the defaults").
	Registries        []RegistryConfig `json:"registries"`
	SkillsDisabled    bool             `json:"skillsDisabled,omitempty"`
	AdminPasswordHash string           `json:"adminPasswordHash,omitempty"`
}

// DefaultSettings returns default application settings.
func DefaultSettings() AppSettings {
	return AppSettings{
		GatewayPort:        3847,
		AdminPort:          3848,
		AutoStart:          false,
		MinimizeToTray:     true,
		AutoBackoff:        true,
		Theme:              "light",
		Language:           "pt-BR",
		DefaultIdleMinutes: 15,
		LogRetentionDays:   30,
		Sandbox:            DefaultSandboxLimits(),
		Registries:         DefaultRegistries(),
		AI: AIProviderConfig{
			BaseURL: "https://api.openai.com/v1",
			Model:   "gpt-4o-mini",
		},
	}
}

// InstanceState describes runtime state of a managed instance.
type InstanceState string

const (
	StateOnline     InstanceState = "online"
	StateHibernated InstanceState = "hibernated"
	StateStarting   InstanceState = "starting"
	StateStopping   InstanceState = "stopping"
	StateOffline    InstanceState = "offline"
)

// InstanceStatus holds runtime telemetry for a single (server, instance).
type InstanceStatus struct {
	ServerName     string        `json:"serverName"`
	InstanceName   string        `json:"instanceName"`
	State          InstanceState `json:"state"`
	PID            int           `json:"pid,omitempty"`
	UptimeMs       int64         `json:"uptimeMs,omitempty"`
	RestartCount   int           `json:"restartCount"`
	LastError      string        `json:"lastError,omitempty"`
	MissingRuntime string        `json:"missingRuntime,omitempty"`
	LastUsedAt     *time.Time    `json:"lastUsedAt,omitempty"`
	ToolCount      int           `json:"toolCount"`
}

// ToolInfo describes an MCP tool exposed by a server.
type ToolInfo struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"inputSchema,omitempty"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
}

// ResourceInfo describes an MCP resource exposed by a server.
type ResourceInfo struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// PromptArgument describes a prompt parameter.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptInfo describes an MCP prompt exposed by a server.
type PromptInfo struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// ServerCatalog caches discovered capabilities for a server/instance.
type ServerCatalog struct {
	Tools       []ToolInfo     `json:"tools"`
	Resources   []ResourceInfo `json:"resources,omitempty"`
	Prompts     []PromptInfo   `json:"prompts,omitempty"`
	ServerName  string         `json:"serverName,omitempty"`
	Version     string         `json:"version,omitempty"`
	Description string         `json:"description,omitempty"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// SessionInfo tracks an active MCP client session on the Gateway.
type SessionInfo struct {
	ClientID    string    `json:"clientId"`
	ProfileName string    `json:"profileName"`
	ConnectedAt time.Time `json:"connectedAt"`
	RemoteAddr  string    `json:"remoteAddr,omitempty"`
}

// LogEntry represents an audit log record stored in SQLite.
type LogEntry struct {
	ID              string `json:"id"`
	Timestamp       string `json:"timestamp"`
	Type            string `json:"type"` // code_exec | search_tools | tool_call | connection | process | self_admin
	Profile         string `json:"profile,omitempty"`
	Server          string `json:"server,omitempty"`
	Instance        string `json:"instance,omitempty"`
	Tool            string `json:"tool,omitempty"`
	Event           string `json:"event,omitempty"`
	Result          string `json:"result,omitempty"` // success | error
	DurationMs      int64  `json:"durationMs,omitempty"`
	ClientID        string `json:"clientId,omitempty"`
	ParentID        string `json:"parentId,omitempty"`
	Details         string `json:"details,omitempty"`
	RequestPayload  string `json:"requestPayload,omitempty"`
	ResponsePayload string `json:"responsePayload,omitempty"`
}

// Workflow represents a saved reusable Code Mode script exposed as a virtual tool under `workflows.*`.
type Workflow struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Code        string         `json:"code"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	Profiles    []string       `json:"profiles,omitempty"` // empty = available to all profiles
	Tags        []string       `json:"tags,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"`
	UpdatedAt   time.Time      `json:"updatedAt,omitempty"`
}

// AllowsProfile reports whether w is exposed to profileName.
func (w Workflow) AllowsProfile(profileName string) bool {
	if len(w.Profiles) == 0 {
		return true
	}
	for _, p := range w.Profiles {
		if p == profileName {
			return true
		}
	}
	return false
}

// ToToolInfo converts a Workflow into a ToolInfo so it can be indexed and rendered by Code Mode.
func (w Workflow) ToToolInfo() ToolInfo {
	desc := w.Description
	if len(w.Tags) > 0 {
		if desc != "" {
			desc += " "
		}
		desc += "[" + joinTags(w.Tags) + "]"
	}
	return ToolInfo{
		Name:        w.Name,
		Description: desc,
		InputSchema: w.InputSchema,
	}
}

func joinTags(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	out := tags[0]
	for _, t := range tags[1:] {
		out += ", " + t
	}
	return out
}

// Skill represents a reusable procedural playbook stored as data-dir/skills/<name>/SKILL.md.
type Skill struct {
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	SourceURL   string    `json:"sourceUrl,omitempty"`
	Content     string    `json:"content"`
	Raw         string    `json:"raw,omitempty"`
	Profiles    []string  `json:"profiles,omitempty"` // empty = shared across all profiles
	Tags        []string  `json:"tags,omitempty"`
	Status      string    `json:"status,omitempty"` // "active" (default) | "draft"
	HasPrev     bool      `json:"hasPrev,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}

// IsActive reports whether the skill is active (approved) and visible to non-admin consumers.
func (s Skill) IsActive() bool {
	return s.Status == "" || s.Status == "active"
}

// AllowsProfile reports whether s is accessible by profileName.
func (s Skill) AllowsProfile(profileName string) bool {
	if len(s.Profiles) == 0 {
		return true
	}
	for _, p := range s.Profiles {
		if p == profileName {
			return true
		}
	}
	return false
}

func cloneMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
