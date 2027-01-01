package codemode

import (
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestRenderServerSignatureFull_IncludesResourcesAndPrompts(t *testing.T) {
	sig := RenderServerSignatureFull(
		"docs",
		"Documentation MCP server",
		[]InstanceSummary{{Name: "default", State: domain.StateOnline}},
		[]domain.ToolInfo{{Name: "search_docs", Description: "Search documentation"}},
		[]domain.ResourceInfo{{
			URI:         "docs://api-reference",
			Name:        "API Reference",
			Description: "OpenAPI specification",
			MimeType:    "application/json",
		}},
		[]domain.PromptInfo{{
			Name:        "summarize_page",
			Description: "Summarize a docs page",
			Arguments: []domain.PromptArgument{
				{Name: "url", Required: true},
				{Name: "lang", Required: false},
			},
		}},
	)

	for _, want := range []string{
		"function search_docs",
		"docs://api-reference",
		"function $readResource(uri: string): Promise<any>;",
		"summarize_page",
		"url: string; lang?: string",
		"function $getPrompt(name: string, args?: Record<string, string>): Promise<any>;",
	} {
		if !strings.Contains(sig, want) {
			t.Fatalf("expected signature to contain %q, got:\n%s", want, sig)
		}
	}
}
