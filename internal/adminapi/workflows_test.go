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

func TestWorkflowsCRUDAndRun(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.SaveProfiles([]domain.Profile{{Name: "default", Access: map[string]domain.ProfileServerAccess{}}})
	sup := supervisor.New(store, nil)
	defer sup.Shutdown()
	gw := gateway.New(store, sup, nil)
	srv := New(store, sup, nil, gw, nil)
	h := srv.Handler()

	// Create
	body, _ := json.Marshal(domain.Workflow{
		Name:        "double",
		Description: "Doubles a number",
		Code:        "return { out: (args.n || 0) * 2 };",
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/workflows", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusCreated {
		t.Fatalf("POST /api/workflows status=%d body=%s", rw.Code, rw.Body.String())
	}

	// Run
	runBody := `{"profile":"default","args":{"n":21}}`
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3848/api/workflows/double/run", bytes.NewBufferString(runBody))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	rw = httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("POST /api/workflows/double/run status=%d body=%s", rw.Code, rw.Body.String())
	}
	var out struct {
		Value map[string]any `json:"value"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Value["out"] != float64(42) {
		t.Fatalf("expected out=42, got %#v", out.Value)
	}

	// Delete
	req = httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:3848/api/workflows/double", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rw = httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/workflows/double status=%d", rw.Code)
	}
}
