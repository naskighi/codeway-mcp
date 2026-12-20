package codemode

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

// SearchToolItem describes a single matching tool for structured UI consumers.
type SearchToolItem struct {
	Name        string         `json:"name"`
	SafeName    string         `json:"safeName"`
	Description string         `json:"description,omitempty"`
	ArgsType    string         `json:"argsType"`
	Optional    bool           `json:"optional"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// SearchServerGroup groups matching tools by server/namespace for UI cards.
type SearchServerGroup struct {
	Server      string            `json:"server"`
	Namespace   string            `json:"namespace"`
	Description string            `json:"description,omitempty"`
	Instances   []InstanceSummary `json:"instances"`
	Tools       []SearchToolItem  `json:"tools"`
}

// SearchResult holds matching TypeScript signatures and metadata for search_tools.
type SearchResult struct {
	Signatures string              `json:"signatures"`
	MatchCount int                 `json:"matchCount"`
	Servers    int                 `json:"servers"`
	Items      []SearchServerGroup `json:"items,omitempty"`
}

// SearchTools indexes enabled servers/instances for a profile and returns compact TypeScript signatures.
func SearchTools(
	store *config.Store,
	sup *supervisor.Supervisor,
	profile domain.Profile,
	query string,
	serverFilter string,
	limit int,
) SearchResult {
	return SearchToolsDetailed(store, sup, profile, query, serverFilter, limit, "signatures")
}

// SearchToolsDetailed supports detail="signatures" (default) or detail="servers" (compact server catalog only).
func SearchToolsDetailed(
	store *config.Store,
	sup *supervisor.Supervisor,
	profile domain.Profile,
	query string,
	serverFilter string,
	limit int,
	detail string,
) SearchResult {
	if limit <= 0 {
		limit = 30
	}
	serversOnly := strings.EqualFold(strings.TrimSpace(detail), "servers")
	tokens := tokenize(query)
	settings := store.GetSettings()
	defaultIdle := settings.DefaultIdleMinutes * 60

	statusMap := make(map[string]domain.InstanceStatus)
	for _, st := range sup.GetStatuses() {
		statusMap[st.ServerName+"/"+st.InstanceName] = st
	}

	allServers := store.GetServers()

	// Pre-pass: auto-index enabled, allowed servers that have no cached catalog yet.
	type indexTarget struct {
		server   string
		instance string
	}
	var toIndex []indexTarget
	for _, srv := range allServers {
		if srv.Disabled || (serverFilter != "" && srv.Name != serverFilter) {
			continue
		}
		effs := srv.ResolveInstances(defaultIdle)
		hasCached := false
		var firstCandidate string
		for _, eff := range effs {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			if cat, ok := sup.GetCatalog(srv.Name, eff.InstanceName); ok && len(cat.Tools) > 0 {
				hasCached = true
				break
			}
			st := statusMap[srv.Name+"/"+eff.InstanceName]
			if firstCandidate == "" && !(st.State == domain.StateOffline && st.LastError != "") {
				firstCandidate = eff.InstanceName
			}
		}
		if !hasCached && firstCandidate != "" {
			toIndex = append(toIndex, indexTarget{server: srv.Name, instance: firstCandidate})
		}
	}

	if len(toIndex) > 0 {
		// Use a 60s detached context so slow npx/uvx cold-starts aren't killed mid-download
		// if search_tools returns after the 12s wait window.
		bgCtx, bgCancel := context.WithTimeout(context.Background(), 60*time.Second)
		var wg sync.WaitGroup
		for _, tgt := range toIndex {
			wg.Add(1)
			go func(sName, iName string) {
				defer wg.Done()
				_, _ = sup.RefreshCatalog(bgCtx, sName, iName)
			}(tgt.server, tgt.instance)
		}
		doneCh := make(chan struct{})
		go func() {
			wg.Wait()
			bgCancel()
			close(doneCh)
		}()
		select {
		case <-doneCh:
		case <-time.After(12 * time.Second):
		}

		statusMap = make(map[string]domain.InstanceStatus)
		for _, st := range sup.GetStatuses() {
			statusMap[st.ServerName+"/"+st.InstanceName] = st
		}
	}

	var out strings.Builder
	totalMatches := 0
	serverMatches := 0
	var items []SearchServerGroup
	var serverSummaries []string
	var serverOnlyItems []SearchServerGroup

	// 1. Virtual self-management server if enabled for this profile
	if profile.SelfManagement == domain.SelfMgmtReadOnly || profile.SelfManagement == domain.SelfMgmtAdmin {
		if serverFilter == "" || serverFilter == "codeway_mcp" || serverFilter == "codeway-mcp" {
			selfTools := SelfAdminTools(profile.SelfManagement)
			selfInsts := []InstanceSummary{{Name: "default", State: domain.StateOnline}}
			selfDesc := "Internal codeway-mcp administration (" + string(profile.SelfManagement) + ")"
			if !serversOnly || serverMatchesTokens("codeway_mcp", selfDesc, selfInsts, tokens) {
				serverSummaries = append(serverSummaries, formatServerSummaryLine("codeway_mcp", selfDesc, selfInsts, len(selfTools)))
				if serversOnly {
					serverOnlyItems = append(serverOnlyItems, buildSearchServerGroup("codeway_mcp", selfDesc, selfInsts, nil))
				}
			}
			if !serversOnly {
				matched := filterTools("codeway_mcp", "Internal codeway-mcp administration", selfTools, tokens)
				if len(matched) > 0 {
					if totalMatches+len(matched) > limit {
						matched = matched[:maxInt(1, limit-totalMatches)]
					}
					sig := RenderServerSignature("codeway_mcp", selfDesc, selfInsts, matched)
					out.WriteString(sig)
					out.WriteByte('\n')
					items = append(items, buildSearchServerGroup("codeway_mcp", selfDesc, selfInsts, matched))
					totalMatches += len(matched)
					serverMatches++
				}
			}
		}
	}

	// 2. Managed MCP servers & instances authorized in profile
	for _, srv := range allServers {
		if srv.Disabled {
			continue
		}
		if serverFilter != "" && srv.Name != serverFilter {
			continue
		}
		effs := srv.ResolveInstances(defaultIdle)
		var allowedInsts []InstanceSummary
		var tools []domain.ToolInfo

		for _, eff := range effs {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			st := statusMap[srv.Name+"/"+eff.InstanceName]
			state := st.State
			if state == "" {
				state = domain.StateHibernated
			}
			allowedInsts = append(allowedInsts, InstanceSummary{
				Name:        eff.InstanceName,
				Description: eff.Description,
				State:       state,
			})
			if cat, ok := sup.GetCatalog(srv.Name, eff.InstanceName); ok && len(cat.Tools) > 0 {
				tools = mergeUniqueTools(tools, cat.Tools)
			}
		}

		if len(allowedInsts) == 0 || len(tools) == 0 {
			continue
		}

		if !serversOnly || serverMatchesTokens(srv.Name, srv.Description, allowedInsts, tokens) {
			serverSummaries = append(serverSummaries, formatServerSummaryLine(srv.Name, srv.Description, allowedInsts, len(tools)))
			if serversOnly {
				serverOnlyItems = append(serverOnlyItems, buildSearchServerGroup(srv.Name, srv.Description, allowedInsts, nil))
			}
		}
		if serversOnly {
			continue
		}

		matched := filterTools(srv.Name, srv.Description, tools, tokens)
		if len(matched) == 0 {
			continue
		}
		if totalMatches >= limit {
			continue
		}
		if totalMatches+len(matched) > limit {
			matched = matched[:limit-totalMatches]
		}

		out.WriteString(RenderServerSignature(srv.Name, srv.Description, allowedInsts, matched))
		out.WriteByte('\n')
		items = append(items, buildSearchServerGroup(srv.Name, srv.Description, allowedInsts, matched))
		totalMatches += len(matched)
		serverMatches++
	}

	if serversOnly {
		if len(serverSummaries) == 0 {
			return SearchResult{
				Signatures: "// No matching servers found for this profile.",
				MatchCount: 0,
				Servers:    0,
			}
		}
		header := fmt.Sprintf("// Available servers in profile %q (%d server(s) — call search_tools({ server: \"<name>\", query: \"...\" }) to inspect tools):\n", profile.Name, len(serverSummaries))
		return SearchResult{
			Signatures: header + strings.Join(serverSummaries, "\n"),
			MatchCount: len(serverSummaries),
			Servers:    len(serverSummaries),
			Items:      serverOnlyItems,
		}
	}

	if totalMatches == 0 {
		return SearchResult{
			Signatures: "// No matching tools found for this profile.",
			MatchCount: 0,
			Servers:    0,
		}
	}

	signaturesText := strings.TrimSpace(out.String())
	if len(tokens) == 0 && serverFilter == "" && len(serverSummaries) > 1 {
		header := fmt.Sprintf("// Available servers in profile %q (%d server(s) — filter with server=\"<name>\" or detail=\"servers\"):\n%s\n\n", profile.Name, len(serverSummaries), strings.Join(serverSummaries, "\n"))
		signaturesText = header + signaturesText
	}

	return SearchResult{
		Signatures: signaturesText,
		MatchCount: totalMatches,
		Servers:    serverMatches,
		Items:      items,
	}
}

func formatServerSummaryLine(serverName, serverDesc string, instances []InstanceSummary, toolCount int) string {
	instParts := make([]string, 0, len(instances))
	for _, inst := range instances {
		instParts = append(instParts, fmt.Sprintf("%s: %s", inst.Name, inst.State))
	}
	line := fmt.Sprintf("// - %s [%s] (%d tools)", serverName, strings.Join(instParts, ", "), toolCount)
	if desc := strings.TrimSpace(serverDesc); desc != "" {
		line += " — " + sanitizeComment(desc, 140)
	}
	return line
}

func serverMatchesTokens(serverName, serverDesc string, instances []InstanceSummary, tokens []string) bool {
	if len(tokens) == 0 {
		return true
	}
	haystack := strings.ToLower(serverName + " " + serverDesc)
	for _, inst := range instances {
		haystack += " " + strings.ToLower(inst.Name+" "+inst.Description)
	}
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}

func buildSearchServerGroup(serverName, serverDesc string, instances []InstanceSummary, tools []domain.ToolInfo) SearchServerGroup {
	grp := SearchServerGroup{
		Server:      serverName,
		Namespace:   SafeIdent(serverName),
		Description: serverDesc,
		Instances:   instances,
		Tools:       make([]SearchToolItem, 0, len(tools)),
	}
	for _, t := range tools {
		tsArgs, opt := schemaToTS(t.InputSchema)
		grp.Tools = append(grp.Tools, SearchToolItem{
			Name:        t.Name,
			SafeName:    SafeIdent(t.Name),
			Description: t.Description,
			ArgsType:    tsArgs,
			Optional:    opt,
			InputSchema: t.InputSchema,
		})
	}
	return grp
}

func filterTools(serverName, serverDesc string, tools []domain.ToolInfo, tokens []string) []domain.ToolInfo {
	if len(tokens) == 0 {
		return tools
	}
	srvLower := strings.ToLower(serverName + " " + serverDesc)
	var matched []domain.ToolInfo
	for _, t := range tools {
		haystack := srvLower + " " + strings.ToLower(t.Name+" "+t.Description)
		if props, ok := t.InputSchema["properties"].(map[string]any); ok {
			for k := range props {
				haystack += " " + strings.ToLower(k)
			}
		}
		allHit := true
		for _, tok := range tokens {
			if !strings.Contains(haystack, tok) {
				allHit = false
				break
			}
		}
		if allHit {
			matched = append(matched, t)
		}
	}
	return matched
}

func tokenize(q string) []string {
	q = strings.TrimSpace(strings.ToLower(q))
	if q == "" || q == "*" {
		return nil
	}
	fields := strings.Fields(q)
	return fields
}

func mergeUniqueTools(dst, src []domain.ToolInfo) []domain.ToolInfo {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]bool, len(dst))
	for _, t := range dst {
		seen[t.Name] = true
	}
	for _, t := range src {
		if !seen[t.Name] {
			seen[t.Name] = true
			dst = append(dst, t)
		}
	}
	return dst
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
