package adminapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInjectClientConfig_CreatesBackupAndPreservesExisting(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mcp.json")

	initial := `{
  "mcpServers": {
    "existing-srv": {
      "command": "npx",
      "args": ["-y", "some-mcp"]
    }
  },
  "extraSetting": true
}`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	bakPath, err := injectClientConfig(cfgPath, "mcpServers", "cursor", "dev", "http", 3847)
	if err != nil {
		t.Fatalf("injectClientConfig failed: %v", err)
	}
	if bakPath != cfgPath+".bak" {
		t.Fatalf("unexpected backup path: %q", bakPath)
	}
	if _, err := os.Stat(bakPath); err != nil {
		t.Fatalf("expected backup file at %q: %v", bakPath, err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["extraSetting"] != true {
		t.Fatalf("expected extraSetting to be preserved")
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["existing-srv"]; !ok {
		t.Fatalf("expected existing-srv to be preserved")
	}
	cw, ok := servers["codeway-dev"].(map[string]any)
	if !ok {
		t.Fatalf("expected codeway-dev entry")
	}
	if cw["type"] != "streamable-http" || cw["url"] != "http://127.0.0.1:3847/mcp/dev" {
		t.Fatalf("unexpected injected entry: %#v", cw)
	}
	if !isProfileConnectedInFile(cfgPath, "mcpServers", "dev") {
		t.Fatalf("expected isProfileConnectedInFile to return true")
	}
}

func TestInjectClientConfig_VSCodeServersKey(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "User", "mcp.json")

	bakPath, err := injectClientConfig(cfgPath, "servers", "vscode", "default", "http", 3847)
	if err != nil {
		t.Fatalf("injectClientConfig failed: %v", err)
	}
	if bakPath != "" {
		t.Fatalf("expected empty backup path on new file, got %q", bakPath)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["servers"].(map[string]any)
	cw := servers["codeway-default"].(map[string]any)
	if cw["type"] != "http" || cw["url"] != "http://127.0.0.1:3847/mcp/default" {
		t.Fatalf("unexpected vscode entry: %#v", cw)
	}
}
