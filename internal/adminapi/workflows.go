package adminapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/codemode"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

func (s *Server) handleWorkflows(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		wfs := s.store.GetWorkflows()
		if wfs == nil {
			wfs = []domain.Workflow{}
		}
		writeJSON(w, http.StatusOK, wfs)

	case http.MethodPost:
		var wf domain.Workflow
		if err := json.NewDecoder(r.Body).Decode(&wf); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		wf.Name = strings.TrimSpace(wf.Name)
		if err := domain.ValidateSlug(wf.Name); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if strings.TrimSpace(wf.Code) == "" {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", "Workflow code cannot be empty")
			return
		}
		wf.UpdatedAt = time.Now().UTC()
		if err := s.store.UpdateWorkflows(func(wfs []domain.Workflow) ([]domain.Workflow, error) {
			for i := range wfs {
				if wfs[i].Name == wf.Name {
					wfs[i] = wf
					return wfs, nil
				}
			}
			return append(wfs, wf), nil
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, wf)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or POST required")
	}
}

func (s *Server) handleWorkflowByName(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/workflows/"), "/")
	if rest == "" {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Workflow name required")
		return
	}
	parts := strings.Split(rest, "/")
	name := parts[0]

	if len(parts) == 2 && parts[1] == "run" {
		s.handleWorkflowRun(w, r, name)
		return
	}
	if len(parts) > 1 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Unknown workflow sub-route")
		return
	}

	switch r.Method {
	case http.MethodGet:
		wf, ok := s.store.GetWorkflow(name)
		if !ok {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Workflow not found")
			return
		}
		writeJSON(w, http.StatusOK, wf)

	case http.MethodPut:
		var wf domain.Workflow
		if err := json.NewDecoder(r.Body).Decode(&wf); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		wf.Name = name
		if strings.TrimSpace(wf.Code) == "" {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", "Workflow code cannot be empty")
			return
		}
		wf.UpdatedAt = time.Now().UTC()
		found := false
		if err := s.store.UpdateWorkflows(func(wfs []domain.Workflow) ([]domain.Workflow, error) {
			for i := range wfs {
				if wfs[i].Name == name {
					wfs[i] = wf
					found = true
					return wfs, nil
				}
			}
			return wfs, nil
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Workflow not found")
			return
		}
		writeJSON(w, http.StatusOK, wf)

	case http.MethodDelete:
		found := false
		if err := s.store.UpdateWorkflows(func(wfs []domain.Workflow) ([]domain.Workflow, error) {
			next := make([]domain.Workflow, 0, len(wfs))
			for _, wf := range wfs {
				if wf.Name == name {
					found = true
					continue
				}
				next = append(next, wf)
			}
			return next, nil
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Workflow not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET, PUT or DELETE required")
	}
}

func (s *Server) handleWorkflowRun(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	wf, ok := s.store.GetWorkflow(name)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Workflow not found")
		return
	}
	var body struct {
		Profile   string         `json:"profile"`
		Args      map[string]any `json:"args"`
		TimeoutMs int            `json:"timeoutMs"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	var prof domain.Profile
	if strings.TrimSpace(body.Profile) != "" {
		var found bool
		prof, found = s.store.GetProfile(body.Profile)
		if !found {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
			return
		}
	} else {
		profs := s.store.GetProfiles()
		if len(profs) > 0 {
			prof = profs[0]
		} else {
			prof = domain.Profile{Name: "default", Access: map[string]domain.ProfileServerAccess{}}
		}
	}
	if !wf.AllowsProfile(prof.Name) {
		writeErr(w, http.StatusForbidden, "ACCESS_DENIED", "Workflow is not allowed for this profile")
		return
	}
	wfArgs := body.Args
	if wfArgs == nil {
		wfArgs = map[string]any{}
	}
	res, err := s.sandbox.Execute(r.Context(), prof, codemode.ExecRequest{
		Code:      codemode.WrapWorkflowCode(wf.Code, wf.InputSchema),
		TimeoutMs: body.TimeoutMs,
		Args:      wfArgs,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  map[string]string{"code": "EXEC_ERROR", "message": err.Error()},
			"result": res,
		})
		return
	}
	writeJSON(w, http.StatusOK, res)
}
