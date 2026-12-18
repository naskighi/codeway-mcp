package config

import (
	"fmt"
	"sync"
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

func TestStore_ConcurrentUpdateServersAndProfiles(t *testing.T) {
	st := NewStore(t.TempDir())
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const n = 15
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(2)
		idx := i
		go func() {
			defer wg.Done()
			if err := st.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
				return append(servers, domain.ServerConfig{Name: fmt.Sprintf("srv-%d", idx), Command: "echo"}), nil
			}); err != nil {
				t.Errorf("UpdateServers(%d): %v", idx, err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := st.UpdateProfiles(func(profiles []domain.Profile) ([]domain.Profile, error) {
				return append(profiles, domain.Profile{Name: fmt.Sprintf("prof-%d", idx)}), nil
			}); err != nil {
				t.Errorf("UpdateProfiles(%d): %v", idx, err)
			}
		}()
	}
	wg.Wait()

	if got := len(st.GetServers()); got != n {
		t.Fatalf("expected %d servers without lost updates, got %d", n, got)
	}
	if got := len(st.GetProfiles()); got != n {
		t.Fatalf("expected %d profiles without lost updates, got %d", n, got)
	}
}
