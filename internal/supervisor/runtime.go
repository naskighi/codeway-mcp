package supervisor

import (
	"fmt"
	"os"
	"sort"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

// RuntimeDiagnostic reports whether a required external executable is available in PATH.
type RuntimeDiagnostic struct {
	Command   string   `json:"command"`
	Available bool     `json:"available"`
	Path      string   `json:"path,omitempty"`
	UsedBy    []string `json:"usedBy"`
	Hint      string   `json:"hint,omitempty"`
}

// CheckRuntimes inspects common MCP runtimes plus any external commands referenced by stdio servers.
func CheckRuntimes(servers []domain.ServerConfig) []RuntimeDiagnostic {
	byCmd := map[string][]string{
		"node":   {},
		"npx":    {},
		"python": {},
		"uvx":    {},
		"docker": {},
	}
	for _, srv := range servers {
		if srv.Type != "" && srv.Type != domain.TransportStdio {
			continue
		}
		if srv.Command == "" {
			continue
		}
		byCmd[srv.Command] = append(byCmd[srv.Command], srv.Name)
	}

	keys := make([]string, 0, len(byCmd))
	for cmd := range byCmd {
		keys = append(keys, cmd)
	}
	sort.Strings(keys)

	pathEnv := augmentedPath(os.Getenv("PATH"))
	out := make([]RuntimeDiagnostic, 0, len(keys))
	for _, cmd := range keys {
		usedBy := byCmd[cmd]
		if usedBy == nil {
			usedBy = []string{}
		}
		path, err := lookPathWithEnv(cmd, pathEnv)
		diag := RuntimeDiagnostic{
			Command:   cmd,
			Available: err == nil,
			Path:      path,
			UsedBy:    usedBy,
		}
		if err != nil {
			diag.Hint = runtimeHint(cmd)
		}
		out = append(out, diag)
	}
	return out
}

func runtimeHint(cmd string) string {
	switch cmd {
	case "npx", "node", "npm":
		return fmt.Sprintf("Runtime Node.js (%s) não encontrado no PATH. Instale Node.js 20+ para usar este servidor.", cmd)
	case "uvx", "uv", "python", "python3", "pip":
		return fmt.Sprintf("Runtime Python/uv (%s) não encontrado no PATH. Instale Python ou uv para usar este servidor.", cmd)
	case "docker":
		return "Docker CLI não encontrado no PATH."
	default:
		return fmt.Sprintf("Executável %q não encontrado no PATH do sistema.", cmd)
	}
}
