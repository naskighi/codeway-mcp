package codemode

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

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

// SearchServerGroup groups matching tools, resources, and prompts by server/namespace for UI cards.
type SearchServerGroup struct {
	Server      string                `json:"server"`
	Namespace   string                `json:"namespace"`
	Description string                `json:"description,omitempty"`
	Instances   []InstanceSummary     `json:"instances"`
	Tools       []SearchToolItem      `json:"tools"`
	Resources   []domain.ResourceInfo `json:"resources,omitempty"`
	Prompts     []domain.PromptInfo   `json:"prompts,omitempty"`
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
			selfTools := SelfAdminToolsForContext(profile, !settings.SkillsDisabled)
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

	// 1b. Virtual saved workflows server (workflows.*) filtered by profile
	if serverFilter == "" || serverFilter == "workflows" {
		var wfTools []domain.ToolInfo
		for _, wf := range store.GetWorkflows() {
			if wf.Disabled || !wf.AllowsProfile(profile.Name) {
				continue
			}
			wfTools = append(wfTools, wf.ToToolInfo())
		}
		if len(wfTools) > 0 {
			wfInsts := []InstanceSummary{{Name: "default", State: domain.StateOnline}}
			wfDesc := "Saved reusable Code Mode workflows (virtual tools)"
			if !serversOnly || serverMatchesTokens("workflows", wfDesc, wfInsts, tokens) {
				serverSummaries = append(serverSummaries, formatServerSummaryLine("workflows", wfDesc, wfInsts, len(wfTools)))
				if serversOnly {
					serverOnlyItems = append(serverOnlyItems, buildSearchServerGroup("workflows", wfDesc, wfInsts, nil))
				}
			}
			if !serversOnly {
				matched := filterTools("workflows", wfDesc, wfTools, tokens)
				if len(matched) > 0 && totalMatches < limit {
					if totalMatches+len(matched) > limit {
						matched = matched[:maxInt(1, limit-totalMatches)]
					}
					sig := RenderServerSignature("workflows", wfDesc, wfInsts, matched)
					out.WriteString(sig)
					out.WriteByte('\n')
					items = append(items, buildSearchServerGroup("workflows", wfDesc, wfInsts, matched))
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
		var resources []domain.ResourceInfo
		var prompts []domain.PromptInfo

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
			if cat, ok := sup.GetCatalog(srv.Name, eff.InstanceName); ok {
				if len(cat.Tools) > 0 {
					tools = mergeUniqueTools(tools, cat.Tools)
				}
				if len(cat.Resources) > 0 {
					resources = mergeUniqueResources(resources, cat.Resources)
				}
				if len(cat.Prompts) > 0 {
					prompts = mergeUniquePrompts(prompts, cat.Prompts)
				}
			}
		}

		if len(allowedInsts) == 0 || (len(tools) == 0 && len(resources) == 0 && len(prompts) == 0) {
			continue
		}

		if !serversOnly || serverMatchesTokens(srv.Name, srv.Description, allowedInsts, tokens) {
			serverSummaries = append(serverSummaries, formatServerSummaryLineCounts(srv.Name, srv.Description, allowedInsts, len(tools), len(resources), len(prompts)))
			if serversOnly {
				serverOnlyItems = append(serverOnlyItems, buildSearchServerGroup(srv.Name, srv.Description, allowedInsts, nil))
			}
		}
		if serversOnly {
			continue
		}

		matched := filterTools(srv.Name, srv.Description, tools, tokens)
		matchedRes := filterResources(srv.Name, srv.Description, resources, tokens)
		matchedPrompts := filterPrompts(srv.Name, srv.Description, prompts, tokens)
		if len(matched) == 0 && len(matchedRes) == 0 && len(matchedPrompts) == 0 {
			continue
		}
		if totalMatches >= limit {
			continue
		}
		if totalMatches+len(matched) > limit {
			matched = matched[:maxInt(0, limit-totalMatches)]
		}

		out.WriteString(RenderServerSignatureFull(srv.Name, srv.Description, allowedInsts, matched, matchedRes, matchedPrompts))
		out.WriteByte('\n')
		grp := buildSearchServerGroup(srv.Name, srv.Description, allowedInsts, matched)
		grp.Resources = matchedRes
		grp.Prompts = matchedPrompts
		items = append(items, grp)
		totalMatches += len(matched) + len(matchedRes) + len(matchedPrompts)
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
	return formatServerSummaryLineCounts(serverName, serverDesc, instances, toolCount, 0, 0)
}

func formatServerSummaryLineCounts(serverName, serverDesc string, instances []InstanceSummary, toolCount, resCount, promptCount int) string {
	instParts := make([]string, 0, len(instances))
	for _, inst := range instances {
		instParts = append(instParts, fmt.Sprintf("%s: %s", inst.Name, inst.State))
	}
	counts := []string{fmt.Sprintf("%d tools", toolCount)}
	if resCount > 0 {
		counts = append(counts, fmt.Sprintf("%d resources", resCount))
	}
	if promptCount > 0 {
		counts = append(counts, fmt.Sprintf("%d prompts", promptCount))
	}
	line := fmt.Sprintf("// - %s [%s] (%s)", serverName, strings.Join(instParts, ", "), strings.Join(counts, ", "))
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
	srvNorm := normalizeSearchText(serverName + " " + serverDesc)
	type scoredTool struct {
		tool  domain.ToolInfo
		hits  int
		score int
	}
	var allMatched []scoredTool
	var partialMatched []scoredTool

	for _, t := range tools {
		nameNorm := normalizeSearchText(t.Name)
		descNorm := normalizeSearchText(t.Description)
		var propBuf strings.Builder
		if props, ok := t.InputSchema["properties"].(map[string]any); ok {
			for k := range props {
				propBuf.WriteByte(' ')
				propBuf.WriteString(normalizeSearchText(k))
			}
		}
		propNorm := propBuf.String()

		hits := 0
		score := 0
		for _, tok := range tokens {
			tokHits := 0
			if strings.Contains(nameNorm, tok) {
				score += 8
				tokHits++
				if nameNorm == tok {
					score += 6
				}
			}
			if strings.Contains(srvNorm, tok) {
				score += 4
				tokHits++
			}
			if strings.Contains(descNorm, tok) {
				score += 2
				tokHits++
			}
			if strings.Contains(propNorm, tok) {
				score += 2
				tokHits++
			}
			if tokHits > 0 {
				hits++
			}
		}
		if hits == len(tokens) {
			allMatched = append(allMatched, scoredTool{tool: t, hits: hits, score: score})
		} else if hits > 0 && len(tokens) > 1 {
			partialMatched = append(partialMatched, scoredTool{tool: t, hits: hits, score: score})
		}
	}

	chosen := allMatched
	if len(chosen) == 0 {
		chosen = partialMatched
	}
	sort.SliceStable(chosen, func(i, j int) bool {
		if chosen[i].hits != chosen[j].hits {
			return chosen[i].hits > chosen[j].hits
		}
		return chosen[i].score > chosen[j].score
	})
	out := make([]domain.ToolInfo, len(chosen))
	for i, c := range chosen {
		out[i] = c.tool
	}
	return out
}

func tokenize(q string) []string {
	q = strings.TrimSpace(q)
	if q == "" || q == "*" {
		return nil
	}
	norm := normalizeSearchText(q)
	fields := strings.Fields(norm)
	for i, f := range fields {
		if len(f) >= 4 && strings.HasSuffix(f, "s") && !strings.HasSuffix(f, "ss") {
			fields[i] = f[:len(f)-1]
		}
	}
	return fields
}

func normalizeSearchText(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	var prev rune
	for _, r := range s {
		if unicode.IsUpper(r) && prev != 0 && unicode.IsLower(prev) {
			b.WriteByte(' ')
		}
		prev = r
		switch r {
		case '_', '-', '/', '.':
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(foldDiacritic(unicode.ToLower(r)))
	}
	return b.String()
}

func foldDiacritic(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ã', 'ä', 'å':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'õ', 'ö':
		return 'o'
	case 'ú', 'ù', 'û', 'ü':
		return 'u'
	case 'ç':
		return 'c'
	case 'ñ':
		return 'n'
	default:
		return r
	}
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

func mergeUniqueResources(dst, src []domain.ResourceInfo) []domain.ResourceInfo {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]bool, len(dst))
	for _, r := range dst {
		seen[r.URI] = true
	}
	for _, r := range src {
		if !seen[r.URI] {
			seen[r.URI] = true
			dst = append(dst, r)
		}
	}
	return dst
}

func mergeUniquePrompts(dst, src []domain.PromptInfo) []domain.PromptInfo {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]bool, len(dst))
	for _, p := range dst {
		seen[p.Name] = true
	}
	for _, p := range src {
		if !seen[p.Name] {
			seen[p.Name] = true
			dst = append(dst, p)
		}
	}
	return dst
}

func filterResources(serverName, serverDesc string, resources []domain.ResourceInfo, tokens []string) []domain.ResourceInfo {
	if len(tokens) == 0 || len(resources) == 0 {
		return resources
	}
	srvNorm := normalizeSearchText(serverName + " " + serverDesc)
	var out []domain.ResourceInfo
	for _, r := range resources {
		hay := srvNorm + " " + normalizeSearchText(r.URI+" "+r.Name+" "+r.Description+" "+r.MimeType)
		allHit := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) {
				allHit = false
				break
			}
		}
		if allHit {
			out = append(out, r)
		}
	}
	return out
}

func filterPrompts(serverName, serverDesc string, prompts []domain.PromptInfo, tokens []string) []domain.PromptInfo {
	if len(tokens) == 0 || len(prompts) == 0 {
		return prompts
	}
	srvNorm := normalizeSearchText(serverName + " " + serverDesc)
	var out []domain.PromptInfo
	for _, p := range prompts {
		var argBuf strings.Builder
		for _, a := range p.Arguments {
			argBuf.WriteByte(' ')
			argBuf.WriteString(normalizeSearchText(a.Name + " " + a.Description))
		}
		hay := srvNorm + " " + normalizeSearchText(p.Name+" "+p.Description) + argBuf.String()
		allHit := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) {
				allHit = false
				break
			}
		}
		if allHit {
			out = append(out, p)
		}
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
