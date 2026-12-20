package supervisor

import (
	"context"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/secrets"
)

// Secrets returns the vault reference resolver bound to the current settings.
func (s *Supervisor) Secrets() *secrets.Manager { return s.secrets }

// vaultString expands ${provider:ref} tokens in v. It runs after the legacy ${VAR} expansion so
// resolved secret values are never re-expanded.
func (s *Supervisor) vaultString(ctx context.Context, v string) (string, error) {
	return s.secrets.Expand(ctx, v)
}

func (s *Supervisor) vaultMap(ctx context.Context, m map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for k, v := range m {
		r, err := s.secrets.Expand(ctx, v)
		if err != nil {
			return nil, err
		}
		out[k] = r
	}
	return out, nil
}

func (s *Supervisor) vaultSlice(ctx context.Context, a []string) ([]string, error) {
	out := make([]string, len(a))
	for i, v := range a {
		r, err := s.secrets.Expand(ctx, v)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

// failStart records a start failure on the instance status (without any resolved secret value).
func (s *Supervisor) failStart(mi *managedInstance, err error) error {
	mi.mu.Lock()
	mi.status.State = domain.StateOffline
	mi.status.LastError = err.Error()
	mi.mu.Unlock()
	return err
}
