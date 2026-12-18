package supervisor

import (
	"testing"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
)

func TestExpandBracedEnv_Precedence(t *testing.T) {
	t.Setenv("CODEWAY_TEST_TOKEN", "from-os")
	t.Setenv("CODEWAY_TEST_ONLY_OS", "os-only")

	cfgEnv := resolveEnvMap(map[string]string{
		"CODEWAY_TEST_TOKEN": "from-server",
		"DERIVED":            "prefix-${CODEWAY_TEST_ONLY_OS}",
	})

	if got := expandBracedEnv("--token=${CODEWAY_TEST_TOKEN}", cfgEnv); got != "--token=from-server" {
		t.Fatalf("expected server/instance env to override OS env, got %q", got)
	}
	if got := expandBracedEnv("--other=${CODEWAY_TEST_ONLY_OS}", cfgEnv); got != "--other=os-only" {
		t.Fatalf("expected OS env fallback, got %q", got)
	}
	if got := expandBracedEnv("--derived=${DERIVED}", cfgEnv); got != "--derived=prefix-os-only" {
		t.Fatalf("expected derived env expansion, got %q", got)
	}
	if got := expandBracedEnv("p@ss$word", cfgEnv); got != "p@ss$word" {
		t.Fatalf("expected bare $ to remain untouched, got %q", got)
	}
}

func TestSupervisor_StopInstanceStateAndAutoBackoff(t *testing.T) {
	tmp := t.TempDir()
	st := config.NewStore(tmp + "/cfg")
	if err := st.Load(); err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	settings := st.GetSettings()
	settings.AutoBackoff = false
	_ = st.SaveSettings(settings)

	_ = st.SaveServers([]domain.ServerConfig{
		{Name: "lazy-srv", Command: "mock", Lifecycle: domain.LifecycleLazy},
	})

	logs, err := logstore.Open(tmp + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	sup := New(st, logs)
	defer sup.Shutdown()
	sup.SyncFromConfig()

	if err := sup.StopInstance("lazy-srv", "default"); err != nil {
		t.Fatalf("StopInstance failed: %v", err)
	}
	for _, status := range sup.GetStatuses() {
		if status.ServerName == "lazy-srv" && status.State != domain.StateHibernated {
			t.Fatalf("expected lazy-srv to be hibernated after StopInstance, got %s", status.State)
		}
	}
}

func TestRuntimeConfigChanged(t *testing.T) {
	base := domain.EffectiveInstance{
		ServerName:  "srv",
		Transport:   domain.TransportStdio,
		Command:     "npx",
		Args:        []string{"-y", "pkg"},
		Env:         map[string]string{"KEY": "v1"},
		Description: "old",
	}
	same := base
	same.Description = "new description only"
	if runtimeConfigChanged(base, same) {
		t.Fatalf("description change should not trigger runtime restart")
	}

	diffEnv := base
	diffEnv.Env = map[string]string{"KEY": "v2"}
	if !runtimeConfigChanged(base, diffEnv) {
		t.Fatalf("expected env change to trigger runtimeConfigChanged")
	}
}
