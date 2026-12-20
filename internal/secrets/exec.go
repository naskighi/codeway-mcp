package secrets

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

const execTimeout = 15 * time.Second

// execProvider runs a configured command (never through a shell) and reads the secret from stdout.
// The literal "{ref}" in Args is replaced by the reference.
type execProvider struct {
	cfg domain.SecretProviderConfig
}

func newExec(cfg domain.SecretProviderConfig) *execProvider { return &execProvider{cfg: cfg} }

func (p *execProvider) Get(ctx context.Context, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()
	args := make([]string, len(p.cfg.Args))
	for i, a := range p.cfg.Args {
		args[i] = strings.ReplaceAll(a, "{ref}", ref)
	}
	cmd := exec.CommandContext(ctx, p.cfg.Command, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &stdout, n: 1 << 20}
	if err := cmd.Run(); err != nil {
		// stderr is intentionally not captured: it could echo secrets.
		return "", fmt.Errorf("command %q failed: %v", p.cfg.Command, exitSummary(err))
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

func (p *execProvider) List(context.Context, string, string) ([]string, error) {
	return nil, ErrUnsupported
}

func (p *execProvider) Test(context.Context) error {
	if _, err := exec.LookPath(p.cfg.Command); err != nil {
		return fmt.Errorf("command %q not found in PATH", p.cfg.Command)
	}
	return nil
}

func exitSummary(err error) string {
	if ee, ok := err.(*exec.ExitError); ok {
		return fmt.Sprintf("exit status %d", ee.ExitCode())
	}
	return err.Error()
}

type limitedWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitedWriter) Write(b []byte) (int, error) {
	if l.w.Len()+len(b) > l.n {
		return 0, fmt.Errorf("output too large")
	}
	return l.w.Write(b)
}
