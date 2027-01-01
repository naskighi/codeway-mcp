package adminapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestSkillsAPI_CRUDAndGlobalDisable(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sup := supervisor.New(store, nil)
	defer sup.Shutdown()
	gw := gateway.New(store, sup, nil)
	srv := New(store, sup, nil, gw, nil)
	h := srv.Handler()

	// Create skill
	body, _ := json.Marshal(domain.Skill{
		Name:        "git-release",
		Description: "How to release",
		Content:     "# Git Release\nTag and push.",
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/skills", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusCreated {
		t.Fatalf("POST /api/skills status=%d body=%s", rw.Code, rw.Body.String())
	}

	// Disable Skills globally -> returns 403
	st := store.GetSettings()
	st.SkillsDisabled = true
	if err := store.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3848/api/skills", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rw = httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when skillsDisabled=true, got %d body=%s", rw.Code, rw.Body.String())
	}
}
