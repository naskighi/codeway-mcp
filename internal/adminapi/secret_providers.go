package adminapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/secrets"
)

// maskSecretProviders returns a copy of m with credentials masked (pure ${...} references stay in clear).
func maskSecretProviders(m map[string]domain.SecretProviderConfig) map[string]domain.SecretProviderConfig {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]domain.SecretProviderConfig, len(m))
	for name, p := range m {
		p.ClientID = domain.MaskSecretValue(p.ClientID)
		p.ClientSecret = domain.MaskSecretValue(p.ClientSecret)
		p.Args = append([]string(nil), p.Args...)
		out[name] = p
	}
	return out
}

// restoreMaskedProviderSecrets replaces MaskedSecret placeholders in incoming by the stored values.
func restoreMaskedProviderSecrets(incoming, prev map[string]domain.SecretProviderConfig) {
	for name, p := range incoming {
		old, ok := prev[name]
		if !ok {
			continue
		}
		if p.ClientID == MaskedSecret {
			p.ClientID = old.ClientID
		}
		if p.ClientSecret == MaskedSecret {
			p.ClientSecret = old.ClientSecret
		}
		incoming[name] = p
	}
}

// handleSecretProviderAction serves:
//
//	POST /api/secret-providers/{name}/test   -> {"ok":bool,"error":"..."}
//	GET  /api/secret-providers/{name}/keys?env=&path=  -> {"keys":[...]} (names only, never values)
func (s *Server) handleSecretProviderAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/secret-providers/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "unknown secret provider route")
		return
	}
	name, action := parts[0], parts[1]
	if err := domain.ValidateSlug(name); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_NAME", err.Error())
		return
	}
	if _, ok := s.store.GetSettings().SecretProviders[name]; !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "secret provider not configured: "+name)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	mgr := s.sup.Secrets()

	switch {
	case action == "test" && r.Method == http.MethodPost:
		if err := mgr.Test(ctx, name); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case action == "keys" && r.Method == http.MethodGet:
		res, err := mgr.ListEntries(ctx, name, r.URL.Query().Get("env"), r.URL.Query().Get("path"))
		if errors.Is(err, secrets.ErrUnsupported) {
			writeErr(w, http.StatusNotImplemented, "UNSUPPORTED", "this provider cannot list keys")
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadGateway, "PROVIDER_ERROR", err.Error())
			return
		}
		if res.Keys == nil {
			res.Keys = []string{}
		}
		if res.Folders == nil {
			res.Folders = []string{}
		}
		writeJSON(w, http.StatusOK, res)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "unsupported method for this action")
	}
}
