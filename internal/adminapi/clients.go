package adminapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ClientTarget describes a supported external MCP client application.
type ClientTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ConfigPath  string `json:"configPath"`
	RootKey     string `json:"rootKey"`
	DefaultMode string `json:"defaultMode"` // "http" | "stdio"
	Detected    bool   `json:"detected"`
	Connected   bool   `json:"connected"`
}

type clientSpec struct {
	id          string
	name        string
	rootKey     string
	defaultMode string
	resolvePath func(home, appData string) string
}

func knownClientSpecs() []clientSpec {
	return []clientSpec{
		{
			id:          "claude-desktop",
			name:        "Claude Desktop",
			rootKey:     "mcpServers",
			defaultMode: "stdio",
			resolvePath: func(home, appData string) string {
				switch runtime.GOOS {
				case "windows":
					if appData == "" {
						return ""
					}
					return filepath.Join(appData, "Claude", "claude_desktop_config.json")
				case "darwin":
					return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
				default:
					return filepath.Join(home, ".config", "Claude", "claude_desktop_config.json")
				}
			},
		},
		{
			id:          "cursor",
			name:        "Cursor",
			rootKey:     "mcpServers",
			defaultMode: "http",
			resolvePath: func(home, _ string) string {
				return filepath.Join(home, ".cursor", "mcp.json")
			},
		},
		{
			id:          "vscode",
			name:        "VS Code",
			rootKey:     "servers",
			defaultMode: "http",
			resolvePath: func(home, appData string) string {
				switch runtime.GOOS {
				case "windows":
					if appData == "" {
						return ""
					}
					return filepath.Join(appData, "Code", "User", "mcp.json")
				case "darwin":
					return filepath.Join(home, "Library", "Application Support", "Code", "User", "mcp.json")
				default:
					return filepath.Join(home, ".config", "Code", "User", "mcp.json")
				}
			},
		},
		{
			id:          "windsurf",
			name:        "Windsurf",
			rootKey:     "mcpServers",
			defaultMode: "http",
			resolvePath: func(home, _ string) string {
				return filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
			},
		},
		{
			id:          "claude-code",
			name:        "Claude Code CLI",
			rootKey:     "mcpServers",
			defaultMode: "http",
			resolvePath: func(home, _ string) string {
				return filepath.Join(home, ".claude.json")
			},
		},
		{
			id:          "antigravity",
			name:        "Antigravity",
			rootKey:     "mcpServers",
			defaultMode: "http",
			resolvePath: func(home, _ string) string {
				return filepath.Join(home, ".gemini", "antigravity", "mcp_config.json")
			},
		},
	}
}

func detectClientsForProfile(profileName string) []ClientTarget {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	if appData == "" && runtime.GOOS == "windows" {
		if cfg, err := os.UserConfigDir(); err == nil {
			appData = cfg
		}
	}

	specs := knownClientSpecs()
	out := make([]ClientTarget, 0, len(specs))
	for _, sp := range specs {
		p := sp.resolvePath(home, appData)
		if p == "" {
			continue
		}
		detected := fileOrParentExists(p)
		connected := isProfileConnectedInFile(p, sp.rootKey, profileName)
		out = append(out, ClientTarget{
			ID:          sp.id,
			Name:        sp.name,
			ConfigPath:  p,
			RootKey:     sp.rootKey,
			DefaultMode: sp.defaultMode,
			Detected:    detected,
			Connected:   connected,
		})
	}
	return out
}

func fileOrParentExists(path string) bool {
	if _, err := os.Stat(path); err == nil {
		return true
	}
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err == nil && info.IsDir() {
		return true
	}
	return false
}

func isProfileConnectedInFile(path, rootKey, profileName string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}
	serversMap, ok := doc[rootKey].(map[string]any)
	if !ok {
		return false
	}
	if _, exists := serversMap["codeway-"+profileName]; exists {
		return true
	}
	if _, exists := serversMap["manager-"+profileName]; exists {
		return true
	}
	return false
}

func resolveCLIBinaryPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "codeway-mcp"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	base := strings.ToLower(filepath.Base(exe))
	if strings.Contains(base, "desktop") {
		cliName := "codeway-mcp"
		if runtime.GOOS == "windows" {
			cliName = "codeway-mcp.exe"
		}
		candidate := filepath.Join(filepath.Dir(exe), cliName)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return exe
}

func injectClientConfig(configPath, rootKey, clientID, profileName, mode string, gatewayPort int) (backupPath string, err error) {
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return "", fmt.Errorf("create config directory: %w", err)
	}

	doc := make(map[string]any)
	if raw, readErr := os.ReadFile(configPath); readErr == nil {
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &doc); err != nil {
				return "", fmt.Errorf("invalid existing JSON in %s: %w", configPath, err)
			}
		}
		bak := configPath + ".bak"
		if err := os.WriteFile(bak, raw, 0o600); err != nil {
			return "", fmt.Errorf("create backup %s: %w", bak, err)
		}
		backupPath = bak
	} else if !os.IsNotExist(readErr) {
		return "", fmt.Errorf("read %s: %w", configPath, readErr)
	}

	serversMap, ok := doc[rootKey].(map[string]any)
	if !ok || serversMap == nil {
		serversMap = make(map[string]any)
	}

	entryKey := "codeway-" + profileName
	if mode == "stdio" {
		serversMap[entryKey] = map[string]any{
			"command": resolveCLIBinaryPath(),
			"args":    []string{"connect", "--profile", profileName},
		}
	} else {
		httpType := "streamable-http"
		if clientID == "vscode" {
			httpType = "http"
		}
		serversMap[entryKey] = map[string]any{
			"type": httpType,
			"url":  fmt.Sprintf("http://127.0.0.1:%d/mcp/%s", gatewayPort, profileName),
		}
	}
	doc[rootKey] = serversMap

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return backupPath, fmt.Errorf("marshal config: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(configPath), ".codeway-mcp-client-*")
	if err != nil {
		return backupPath, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return backupPath, fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return backupPath, fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, configPath); err != nil {
		_ = os.Remove(tmpPath)
		return backupPath, fmt.Errorf("replace %s: %w", configPath, err)
	}
	return backupPath, nil
}

func (s *Server) handleProfileClients(w http.ResponseWriter, r *http.Request, profileName string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "GET required")
		return
	}
	if _, ok := s.store.GetProfile(profileName); !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
		return
	}
	writeJSON(w, http.StatusOK, detectClientsForProfile(profileName))
}

func (s *Server) handleProfileConnectClient(w http.ResponseWriter, r *http.Request, profileName string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}
	if _, ok := s.store.GetProfile(profileName); !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "Profile not found")
		return
	}
	var body struct {
		ClientID string `json:"clientId"`
		Mode     string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	targets := detectClientsForProfile(profileName)
	var target *ClientTarget
	for i := range targets {
		if targets[i].ID == body.ClientID {
			target = &targets[i]
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusBadRequest, "UNKNOWN_CLIENT", fmt.Sprintf("Unknown clientId %q", body.ClientID))
		return
	}

	mode := strings.TrimSpace(strings.ToLower(body.Mode))
	if mode != "http" && mode != "stdio" {
		mode = target.DefaultMode
	}

	gwPort := s.gatewayPort
	if gwPort <= 0 {
		gwPort = s.store.GetSettings().GatewayPort
	}
	if gwPort <= 0 {
		gwPort = 3847
	}

	backupPath, err := injectClientConfig(target.ConfigPath, target.RootKey, target.ID, profileName, mode, gwPort)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INJECT_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"clientId":   target.ID,
		"mode":       mode,
		"configPath": target.ConfigPath,
		"backupPath": backupPath,
	})
}
