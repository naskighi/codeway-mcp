package config

import (
	"testing"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestStoreAndMultiInstanceResolution(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	defer st.Close()

	srv := domain.ServerConfig{
		Name:    "sqlserver",
		Command: "mockmcp",
		Env:     map[string]string{"SHARED": "1"},
		Instances: []domain.InstanceConfig{
			{Name: "banco-a", Description: "Banco A", Env: map[string]string{"INSTANCE_DB_NAME": "banco_a"}},
			{Name: "banco-b", Description: "Banco B", Env: map[string]string{"INSTANCE_DB_NAME": "banco_b"}},
		},
	}
	if err := st.SaveServers([]domain.ServerConfig{srv}); err != nil {
		t.Fatalf("SaveServers: %v", err)
	}

	effs := srv.ResolveInstances(900)
	if len(effs) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(effs))
	}
	if effs[0].Env["SHARED"] != "1" || effs[0].Env["INSTANCE_DB_NAME"] != "banco_a" {
		t.Fatalf("unexpected merged env: %+v", effs[0].Env)
	}

	// Single implicit default instance when Instances is empty
	simple := domain.ServerConfig{Name: "fs", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem"}}
	defEff := simple.ResolveInstances(900)
	if len(defEff) != 1 || defEff[0].InstanceName != "default" || !defEff[0].IsDefault {
		t.Fatalf("expected implicit default instance, got %+v", defEff)
	}
}

func TestParseFlexibleImport(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		single string
		want  int
	}{
		{
			name: "mcpServers wrapper with markdown fence and trailing comma",
			raw:  "```json\n{\n  \"mcpServers\": {\n    \"github\": {\n      \"command\": \"npx\",\n      \"args\": [\"-y\", \"@modelcontextprotocol/server-github\",],\n    },\n  }\n}\n```",
			want: 1,
		},
		{
			name: "serverUrl alias",
			raw:  `{"remote-hub": {"serverUrl": "http://localhost:9000/mcp"}}`,
			want: 1,
		},
		{
			name:   "single unnamed server",
			raw:    `{"command": "uvx", "args": ["mcp-server-sqlite"]}`,
			single: "sqlite-local",
			want:   1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseFlexibleImport(tc.raw, tc.single)
			if err != nil {
				t.Fatalf("ParseFlexibleImport failed: %v", err)
			}
			if len(got) != tc.want {
				t.Fatalf("expected %d servers, got %d", tc.want, len(got))
			}
		})
	}
}
