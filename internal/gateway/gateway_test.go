package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

func TestGateway_InitializeAndResourcesPromptsList(t *testing.T) {
	tmp := t.TempDir()
	store := config.NewStore(tmp + "/cfg")
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := supervisor.New(store, logs)
	defer sup.Shutdown()

	_ = store.SaveServers([]domain.ServerConfig{
		{Name: "docs", Description: "Docs server", Command: "mock"},
		{Name: "hidden", Description: "Blocked server", Command: "mock"},
	})
	_ = store.SaveCatalog("docs", "default", domain.ServerCatalog{
		Resources: []domain.ResourceInfo{
			{URI: "docs://readme", Name: "README", MimeType: "text/markdown"},
		},
		Prompts: []domain.PromptInfo{
			{Name: "summarize", Description: "Summarize doc"},
		},
	})
	_ = store.SaveCatalog("hidden", "default", domain.ServerCatalog{
		Resources: []domain.ResourceInfo{
			{URI: "secret://keys", Name: "Keys"},
		},
		Prompts: []domain.PromptInfo{
			{Name: "dump", Description: "Dump"},
		},
	})
	sup.SyncFromConfig()

	prof := domain.Profile{
		Name: "dev",
		Access: map[string]domain.ProfileServerAccess{
			"docs": {Enabled: true},
		},
	}

	gw := New(store, sup, logs)

	initRes, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "initialize"})
	if rpcErr != nil {
		t.Fatalf("initialize error: %+v", rpcErr)
	}
	initBytes, _ := json.Marshal(initRes)
	var initMap map[string]any
	_ = json.Unmarshal(initBytes, &initMap)
	caps := initMap["capabilities"].(map[string]any)
	if caps["resources"] == nil || caps["prompts"] == nil {
		t.Fatalf("expected resources and prompts capabilities, got: %+v", caps)
	}

	resList, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "resources/list"})
	if rpcErr != nil {
		t.Fatalf("resources/list error: %+v", rpcErr)
	}
	resBytes, _ := json.Marshal(resList)
	var resMap struct {
		Resources []domain.ResourceInfo `json:"resources"`
	}
	_ = json.Unmarshal(resBytes, &resMap)
	if len(resMap.Resources) != 1 || resMap.Resources[0].URI != "docs://readme" {
		t.Fatalf("expected only authorized docs://readme resource, got: %+v", resMap.Resources)
	}

	prList, rpcErr := gw.dispatchRPC(context.Background(), prof, mcpproto.RPCRequest{Method: "prompts/list"})
	if rpcErr != nil {
		t.Fatalf("prompts/list error: %+v", rpcErr)
	}
	prBytes, _ := json.Marshal(prList)
	var prMap struct {
		Prompts []domain.PromptInfo `json:"prompts"`
	}
	_ = json.Unmarshal(prBytes, &prMap)
	if len(prMap.Prompts) != 1 || prMap.Prompts[0].Name != "docs/summarize" {
		t.Fatalf("expected only authorized docs/summarize prompt, got: %+v", prMap.Prompts)
	}
}
