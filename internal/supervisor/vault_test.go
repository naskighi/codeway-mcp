package supervisor

import (
	"context"
	"strings"
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

func TestLegacyExpansionLeavesVaultTokens(t *testing.T) {
	t.Setenv("CODEWAY_VAULT_TEST_OS", "os")
	env := resolveEnvMap(map[string]string{"A": "${CODEWAY_VAULT_TEST_OS}", "SECRET": "${echo:ref1}"})
	if env["A"] != "os" || env["SECRET"] != "${echo:ref1}" {
		t.Fatalf("legacy pass must keep vault tokens untouched: %#v", env)
	}
	if got := expandBracedEnv("--t=${SECRET}", env); got != "--t=${echo:ref1}" {
		t.Fatalf("got %q", got)
	}
}

func TestVaultPassResolvesEnvArgsAndFails(t *testing.T) {
	store := config.NewStore(t.TempDir())
	st := store.GetSettings()
	st.SecretProviders = map[string]domain.SecretProviderConfig{
		"echo": {Type: domain.SecretProviderExec, Command: "echo", Args: []string{"v-{ref}"}},
	}
	if err := store.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	s := New(store, nil)
	ctx := context.Background()

	env, err := s.vaultMap(ctx, map[string]string{"K": "Bearer ${echo:abc}", "L": "plain"})
	if err != nil || env["K"] != "Bearer v-abc" || env["L"] != "plain" {
		t.Fatalf("env=%#v err=%v", env, err)
	}
	args, err := s.vaultSlice(ctx, []string{"--x=${echo:y}", "z"})
	if err != nil || args[0] != "--x=v-y" || args[1] != "z" {
		t.Fatalf("args=%#v err=%v", args, err)
	}
	if _, err := s.vaultString(ctx, "${missing:ref}"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("unknown provider must be an explicit error, got %v", err)
	}
}
