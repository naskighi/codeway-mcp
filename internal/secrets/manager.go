// Package secrets resolves ${provider:ref} references against external vaults
// (built-in Infisical client and a generic external-command provider).
//
// Plain ${VAR} references are NOT handled here by Expand: they keep their historical
// behavior (OS environment only) and are expanded by the supervisor. Resolve applies both.
package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

const (
	defaultCacheTTL = 5 * time.Minute
	// maxStale is how long a cached value may be served when the vault is unreachable.
	maxStale = time.Hour
)

// ErrUnsupported is returned by providers that cannot perform an operation (e.g. listing keys).
var ErrUnsupported = errors.New("operation not supported by this provider")

// ListResult holds both subfolders and secret key names in a folder.
type ListResult struct {
	Folders []string `json:"folders"`
	Keys    []string `json:"keys"`
}

// FolderLister is optionally implemented by providers that can list subfolders alongside keys.
type FolderLister interface {
	ListEntries(ctx context.Context, environment, path string) (ListResult, error)
}

// Provider is a source of secret values.
type Provider interface {
	// Get returns the secret value for a provider-specific reference.
	Get(ctx context.Context, ref string) (string, error)
	// List returns secret key names (never values) in a folder. May return ErrUnsupported.
	List(ctx context.Context, environment, path string) ([]string, error)
	// Test checks connectivity/credentials (or command availability) without reading a secret.
	Test(ctx context.Context) error
}

type providerEntry struct {
	sig string
	p   Provider
	ttl time.Duration
}

type cacheItem struct {
	value     string
	fetchedAt time.Time
}

type inflightGet struct {
	wg  sync.WaitGroup
	val string
	err error
}

// Manager builds providers from settings on demand and caches resolved values in memory only.
type Manager struct {
	cfg func() map[string]domain.SecretProviderConfig

	mu       sync.Mutex
	provs    map[string]*providerEntry
	cache    map[string]cacheItem
	inflight map[string]*inflightGet
}

// NewManager creates a Manager reading provider configuration lazily through cfg.
func NewManager(cfg func() map[string]domain.SecretProviderConfig) *Manager {
	return &Manager{
		cfg:      cfg,
		provs:    make(map[string]*providerEntry),
		cache:    make(map[string]cacheItem),
		inflight: make(map[string]*inflightGet),
	}
}

// provider returns the (possibly rebuilt) provider for name. Callers must hold m.mu.
func (m *Manager) provider(name string) (*providerEntry, error) {
	cfgs := m.cfg()
	pc, ok := cfgs[name]
	if !ok {
		return nil, fmt.Errorf("secret provider %q is not configured", name)
	}
	raw, _ := json.Marshal(pc)
	sig := string(raw)
	if e, ok := m.provs[name]; ok && e.sig == sig {
		return e, nil
	}
	var p Provider
	switch pc.Type {
	case domain.SecretProviderInfisical:
		p = newInfisical(pc)
	case domain.SecretProviderExec:
		p = newExec(pc)
	default:
		return nil, fmt.Errorf("secret provider %q has unknown type %q", name, pc.Type)
	}
	ttl := defaultCacheTTL
	if pc.CacheTTLSec > 0 {
		ttl = time.Duration(pc.CacheTTLSec) * time.Second
	}
	e := &providerEntry{sig: sig, p: p, ttl: ttl}
	m.provs[name] = e
	// Settings changed: drop cached values of this provider.
	prefix := name + "\x00"
	for k := range m.cache {
		if strings.HasPrefix(k, prefix) {
			delete(m.cache, k)
		}
	}
	return e, nil
}

func (m *Manager) entry(name string) (*providerEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.provider(name)
}

// Get resolves one reference of the named provider, using the in-memory cache.
// If the vault is unreachable and a value was cached less than one hour ago, that value is returned.
func (m *Manager) Get(ctx context.Context, name, ref string) (string, error) {
	e, err := m.entry(name)
	if err != nil {
		return "", err
	}
	key := name + "\x00" + ref
	m.mu.Lock()
	item, hit := m.cache[key]
	if hit && time.Since(item.fetchedAt) < e.ttl {
		m.mu.Unlock()
		return item.value, nil
	}
	if call, active := m.inflight[key]; active {
		m.mu.Unlock()
		call.wg.Wait()
		return call.val, call.err
	}
	call := &inflightGet{}
	call.wg.Add(1)
	m.inflight[key] = call
	m.mu.Unlock()

	val, err := e.p.Get(ctx, ref)
	if err != nil {
		if hit && time.Since(item.fetchedAt) < maxStale {
			val, err = item.value, nil
		} else {
			err = fmt.Errorf("secret ${%s:%s}: %w", name, ref, err)
		}
	} else {
		m.mu.Lock()
		m.cache[key] = cacheItem{value: val, fetchedAt: time.Now()}
		m.mu.Unlock()
	}

	m.mu.Lock()
	delete(m.inflight, key)
	m.mu.Unlock()
	call.val, call.err = val, err
	call.wg.Done()
	return val, err
}

// Test checks the named provider.
func (m *Manager) Test(ctx context.Context, name string) error {
	e, err := m.entry(name)
	if err != nil {
		return err
	}
	return e.p.Test(ctx)
}

// List returns key names in a folder of the named provider. Empty environment uses the provider default.
func (m *Manager) List(ctx context.Context, name, environment, path string) ([]string, error) {
	e, err := m.entry(name)
	if err != nil {
		return nil, err
	}
	return e.p.List(ctx, environment, path)
}

// ListEntries returns subfolders and key names in a folder of the named provider.
func (m *Manager) ListEntries(ctx context.Context, name, environment, path string) (ListResult, error) {
	e, err := m.entry(name)
	if err != nil {
		return ListResult{}, err
	}
	if fl, ok := e.p.(FolderLister); ok {
		return fl.ListEntries(ctx, environment, path)
	}
	keys, err := e.p.List(ctx, environment, path)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{Folders: []string{}, Keys: keys}, nil
}

// HasRefs reports whether s contains a ${provider:ref} token.
func HasRefs(s string) bool { return domain.ContainsVaultRef(s) }

// Expand replaces every ${provider:ref} token in s. Plain ${VAR} tokens are left untouched.
// Any failure (unknown provider, missing secret, vault down) returns an error: no empty fallback.
func (m *Manager) Expand(ctx context.Context, s string) (string, error) {
	if !strings.Contains(s, "${") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == '$' && s[i+1] == '{' {
			if end := strings.IndexByte(s[i+2:], '}'); end > 0 {
				inner := s[i+2 : i+2+end]
				if domain.IsVaultRefToken(inner) {
					c := strings.IndexByte(inner, ':')
					val, err := m.Get(ctx, inner[:c], inner[c+1:])
					if err != nil {
						return "", err
					}
					b.WriteString(val)
				} else {
					b.WriteString(s[i : i+2+end+1])
				}
				i += 2 + end + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), nil
}

// Resolve expands plain ${VAR} against the OS environment (missing = empty, as before)
// and then every ${provider:ref} against the vaults. Use it for values read outside the supervisor.
func (m *Manager) Resolve(ctx context.Context, s string) (string, error) {
	return m.Expand(ctx, ExpandOSEnv(s))
}

// ExpandOSEnv replaces ${VAR} from the OS environment. Tokens containing ':' (vault references)
// are kept verbatim. A missing variable expands to an empty string. Bare $VAR is left untouched.
func ExpandOSEnv(s string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == '$' && s[i+1] == '{' {
			if end := strings.IndexByte(s[i+2:], '}'); end > 0 {
				key := s[i+2 : i+2+end]
				if domain.IsVaultRefToken(key) {
					b.WriteString(s[i : i+2+end+1])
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
