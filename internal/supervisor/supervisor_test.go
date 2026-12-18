package supervisor

import (
	"testing"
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
