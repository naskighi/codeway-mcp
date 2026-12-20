//go:build windows

package supervisor

import "testing"

func TestPrepareCommand_BlocksShellMetacharacters(t *testing.T) {
	if _, err := prepareCommand("npx.cmd", []string{"-y", "@scope/pkg&calc"}, ""); err == nil {
		t.Fatalf("expected error for '&' metacharacter in npx.cmd args")
	}
	if _, err := prepareCommand("npm.cmd", []string{"exec", "pkg|whoami"}, ""); err == nil {
		t.Fatalf("expected error for '|' metacharacter in npm.cmd args")
	}
	if _, err := prepareCommand("npx.cmd", []string{"-y", "@modelcontextprotocol/server-postgres"}, ""); err != nil {
		t.Fatalf("expected safe args to succeed, got: %v", err)
	}
}
