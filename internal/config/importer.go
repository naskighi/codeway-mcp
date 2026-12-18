package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

var (
	mdFenceStart = regexp.MustCompile("(?i)^```(?:json)?\\s*\\n?")
	mdFenceEnd   = regexp.MustCompile("\\n?```\\s*$")
	trailingCom  = regexp.MustCompile(`,\s*([}\]])`)
	sanitizeRx   = regexp.MustCompile(`[^a-zA-Z0-9_-]`)
	sepRx        = regexp.MustCompile(`[@/\\. ]+`)
)

// SanitizeName normalizes any string into a valid slug.
func SanitizeName(name string) string {
	s := sepRx.ReplaceAllString(strings.TrimSpace(name), "-")
	s = sanitizeRx.ReplaceAllString(s, "")
	s = strings.Trim(s, "-")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func preprocessRawJSON(raw string) string {
	t := strings.TrimSpace(raw)
	t = mdFenceStart.ReplaceAllString(t, "")
	t = mdFenceEnd.ReplaceAllString(t, "")
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		t = "{" + t + "}"
	}
	t = trailingCom.ReplaceAllString(t, "$1")
	return t
}

// ParseFlexibleImport parses MCP server configs from any common client JSON format.
// Supports: {mcpServers:{}}, {mcp_servers:{}}, {servers:{}}, root named map, bare entry, or single unnamed server.
func ParseFlexibleImport(raw string, singleName string) ([]domain.ServerConfig, error) {
	cleaned := preprocessRawJSON(raw)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(cleaned), &obj); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	// Format 1: wrapper key
	for _, key := range []string{"mcpServers", "mcp_servers", "servers"} {
		if wrapperRaw, ok := obj[key]; ok {
			var m map[string]json.RawMessage
			if err := json.Unmarshal(wrapperRaw, &m); err != nil {
				return nil, fmt.Errorf("invalid %s object: %w", key, err)
			}
			return parseNamedMap(m)
		}
	}

	// Format 2: single unnamed server
	if _, hasCmd := obj["command"]; hasCmd || hasAnyKey(obj, "url", "serverUrl", "httpUrl") {
		if !looksLikeServerMap(obj) {
			name := SanitizeName(singleName)
			if name == "" {
				return nil, fmt.Errorf("server name is required for single-server import")
			}
			srv, err := parseServerEntry(name, obj)
			if err != nil {
				return nil, err
			}
			return []domain.ServerConfig{srv}, nil
		}
	}

	// Format 3: named servers at root
	if looksLikeServerMap(obj) {
		return parseNamedMap(obj)
	}

	return nil, fmt.Errorf("unrecognized MCP server configuration format")
}

func parseNamedMap(m map[string]json.RawMessage) ([]domain.ServerConfig, error) {
	out := make([]domain.ServerConfig, 0, len(m))
	for name, entryRaw := range m {
		var entry map[string]json.RawMessage
		if err := json.Unmarshal(entryRaw, &entry); err != nil {
			continue
		}
		srv, err := parseServerEntry(SanitizeName(name), entry)
		if err != nil {
			return nil, fmt.Errorf("server %q: %w", name, err)
		}
		out = append(out, srv)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid servers found in configuration")
	}
	return out, nil
}

func parseServerEntry(name string, entry map[string]json.RawMessage) (domain.ServerConfig, error) {
	if err := domain.ValidateSlug(name); err != nil {
		return domain.ServerConfig{}, err
	}
	rawBytes, _ := json.Marshal(entry)
	var rawMap map[string]any
	_ = json.Unmarshal(rawBytes, &rawMap)

	srv := domain.ServerConfig{Name: name}
	if v, ok := rawMap["description"].(string); ok {
		srv.Description = v
	}
	if v, ok := rawMap["disabled"].(bool); ok {
		srv.Disabled = v
	}

	urlVal := firstString(rawMap, "url", "serverUrl", "httpUrl")
	transport := firstString(rawMap, "type", "transport")
	switch strings.ToLower(transport) {
	case "http", "streamable_http", "streamable-http":
		transport = string(domain.TransportStreamableHTTP)
	case "sse":
		transport = string(domain.TransportSSE)
	case "":
		if _, hasHTTP := rawMap["httpUrl"]; hasHTTP {
			transport = string(domain.TransportStreamableHTTP)
		} else if _, hasSrvURL := rawMap["serverUrl"]; hasSrvURL {
			transport = string(domain.TransportStreamableHTTP)
		} else if urlVal != "" && firstString(rawMap, "command") == "" {
			transport = string(domain.TransportStreamableHTTP)
		} else {
			transport = string(domain.TransportStdio)
		}
	}
	srv.Type = domain.TransportType(transport)
	srv.URL = urlVal
	srv.Command = firstString(rawMap, "command")
	srv.Args = toStringSlice(rawMap["args"])
	srv.Env = toStringMap(rawMap["env"])
	srv.Headers = toStringMap(rawMap["headers"])

	if srv.Type == domain.TransportStdio && srv.Command == "" {
		return domain.ServerConfig{}, fmt.Errorf("stdio server requires \"command\"")
	}
	if (srv.Type == domain.TransportSSE || srv.Type == domain.TransportStreamableHTTP) && srv.URL == "" {
		return domain.ServerConfig{}, fmt.Errorf("http/sse server requires \"url\"")
	}
	if v := firstString(rawMap, "sourceUrl", "source_url"); v != "" {
		srv.SourceURL = v
	} else {
		srv.SourceURL = DetectSourceURL(srv)
	}
	return srv, nil
}

func looksLikeServerMap(obj map[string]json.RawMessage) bool {
	for _, v := range obj {
		var sub map[string]any
		if err := json.Unmarshal(v, &sub); err == nil && sub != nil {
			for _, k := range []string{"command", "url", "serverUrl", "httpUrl", "args"} {
				if _, ok := sub[k]; ok {
					return true
				}
			}
		}
	}
	return false
}

func hasAnyKey(m map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func toStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toStringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}
