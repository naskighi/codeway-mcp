package codemode

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

var nonIdentRx = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// SafeIdent converts a server or tool name into a valid JS/TS identifier.
func SafeIdent(name string) string {
	s := nonIdentRx.ReplaceAllString(name, "_")
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		s = "_" + s
	}
	return s
}

// InstanceSummary describes an instance available to a profile for signature rendering.
type InstanceSummary struct {
	Name        string
	Description string
	State       domain.InstanceState
}

// RenderServerSignature renders compact TypeScript declarations for a server and its tools,
// deduplicating schemas across multiple instances of the same server.
func RenderServerSignature(serverName, serverDesc string, instances []InstanceSummary, tools []domain.ToolInfo) string {
	return RenderServerSignatureFull(serverName, serverDesc, instances, tools, nil, nil)
}

// RenderServerSignatureFull renders compact TypeScript declarations for a server's tools,
// resources, and prompts.
func RenderServerSignatureFull(
	serverName, serverDesc string,
	instances []InstanceSummary,
	tools []domain.ToolInfo,
	resources []domain.ResourceInfo,
	prompts []domain.PromptInfo,
) string {
	var b strings.Builder
	ident := SafeIdent(serverName)

	fmt.Fprintf(&b, "// Server: %s", serverName)
	if serverDesc != "" {
		fmt.Fprintf(&b, " — %s", sanitizeComment(serverDesc, 160))
	}
	b.WriteByte('\n')

	if len(instances) == 1 && instances[0].Name == "default" {
		fmt.Fprintf(&b, "// Instance: default [%s] — Call directly: await %s.<tool>(args)\n", instances[0].State, ident)
	} else if len(instances) > 0 {
		b.WriteString("// Instances available in this profile:\n")
		var names []string
		for _, inst := range instances {
			names = append(names, fmt.Sprintf("%q", inst.Name))
			descPart := ""
			if inst.Description != "" {
				descPart = " — " + sanitizeComment(inst.Description, 140)
			}
			fmt.Fprintf(&b, "//   - %q [%s]%s\n", inst.Name, inst.State, descPart)
		}
		fmt.Fprintf(&b, "// Usage: await %s.with(%q).<tool>(args)\n", ident, instances[0].Name)
	}

	fmt.Fprintf(&b, "declare namespace %s {\n", ident)
	if len(instances) > 1 || (len(instances) == 1 && instances[0].Name != "default") {
		var quoted []string
		for _, inst := range instances {
			quoted = append(quoted, fmt.Sprintf("%q", inst.Name))
		}
		fmt.Fprintf(&b, "  function with(instance: %s): typeof %s;\n", strings.Join(quoted, " | "), ident)
	}

	for _, t := range tools {
		if t.Description != "" {
			fmt.Fprintf(&b, "  /** %s */\n", sanitizeComment(t.Description, 260))
		}
		argType, optional := schemaToTSDetailed(t.InputSchema, true)
		retType := outputSchemaToTS(t.OutputSchema)
		if argType == "" {
			fmt.Fprintf(&b, "  function %s(): Promise<%s>;\n", SafeIdent(t.Name), retType)
		} else {
			q := ""
			if optional {
				q = "?"
			}
			fmt.Fprintf(&b, "  function %s(args%s: %s): Promise<%s>;\n", SafeIdent(t.Name), q, argType, retType)
		}
	}
	if len(resources) > 0 {
		fmt.Fprintf(&b, "  // Resources (call: await %s.$readResource(uri)):\n", ident)
		for _, r := range resources {
			var meta []string
			if r.Name != "" && r.Name != r.URI {
				meta = append(meta, sanitizeComment(r.Name, 80))
			}
			if r.Description != "" {
				meta = append(meta, sanitizeComment(r.Description, 140))
			}
			if r.MimeType != "" {
				meta = append(meta, r.MimeType)
			}
			if len(meta) > 0 {
				fmt.Fprintf(&b, "  //   - %q — %s\n", r.URI, strings.Join(meta, " | "))
			} else {
				fmt.Fprintf(&b, "  //   - %q\n", r.URI)
			}
		}
		b.WriteString("  function $readResource(uri: string): Promise<any>;\n")
	}
	if len(prompts) > 0 {
		fmt.Fprintf(&b, "  // Prompts (call: await %s.$getPrompt(name, args?)):\n", ident)
		for _, p := range prompts {
			argSig := ""
			if len(p.Arguments) > 0 {
				parts := make([]string, 0, len(p.Arguments))
				for _, a := range p.Arguments {
					opt := "?"
					if a.Required {
						opt = ""
					}
					parts = append(parts, fmt.Sprintf("%s%s: string", formatPropKey(a.Name), opt))
				}
				argSig = "({ " + strings.Join(parts, "; ") + " })"
			}
			if p.Description != "" {
				fmt.Fprintf(&b, "  //   - %q%s — %s\n", p.Name, argSig, sanitizeComment(p.Description, 140))
			} else {
				fmt.Fprintf(&b, "  //   - %q%s\n", p.Name, argSig)
			}
		}
		b.WriteString("  function $getPrompt(name: string, args?: Record<string, string>): Promise<any>;\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func schemaToTS(schema map[string]any) (ts string, optional bool) {
	return schemaToTSDetailed(schema, false)
}

func schemaToTSDetailed(schema map[string]any, includeComments bool) (ts string, optional bool) {
	if len(schema) == 0 {
		return "", true
	}
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		if ap, ok := schema["additionalProperties"].(bool); ok && ap {
			return "Record<string, any>", true
		}
		if apMap, ok := schema["additionalProperties"].(map[string]any); ok {
			if _, hasType := apMap["type"]; hasType {
				return "Record<string, any>", true
			}
		}
		return "", true
	}

	reqSet := make(map[string]bool)
	if reqRaw, ok := schema["required"].([]any); ok {
		for _, r := range reqRaw {
			if rs, ok := r.(string); ok {
				reqSet[rs] = true
			}
		}
	}

	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var fields []string
	for _, k := range keys {
		propMap, _ := props[k].(map[string]any)
		propType := propertyToTS(propMap)
		opt := ""
		if !reqSet[k] {
			opt = "?"
		}
		comment := ""
		if includeComments {
			comment = formatPropHint(propMap)
		}
		fields = append(fields, fmt.Sprintf("%s%s: %s%s", formatPropKey(k), opt, propType, comment))
	}

	return "{ " + strings.Join(fields, "; ") + " }", len(reqSet) == 0
}

func outputSchemaToTS(schema map[string]any) string {
	if len(schema) == 0 {
		return "any"
	}
	if props, ok := schema["properties"].(map[string]any); ok && len(props) > 0 {
		ts, _ := schemaToTSDetailed(schema, false)
		if ts != "" {
			return ts
		}
	}
	if t := propertyToTS(schema); t != "" {
		return t
	}
	return "any"
}

func formatPropHint(prop map[string]any) string {
	if prop == nil {
		return ""
	}
	var parts []string
	if desc, ok := prop["description"].(string); ok && strings.TrimSpace(desc) != "" {
		parts = append(parts, sanitizeComment(desc, 72))
	}
	if def, hasDef := prop["default"]; hasDef && def != nil {
		parts = append(parts, fmt.Sprintf("default: %v", def))
	}
	if len(parts) == 0 {
		return ""
	}
	return " /* " + strings.Join(parts, "; ") + " */"
}

func propertyToTS(prop map[string]any) string {
	if prop == nil {
		return "any"
	}
	if enumRaw, ok := prop["enum"].([]any); ok && len(enumRaw) > 0 {
		var vals []string
		for _, v := range enumRaw {
			switch tv := v.(type) {
			case string:
				vals = append(vals, fmt.Sprintf("%q", tv))
			default:
				vals = append(vals, fmt.Sprintf("%v", tv))
			}
		}
		return strings.Join(vals, " | ")
	}
	t, _ := prop["type"].(string)
	switch t {
	case "string":
		return "string"
	case "number", "integer":
		return "number"
	case "boolean":
		return "boolean"
	case "array":
		if items, ok := prop["items"].(map[string]any); ok {
			return propertyToTS(items) + "[]"
		}
		return "any[]"
	case "object":
		if subProps, ok := prop["properties"].(map[string]any); ok && len(subProps) > 0 {
			sub, _ := schemaToTS(prop)
			return sub
		}
		return "Record<string, any>"
	default:
		return "any"
	}
}

func formatPropKey(k string) string {
	if nonIdentRx.MatchString(k) || (len(k) > 0 && k[0] >= '0' && k[0] <= '9') {
		return fmt.Sprintf("%q", k)
	}
	return k
}

func sanitizeComment(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "*/", "* /")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if maxLen > 3 && len(s) > maxLen {
		s = s[:maxLen-3] + "..."
	}
	return strings.TrimSpace(s)
}
