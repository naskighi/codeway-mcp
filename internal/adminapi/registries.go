package adminapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/registry"
)

func (s *Server) registryClient() *registry.Client {
	s.regOnce.Do(func() {
		s.reg = registry.NewClient(func(ctx context.Context, v string) (string, error) {
			return s.sup.Secrets().Resolve(ctx, v)
		})
	})
	return s.reg
}

func maskRegistries(list []domain.RegistryConfig) []domain.RegistryConfig {
	if list == nil {
		return nil
	}
	out := make([]domain.RegistryConfig, len(list))
	for i, r := range list {
		if len(r.Headers) > 0 {
			h := make(map[string]string, len(r.Headers))
			for k, v := range r.Headers {
				h[k] = domain.MaskSecretValue(v)
			}
			r.Headers = h
		}
		out[i] = r
	}
	return out
}

// restoreRegistrySettings keeps the stored list when the client omits it and restores masked header values.
func restoreRegistrySettings(cfg *domain.AppSettings, prev domain.AppSettings) {
	if cfg.Registries == nil {
		cfg.Registries = prev.Registries
		return
	}
	byID := make(map[string]domain.RegistryConfig, len(prev.Registries))
	for _, r := range prev.Registries {
		byID[r.ID] = r
	}
	for i, r := range cfg.Registries {
		old, ok := byID[r.ID]
		if !ok {
			continue
		}
		for k, v := range r.Headers {
			if v == MaskedSecret {
				if ov, ok := old.Headers[k]; ok {
					cfg.Registries[i].Headers[k] = ov
				}
			}
		}
	}
}

func (s *Server) findRegistry(id string) (domain.RegistryConfig, bool) {
	for _, r := range s.store.GetSettings().Registries {
		if r.ID == id {
			return r, true
		}
	}
	return domain.RegistryConfig{}, false
}

// handleRegistries serves:
//
//	GET  /api/registries/{id}/servers?search=&cursor=&limit=   list (latest versions)
//	GET  /api/registries/{id}/server?name=&version=            detail + install options
//	POST /api/registries/{id}/test                             connectivity / format check
func (s *Server) handleRegistries(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/registries/"), "/"), "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "unknown registry route")
		return
	}
	id, action := parts[0], parts[1]
	reg, ok := s.findRegistry(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "registry not configured: "+id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	c := s.registryClient()
	q := r.URL.Query()

	switch {
	case action == "servers" && r.Method == http.MethodGet:
		if reg.Disabled {
			writeErr(w, http.StatusConflict, "REGISTRY_DISABLED", "registry is disabled: "+id)
			return
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err := c.List(ctx, reg, q.Get("search"), q.Get("cursor"), limit)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "REGISTRY_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, page)
	case action == "server" && r.Method == http.MethodGet:
		d, err := c.Get(ctx, reg, q.Get("name"), q.Get("version"))
		if err != nil {
			writeErr(w, http.StatusBadGateway, "REGISTRY_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, d)
	case action == "test" && r.Method == http.MethodPost:
		if err := c.Test(ctx, reg); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "unsupported method for this action")
	}
}
