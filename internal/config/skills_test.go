package config

import (
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestSkills_SaveParseRollbackAndPathTraversal(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Reject path traversal
	if _, err := store.SaveSkill(domain.Skill{Name: "../evil", Content: "bad"}); err == nil {
		t.Fatalf("expected error for invalid slug")
	}

	// Save v1
	v1, err := store.SaveSkill(domain.Skill{
		Name:        "debug-sql",
		Description: "How to debug SQL",
		Content:     "# Debug SQL v1",
		Profiles:    []string{"kiro-cogna"},
		Tags:        []string{"sql", "debug"},
		Status:      "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	if v1.HasPrev {
		t.Fatalf("expected HasPrev=false on first save")
	}
	if !v1.AllowsProfile("kiro-cogna") || v1.AllowsProfile("other") {
		t.Fatalf("unexpected profile scoping")
	}

	// Save v2 (draft) -> creates SKILL.prev.md
	v2, err := store.SaveSkill(domain.Skill{
		Name:        "debug-sql",
		Description: "Updated",
		Content:     "# Debug SQL v2",
		Status:      "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !v2.HasPrev || v2.Status != "draft" {
		t.Fatalf("expected HasPrev=true and status=draft, got %+v", v2)
	}

	// Restore previous version
	restored, err := store.RestorePrevSkill("debug-sql")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Content != "# Debug SQL v1" || restored.Status != "active" {
		t.Fatalf("unexpected restored skill: %+v", restored)
	}
}
