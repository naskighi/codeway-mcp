package codemode

import (
	"context"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestWorkflows_ExecuteSearchIsolationAndMaxDepth(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sup := supervisor.New(store, nil)
	defer sup.Shutdown()

	if err := store.SaveWorkflows([]domain.Workflow{
		{
			Name:        "greet",
			Description: "Returns a greeting for the given name",
			Code:        `return { message: "hello " + (args.name || "world") };`,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:     "secret_wf",
			Code:     `return "secret";`,
			Profiles: []string{"admin-only"},
		},
		{
			Name: "loop_wf",
			Code: `return await workflows.loop_wf({});`,
		},
	}); err != nil {
		t.Fatal(err)
	}

	devProfile := domain.Profile{Name: "dev", Access: map[string]domain.ProfileServerAccess{}}

	// 1. Discovery in search_tools exposes allowed workflows and hides restricted ones
	sr := SearchTools(store, sup, devProfile, "*", "", 20)
	if !strings.Contains(sr.Signatures, "declare namespace workflows") || !strings.Contains(sr.Signatures, "function greet") {
		t.Fatalf("expected greet workflow in search_tools signatures, got:\n%s", sr.Signatures)
	}
	if strings.Contains(sr.Signatures, "secret_wf") {
		t.Fatalf("expected secret_wf to be hidden from profile dev, got:\n%s", sr.Signatures)
	}

	sb := NewSandbox(store, sup, nil)

	// 2. Execution passes args cleanly and returns value
	res, err := sb.Execute(context.Background(), devProfile, ExecRequest{
		Code: `return await workflows.greet({ name: "Codeway" });`,
	})
	if err != nil {
		t.Fatalf("workflow execution failed: %v", err)
	}
	m, ok := res.Value.(map[string]any)
	if !ok || m["message"] != "hello Codeway" {
		t.Fatalf("unexpected workflow result: %#v", res.Value)
	}

	// 3. Profile isolation blocks direct mcp.call to unauthorized workflow
	_, err = sb.Execute(context.Background(), devProfile, ExecRequest{
		Code: `return await mcp.call("workflows", "secret_wf", {});`,
	})
	if err == nil || !strings.Contains(err.Error(), "ACCESS_DENIED") {
		t.Fatalf("expected ACCESS_DENIED for secret_wf, got: %v", err)
	}

	// 4. Recursion guard stops infinite loop
	_, err = sb.Execute(context.Background(), devProfile, ExecRequest{
		Code: `return await workflows.loop_wf({});`,
	})
	if err == nil || !strings.Contains(err.Error(), "WORKFLOW_MAX_DEPTH") {
		t.Fatalf("expected WORKFLOW_MAX_DEPTH for recursive workflow, got: %v", err)
	}
}
