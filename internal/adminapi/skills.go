package adminapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/naskighi/codeway-mcp/internal/aiextract"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

// SkillExportTarget describes a local client directory where SKILL.md files can be exported.
type SkillExportTarget struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseDir  string `json:"baseDir"`
	Detected bool   `json:"detected"`
}

func knownSkillExportTargets() []SkillExportTarget {
	home, _ := os.UserHomeDir()
	specs := []struct {
		id      string
		name    string
		baseDir string
	}{
		{id: "antigravity", name: "Antigravity", baseDir: filepath.Join(home, ".gemini", "antigravity", "skills")},
		{id: "claude-code", name: "Claude Code", baseDir: filepath.Join(home, ".claude", "skills")},
		{id: "cursor", name: "Cursor", baseDir: filepath.Join(home, ".cursor", "skills")},
		{id: "agents", name: "Global .agents", baseDir: filepath.Join(home, ".agents", "skills")},
	}
	out := make([]SkillExportTarget, 0, len(specs))
	for _, sp := range specs {
		if home == "" {
			continue
		}
		_, err1 := os.Stat(sp.baseDir)
		_, err2 := os.Stat(filepath.Dir(sp.baseDir))
		out = append(out, SkillExportTarget{
			ID:       sp.id,
			Name:     sp.name,
			BaseDir:  sp.baseDir,
			Detected: err1 == nil || err2 == nil,
		})
	}
	return out
}

func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	if s.store.GetSettings().SkillsDisabled {
		writeErr(w, http.StatusForbidden, "SKILLS_DISABLED", "Skills feature is disabled globally in Settings")
		return
	}
	switch r.Method {
	case http.MethodGet:
		sks := s.store.GetSkills()
		if sks == nil {
			sks = []domain.Skill{}
		}
		writeJSON(w, http.StatusOK, sks)

	case http.MethodPost:
		var sk domain.Skill
		if err := json.NewDecoder(r.Body).Decode(&sk); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		sk.Name = strings.TrimSpace(sk.Name)
		if err := domain.ValidateSlug(sk.Name); err != nil {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if strings.TrimSpace(sk.Content) == "" {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", "Skill content cannot be empty")
			return
		}
		if sk.Status != "draft" && sk.Status != "active" {
			sk.Status = "active"
		}
		saved, err := s.store.SaveSkill(sk)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, saved)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET or POST required")
	}
}

func (s *Server) handleSkillByName(w http.ResponseWriter, r *http.Request) {
	if s.store.GetSettings().SkillsDisabled {
		writeErr(w, http.StatusForbidden, "SKILLS_DISABLED", "Skills feature is disabled globally in Settings")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/skills/"), "/")
	if rest == "" {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Skill name required")
		return
	}
	if rest == "export-targets" {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
			return
		}
		writeJSON(w, http.StatusOK, knownSkillExportTargets())
		return
	}
	if rest == "extract-url" {
		s.handleSkillExtractURL(w, r)
		return
	}

	parts := strings.Split(rest, "/")
	name := parts[0]

	if len(parts) == 2 && parts[1] == "restore" {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
			return
		}
		restored, err := s.store.RestorePrevSkill(name)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "RESTORE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, restored)
		return
	}

	if len(parts) == 2 && parts[1] == "export" {
		s.handleSkillExport(w, r, name)
		return
	}

	if len(parts) > 1 {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Unknown skill sub-route")
		return
	}

	switch r.Method {
	case http.MethodGet:
		sk, ok := s.store.GetSkill(name)
		if !ok {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "Skill not found")
			return
		}
		writeJSON(w, http.StatusOK, sk)

	case http.MethodPut:
		var sk domain.Skill
		if err := json.NewDecoder(r.Body).Decode(&sk); err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		sk.Name = name
		if strings.TrimSpace(sk.Content) == "" {
			writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", "Skill content cannot be empty")
			return
		}
		if sk.Status != "draft" && sk.Status != "active" {
			sk.Status = "active"
		}
		saved, err := s.store.SaveSkill(sk)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)

	case http.MethodDelete:
		if err := s.store.DeleteSkill(name); err != nil {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET, PUT or DELETE required")
	}
}

func (s *Server) handleSkillExtractURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	var body struct {
		URL     string `json:"url"`
		Name    string `json:"name"`
		Install bool   `json:"install"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	aiCfg := s.store.GetSettings().AI
	resolvedKey, keyErr := s.sup.Secrets().Resolve(r.Context(), aiCfg.APIKey)
	if keyErr != nil {
		writeErr(w, http.StatusBadGateway, "SECRET_RESOLUTION_FAILED", keyErr.Error())
		return
	}
	aiCfg.APIKey = resolvedKey

	sk, err := aiextract.ExtractSkillFromURL(r.Context(), aiCfg, body.URL)
	if err != nil {
		code := "AI_EXTRACT_ERROR"
		if strings.Contains(err.Error(), "AI_NOT_CONFIGURED") {
			code = "AI_NOT_CONFIGURED"
		}
		writeErr(w, http.StatusBadRequest, code, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) != "" {
		sk.Name = strings.TrimSpace(body.Name)
	}
	if err := domain.ValidateSlug(sk.Name); err != nil {
		writeErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if !body.Install {
		writeJSON(w, http.StatusOK, map[string]any{"skill": sk, "installed": false})
		return
	}
	saved, err := s.store.SaveSkill(sk)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "PERSISTENCE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"skill": saved, "installed": true})
}

func (s *Server) handleSkillExport(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	sk, ok := s.store.GetSkill(name)
	if !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Skill not found")
		return
	}
	var body struct {
		TargetID string `json:"targetId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	var target *SkillExportTarget
	targets := knownSkillExportTargets()
	for i := range targets {
		if targets[i].ID == body.TargetID {
			target = &targets[i]
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusBadRequest, "UNKNOWN_TARGET", fmt.Sprintf("Unknown export target %q", body.TargetID))
		return
	}
	destDir := filepath.Join(target.BaseDir, sk.Name)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "EXPORT_ERROR", err.Error())
		return
	}
	destPath := filepath.Join(destDir, "SKILL.md")
	var backupPath string
	if existing, err := os.ReadFile(destPath); err == nil {
		bak := destPath + ".bak"
		if wErr := os.WriteFile(bak, existing, 0o600); wErr == nil {
			backupPath = bak
		}
	}
	if err := os.WriteFile(destPath, []byte(sk.Raw), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, "EXPORT_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"targetId":   target.ID,
		"destPath":   destPath,
		"backupPath": backupPath,
	})
}
