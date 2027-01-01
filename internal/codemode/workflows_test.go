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

func TestWorkflows_AllowWorkflowWriteToggle(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	sup := supervisor.New(store, nil)
	defer sup.Shutdown()

	adminNoWF := domain.Profile{
		Name:               "admin-no-wf",
		SelfManagement:     domain.SelfMgmtAdmin,
		AllowWorkflowWrite: false,
	}
	adminWithWF := domain.Profile{
		Name:               "admin-with-wf",
		SelfManagement:     domain.SelfMgmtAdmin,
		AllowWorkflowWrite: true,
	}

	// Hidden in tool list when disabled, visible when enabled
	srOff := SearchTools(store, sup, adminNoWF, "save_workflow", "codeway_mcp", 20)
	if strings.Contains(srOff.Signatures, "save_workflow") {
		t.Fatalf("expected save_workflow hidden when allowWorkflowWrite=false")
	}
	srOn := SearchTools(store, sup, adminWithWF, "save_workflow", "codeway_mcp", 20)
	if !strings.Contains(srOn.Signatures, "save_workflow") {
		t.Fatalf("expected save_workflow visible when allowWorkflowWrite=true")
	}

	// Blocked at execution time when disabled
	if _, err := ExecuteSelfAdmin(context.Background(), store, sup, nil, adminNoWF, "save_workflow", map[string]any{
		"name": "wf1",
		"code": "return 1;",
	}); err == nil || !strings.Contains(err.Error(), "ACCESS_DENIED") {
		t.Fatalf("expected ACCESS_DENIED when allowWorkflowWrite=false, got: %v", err)
	}

	// Allowed when enabled
	if _, err := ExecuteSelfAdmin(context.Background(), store, sup, nil, adminWithWF, "save_workflow", map[string]any{
		"name": "wf1",
		"code": "return 1;",
	}); err != nil {
		t.Fatalf("expected save_workflow to succeed when allowWorkflowWrite=true, got: %v", err)
	}
}

func TestWorkflows_AutoDestructureParamsAndDefaults(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sup := supervisor.New(store, nil)
	defer sup.Shutdown()

	if err := store.SaveWorkflows([]domain.Workflow{
		{
			Name: "report",
			Code: `return { team, days, rawTeam: args.team };`,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"team":    map[string]any{"type": "string"},
					"days":    map[string]any{"type": "integer", "default": 7},
					"console": map[string]any{"type": "string"}, // reserved: must be ignored
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	sb := NewSandbox(store, sup, nil)
	prof := domain.Profile{Name: "dev", Access: map[string]domain.ProfileServerAccess{}}
	res, err := sb.Execute(context.Background(), prof, ExecRequest{
		Code: `return await workflows.report({ team: "core" });`,
	})
	if err != nil {
		t.Fatalf("execution failed: %v", err)
	}
	m, ok := res.Value.(map[string]any)
	if !ok || m["team"] != "core" || m["days"] != int64(7) || m["rawTeam"] != "core" {
		t.Fatalf("unexpected result: %#v", res.Value)
	}
}
