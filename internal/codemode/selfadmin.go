package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

// SelfAdminTools returns the tool definitions exposed under codeway_mcp according to level.
// Workflow write tools (save_workflow/delete_workflow) require SelfAdminToolsForProfile with AllowWorkflowWrite enabled.
func SelfAdminTools(level domain.SelfManagementLevel) []domain.ToolInfo {
	return selfAdminTools(level, false, false)
}

// SelfAdminToolsForProfile returns the tool definitions exposed under codeway_mcp for a specific profile.
func SelfAdminToolsForProfile(profile domain.Profile) []domain.ToolInfo {
	return selfAdminTools(profile.SelfManagement, profile.AllowWorkflowWrite, profile.AllowSkillWrite)
}

// SelfAdminToolsForContext returns the tool definitions exposed under codeway_mcp respecting global settings.
func SelfAdminToolsForContext(profile domain.Profile, skillsEnabled bool) []domain.ToolInfo {
	return selfAdminTools(profile.SelfManagement, profile.AllowWorkflowWrite, profile.AllowSkillWrite, skillsEnabled)
}

func selfAdminTools(level domain.SelfManagementLevel, allowWorkflowWrite, allowSkillWrite bool, skillsEnabledOpt ...bool) []domain.ToolInfo {
	skillsEnabled := true
	if len(skillsEnabledOpt) > 0 {
		skillsEnabled = skillsEnabledOpt[0]
	}
	if level == "" || level == domain.SelfMgmtDisabled {
		return nil
	}

	readOnly := []domain.ToolInfo{
		{Name: "list_servers", Description: "List all configured MCP servers and their instances", InputSchema: map[string]any{}},
		{Name: "get_server_status", Description: "Get runtime status of server instances", InputSchema: objSchema(map[string]any{"server": strProp("Optional server name filter")}, nil)},
		{Name: "list_profiles", Description: "List all access profiles", InputSchema: map[string]any{}},
		{Name: "list_workflows", Description: "List saved reusable Code Mode workflows available to this profile", InputSchema: map[string]any{}},
		{Name: "get_workflow", Description: "Get a saved workflow definition and source code", InputSchema: objSchema(map[string]any{"name": strProp("Workflow slug")}, []string{"name"})},
		{Name: "query_logs", Description: "Query recent audit logs", InputSchema: objSchema(map[string]any{"server": strProp("Server filter"), "profile": strProp("Profile filter"), "limit": numProp("Max entries")}, nil)},
		{Name: "check_runtimes", Description: "Check availability of external runtimes (npx, uvx, python, etc.)", InputSchema: map[string]any{}},
	}
	if skillsEnabled {
		readOnly = append(readOnly,
			domain.ToolInfo{Name: "list_skills", Description: "List shared Skills (SKILL.md playbooks) available to this profile", InputSchema: map[string]any{}},
			domain.ToolInfo{Name: "get_skill", Description: "Read a shared Skill's SKILL.md instructions", InputSchema: objSchema(map[string]any{"name": strProp("Skill slug")}, []string{"name"})},
		)
	}

	if level == domain.SelfMgmtReadOnly {
		return readOnly
	}

	admin := []domain.ToolInfo{
		{Name: "install_server", Description: "Install/register a new MCP server", InputSchema: objSchema(map[string]any{
			"name": strProp("Unique server slug"), "command": strProp("Command for stdio"), "cwd": strProp("Working directory for stdio"), "args": arrProp("Arguments"), "publicEnv": arrProp("Env keys that should remain visible (unmasked)"), "url": strProp("URL for http/sse"), "type": strProp("stdio|sse|streamable-http"), "description": strProp("Description"), "lifecycle": strProp("lazy|always-on"), "startupTimeoutSec": numProp("Optional handshake/startup timeout in seconds"),
		}, []string{"name"})},
		{Name: "update_server", Description: "Update an existing MCP server without removing its instances or profile permissions (partial update; env/headers merge by default)", InputSchema: objSchema(map[string]any{
			"name":              strProp("Existing server slug"),
			"description":       strProp("Server description"),
			"sourceUrl":         strProp("Source repository or homepage URL"),
			"type":              strProp("Transport type (stdio|sse|streamable-http)"),
			"command":           strProp("Command for stdio"),
			"cwd":               strProp("Working directory for stdio"),
			"args":              arrProp("Command arguments"),
			"env":               objProp("Environment variables to set or update (merges with existing; set a key to null to remove it, or pass replaceEnv: true to replace all)"),
			"replaceEnv":        boolProp("If true, replace env entirely instead of merging with existing keys"),
			"publicEnv":         arrProp("Env keys that should remain visible (unmasked) in API/UI responses"),
			"url":               strProp("URL for http/sse"),
			"headers":           objProp("HTTP headers to set or update (merges with existing; set a key to null to remove it, or pass replaceHeaders: true to replace all)"),
			"replaceHeaders":    boolProp("If true, replace headers entirely instead of merging with existing keys"),
			"lifecycle":         strProp("Lifecycle mode (lazy|always-on)"),
			"idleTimeoutSec":    numProp("Idle timeout in seconds"),
			"startupTimeoutSec": numProp("Handshake/startup timeout in seconds"),
			"disabled":          boolProp("Disable or enable the entire server"),
		}, []string{"name"})},
		{Name: "import_servers_json", Description: "Import one or more MCP servers from flexible JSON", InputSchema: objSchema(map[string]any{"rawJson": strProp("Raw JSON config")}, []string{"rawJson"})},
		{Name: "remove_server", Description: "Remove an MCP server", InputSchema: objSchema(map[string]any{"name": strProp("Server name")}, []string{"name"})},
		{Name: "set_server_enabled", Description: "Enable or disable a server or specific instance", InputSchema: objSchema(map[string]any{"name": strProp("Server name"), "instance": strProp("Optional instance name"), "enabled": boolProp("Enable state")}, []string{"name", "enabled"})},
		{Name: "restart_server", Description: "Start or restart a server instance", InputSchema: objSchema(map[string]any{"name": strProp("Server name"), "instance": strProp("Instance name (default: default)")}, []string{"name"})},
		{Name: "add_instance", Description: "Add a named configuration instance to an existing server", InputSchema: objSchema(map[string]any{
			"server":         strProp("Server name"),
			"instance":       strProp("New instance slug"),
			"description":       strProp("Instance context description"),
			"cwd":               strProp("Optional working directory override for stdio"),
			"args":              arrProp("Optional command arguments override"),
			"env":               objProp("Optional environment variables map"),
			"publicEnv":         arrProp("Optional env keys that should remain visible (unmasked)"),
			"url":            strProp("Optional URL override for http/sse"),
			"headers":        objProp("Optional HTTP headers map"),
			"lifecycle":         strProp("Optional lifecycle override (lazy|always-on)"),
			"idleTimeoutSec":    numProp("Optional idle timeout in seconds"),
			"startupTimeoutSec": numProp("Optional handshake/startup timeout in seconds"),
			"disabled":          boolProp("Whether the instance starts disabled"),
		}, []string{"server", "instance"})},
		{Name: "update_instance", Description: "Update an existing named instance on a server (partial update; env/headers merge by default)", InputSchema: objSchema(map[string]any{
			"server":         strProp("Server name"),
			"instance":       strProp("Existing instance slug"),
			"description":    strProp("Instance context description"),
			"cwd":            strProp("Working directory override for stdio"),
			"args":           arrProp("Command arguments override"),
			"env":               objProp("Environment variables to set or update (merges with existing; set a key to null to remove it, or pass replaceEnv: true to replace all)"),
			"replaceEnv":     boolProp("If true, replace env entirely instead of merging with existing keys"),
			"publicEnv":      arrProp("Env keys that should remain visible (unmasked) in API/UI responses"),
			"url":            strProp("URL override for http/sse"),
			"headers":        objProp("HTTP headers to set or update (merges with existing; set a key to null to remove it, or pass replaceHeaders: true to replace all)"),
			"replaceHeaders": boolProp("If true, replace headers entirely instead of merging with existing keys"),
			"lifecycle":         strProp("Lifecycle override (lazy|always-on)"),
			"idleTimeoutSec":    numProp("Idle timeout in seconds"),
			"startupTimeoutSec": numProp("Handshake/startup timeout in seconds"),
			"disabled":          boolProp("Disable or enable this instance"),
		}, []string{"server", "instance"})},
		{Name: "remove_instance", Description: "Remove a named configuration instance from an existing server", InputSchema: objSchema(map[string]any{
			"server":   strProp("Server name"),
			"instance": strProp("Instance slug to remove"),
		}, []string{"server", "instance"})},
		{Name: "create_profile", Description: "Create a new access profile", InputSchema: objSchema(map[string]any{"name": strProp("Profile slug"), "description": strProp("Description"), "selfManagement": strProp("disabled|readonly|admin")}, []string{"name"})},
		{Name: "update_profile", Description: "Update an existing profile", InputSchema: objSchema(map[string]any{"name": strProp("Profile name")}, []string{"name"})},
		{Name: "delete_profile", Description: "Delete an access profile (cannot delete active session profile)", InputSchema: objSchema(map[string]any{"name": strProp("Profile name")}, []string{"name"})},
	}

	if allowWorkflowWrite {
		admin = append(admin,
			domain.ToolInfo{Name: "save_workflow", Description: "Create or update a saved reusable Code Mode workflow (virtual tool under workflows.*)", InputSchema: objSchema(map[string]any{
				"name":        strProp("Unique workflow slug"),
				"description": strProp("What the workflow does"),
				"code":        strProp("Async TypeScript/JavaScript body (receives global `args` object)"),
				"inputSchema": objProp("Optional JSON Schema describing `args`"),
				"profiles":    arrProp("Optional list of allowed profile names (empty = all profiles)"),
				"tags":        arrProp("Optional search tags"),
				"disabled":    boolProp("Disable or enable the workflow"),
			}, []string{"name", "code"})},
			domain.ToolInfo{Name: "delete_workflow", Description: "Delete a saved workflow", InputSchema: objSchema(map[string]any{"name": strProp("Workflow slug")}, []string{"name"})},
		)
	}
	if skillsEnabled && allowSkillWrite {
		admin = append(admin,
			domain.ToolInfo{Name: "save_skill", Description: "Propose or update a shared Skill (SKILL.md). Always saved as draft for human review before activation.", InputSchema: objSchema(map[string]any{
				"name":        strProp("Unique skill slug"),
				"description": strProp("When and why to use this skill"),
				"content":     strProp("Markdown body of SKILL.md (without YAML frontmatter)"),
				"profiles":    arrProp("Optional list of allowed profile names (empty = all profiles)"),
				"tags":        arrProp("Optional search tags"),
			}, []string{"name", "content"})},
			domain.ToolInfo{Name: "delete_skill", Description: "Delete a shared Skill", InputSchema: objSchema(map[string]any{"name": strProp("Skill slug")}, []string{"name"})},
		)
	}

	return append(readOnly, admin...)
}

// ExecuteSelfAdmin dispatches internal codeway_mcp tool calls with strict level checks and self-protection.
func ExecuteSelfAdmin(
	ctx context.Context,
	store *config.Store,
	sup *supervisor.Supervisor,
	logs *logstore.Store,
	callerProfile domain.Profile,
	toolName string,
	args map[string]any,
) (any, error) {
	if callerProfile.SelfManagement == "" || callerProfile.SelfManagement == domain.SelfMgmtDisabled {
		return nil, fmt.Errorf("SELF_MANAGEMENT_DISABLED: profile %q does not allow codeway_mcp access", callerProfile.Name)
	}

	isWrite := !isReadOnlyTool(toolName)
	if isWrite && callerProfile.SelfManagement != domain.SelfMgmtAdmin {
		return nil, fmt.Errorf("ACCESS_DENIED: tool %q requires admin selfManagement level", toolName)
	}
	if (toolName == "save_workflow" || toolName == "delete_workflow") && !callerProfile.AllowWorkflowWrite {
		return nil, fmt.Errorf("ACCESS_DENIED: workflow creation/modification by LLM is disabled for profile %q (enable allowWorkflowWrite in profile settings)", callerProfile.Name)
	}
	if (toolName == "list_skills" || toolName == "get_skill" || toolName == "save_skill" || toolName == "delete_skill") && store.GetSettings().SkillsDisabled {
		return nil, fmt.Errorf("SKILLS_DISABLED: Skills feature is disabled globally in Settings")
	}
	if (toolName == "save_skill" || toolName == "delete_skill") && !callerProfile.AllowSkillWrite {
		return nil, fmt.Errorf("ACCESS_DENIED: skill creation/modification by LLM is disabled for profile %q (enable allowSkillWrite in profile settings)", callerProfile.Name)
	}

	switch toolName {
	case "list_servers":
		return domain.MaskServers(store.GetServers()), nil

	case "get_server_status":
		filterSrv, _ := args["server"].(string)
		var out []domain.InstanceStatus
		for _, st := range sup.GetStatuses() {
			if filterSrv == "" || st.ServerName == filterSrv {
				out = append(out, st)
			}
		}
		return out, nil

	case "list_profiles":
		return store.GetProfiles(), nil

	case "list_workflows":
		all := store.GetWorkflows()
		if callerProfile.SelfManagement == domain.SelfMgmtAdmin {
			return all, nil
		}
		var out []domain.Workflow
		for _, wf := range all {
			if wf.AllowsProfile(callerProfile.Name) {
				out = append(out, wf)
			}
		}
		return out, nil

	case "get_workflow":
		name, _ := args["name"].(string)
		wf, ok := store.GetWorkflow(name)
		if !ok {
			return nil, fmt.Errorf("workflow %q not found", name)
		}
		if callerProfile.SelfManagement != domain.SelfMgmtAdmin && !wf.AllowsProfile(callerProfile.Name) {
			return nil, fmt.Errorf("ACCESS_DENIED: workflow %q is not allowed for profile %q", name, callerProfile.Name)
		}
		return wf, nil

	case "save_workflow":
		name, _ := args["name"].(string)
		if err := domain.ValidateSlug(name); err != nil {
			return nil, err
		}
		code, _ := args["code"].(string)
		if code == "" {
			return nil, fmt.Errorf("workflow code cannot be empty")
		}
		var saved domain.Workflow
		err := store.UpdateWorkflows(func(wfs []domain.Workflow) ([]domain.Workflow, error) {
			idx := -1
			for i, w := range wfs {
				if w.Name == name {
					idx = i
					break
				}
			}
			wf := domain.Workflow{Name: name, Code: code}
			if idx >= 0 {
				wf = wfs[idx]
				wf.Code = code
			}
			if d, ok := args["description"].(string); ok {
				wf.Description = d
			}
			if sc, ok := args["inputSchema"].(map[string]any); ok {
				wf.InputSchema = sc
			}
			if profs, ok := extractStringSlice(args["profiles"]); ok {
				wf.Profiles = profs
			}
			if tags, ok := extractStringSlice(args["tags"]); ok {
				wf.Tags = tags
			}
			if dis, ok := args["disabled"].(bool); ok {
				wf.Disabled = dis
			}
			wf.UpdatedAt = time.Now().UTC()
			if idx >= 0 {
				wfs[idx] = wf
			} else {
				wfs = append(wfs, wf)
			}
			saved = wf
			return wfs, nil
		})
		if err != nil {
			return nil, err
		}
		return saved, nil

	case "delete_workflow":
		name, _ := args["name"].(string)
		found := false
		err := store.UpdateWorkflows(func(wfs []domain.Workflow) ([]domain.Workflow, error) {
			var next []domain.Workflow
			for _, w := range wfs {
				if w.Name == name {
					found = true
					continue
				}
				next = append(next, w)
			}
			if !found {
				return nil, fmt.Errorf("workflow %q not found", name)
			}
			return next, nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"removed": name}, nil

	case "list_skills":
		all := store.GetSkills()
		var out []domain.Skill
		for _, sk := range all {
			if !sk.AllowsProfile(callerProfile.Name) {
				continue
			}
			if callerProfile.SelfManagement != domain.SelfMgmtAdmin && !sk.IsActive() {
				continue
			}
			cp := sk
			cp.Content = ""
			cp.Raw = ""
			out = append(out, cp)
		}
		return out, nil

	case "get_skill":
		name, _ := args["name"].(string)
		sk, ok := store.GetSkill(name)
		if !ok {
			return nil, fmt.Errorf("skill %q not found", name)
		}
		if !sk.AllowsProfile(callerProfile.Name) {
			return nil, fmt.Errorf("ACCESS_DENIED: skill %q is not allowed for profile %q", name, callerProfile.Name)
		}
		if callerProfile.SelfManagement != domain.SelfMgmtAdmin && !sk.IsActive() {
			return nil, fmt.Errorf("SKILL_DRAFT: skill %q is awaiting human approval", name)
		}
		return sk, nil

	case "save_skill":
		name, _ := args["name"].(string)
		if err := domain.ValidateSlug(name); err != nil {
			return nil, err
		}
		content, _ := args["content"].(string)
		if content == "" {
			return nil, fmt.Errorf("skill content cannot be empty")
		}
		sk := domain.Skill{
			Name:    name,
			Content: content,
			Status:  "draft", // Always save LLM-authored skills as draft to prevent silent prompt injection
		}
		if existing, ok := store.GetSkill(name); ok {
			sk.Description = existing.Description
			sk.SourceURL = existing.SourceURL
			sk.Profiles = existing.Profiles
			sk.Tags = existing.Tags
		}
		if d, ok := args["description"].(string); ok {
			sk.Description = d
		}
		if profs, ok := extractStringSlice(args["profiles"]); ok {
			sk.Profiles = profs
		}
		if tags, ok := extractStringSlice(args["tags"]); ok {
			sk.Tags = tags
		}
		saved, err := store.SaveSkill(sk)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"name":    saved.Name,
			"status":  saved.Status,
			"message": "Skill saved as draft; awaiting human approval in CodewayMCP UI before becoming active.",
		}, nil

	case "delete_skill":
		name, _ := args["name"].(string)
		if err := store.DeleteSkill(name); err != nil {
			return nil, err
		}
		return map[string]any{"removed": name}, nil

	case "query_logs":
		if logs == nil {
			return []domain.LogEntry{}, nil
		}
		f := logstore.QueryFilters{Limit: 50}
		if v, ok := args["server"].(string); ok {
			f.Server = v
		}
		if callerProfile.SelfManagement == domain.SelfMgmtReadOnly {
			// Read-only profiles can only inspect their own audit trail.
			f.Profile = callerProfile.Name
		} else if v, ok := args["profile"].(string); ok {
			f.Profile = v
		}
		if v, ok := args["limit"].(float64); ok && v > 0 {
			f.Limit = int(v)
		}
		return logs.Query(f)

	case "check_runtimes":
		return supervisor.CheckRuntimes(store.GetServers()), nil

	case "install_server":
		rawBytes, _ := json.Marshal(args)
		var srv domain.ServerConfig
		if err := json.Unmarshal(rawBytes, &srv); err != nil {
			return nil, err
		}
		if err := domain.ValidateSlug(srv.Name); err != nil {
			return nil, err
		}
		servers := store.GetServers()
		for _, existing := range servers {
			if existing.Name == srv.Name {
				return nil, fmt.Errorf("server %q already exists", srv.Name)
			}
		}
		if srv.SourceURL == "" {
			srv.SourceURL = config.DetectSourceURL(srv)
		}
		servers = append(servers, srv)
		if err := store.SaveServers(servers); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return srv, nil

	case "update_server":
		srvName, _ := args["name"].(string)
		var updated domain.ServerConfig
		if err := store.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
			for i, s := range servers {
				if s.Name != srvName {
					continue
				}
				next := s
				applyServerFields(&next, args)
				next = domain.MergeMaskedServerSecrets(next, s)
				servers[i] = next
				updated = next
				return servers, nil
			}
			return nil, fmt.Errorf("server %q not found", srvName)
		}); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return domain.MaskServerConfig(updated), nil

	case "import_servers_json":
		rawJSON, _ := args["rawJson"].(string)
		singleName, _ := args["name"].(string)
		parsed, err := config.ParseFlexibleImport(rawJSON, singleName)
		if err != nil {
			return nil, err
		}
		servers := store.GetServers()
		existing := make(map[string]bool)
		for _, s := range servers {
			existing[s.Name] = true
		}
		var added []string
		for _, srv := range parsed {
			if existing[srv.Name] {
				continue
			}
			servers = append(servers, srv)
			added = append(added, srv.Name)
		}
		if err := store.SaveServers(servers); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"imported": added}, nil

	case "remove_server":
		name, _ := args["name"].(string)
		servers := store.GetServers()
		var next []domain.ServerConfig
		found := false
		for _, s := range servers {
			if s.Name == name {
				found = true
				continue
			}
			next = append(next, s)
		}
		if !found {
			return nil, fmt.Errorf("server %q not found", name)
		}
		if err := store.SaveServers(next); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"removed": name}, nil

	case "set_server_enabled":
		name, _ := args["name"].(string)
		instName, _ := args["instance"].(string)
		enabled, _ := args["enabled"].(bool)
		if err := store.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
			for i, s := range servers {
				if s.Name != name {
					continue
				}
				if instName == "" || (instName == "default" && len(s.Instances) == 0) {
					servers[i].Disabled = !enabled
					return servers, nil
				}
				instFound := false
				for j, inst := range s.Instances {
					if inst.Name == instName {
						servers[i].Instances[j].Disabled = !enabled
						instFound = true
						break
					}
				}
				if !instFound {
					return nil, fmt.Errorf("instance %q not found on server %q", instName, name)
				}
				return servers, nil
			}
			return nil, fmt.Errorf("server %q not found", name)
		}); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"server": name, "instance": instName, "enabled": enabled}, nil

	case "restart_server":
		name, _ := args["name"].(string)
		instName, _ := args["instance"].(string)
		if instName == "" {
			instName = "default"
		}
		if err := sup.StartInstance(ctx, name, instName); err != nil {
			return nil, err
		}
		return map[string]any{"restarted": name + "/" + instName}, nil

	case "add_instance":
		srvName, _ := args["server"].(string)
		instName, _ := args["instance"].(string)
		if err := domain.ValidateSlug(instName); err != nil {
			return nil, err
		}
		var created domain.InstanceConfig
		if err := store.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
			for i, s := range servers {
				if s.Name != srvName {
					continue
				}
				for _, existing := range s.Instances {
					if existing.Name == instName {
						return nil, fmt.Errorf("instance %q already exists on %q", instName, srvName)
					}
				}
				inst := domain.InstanceConfig{Name: instName}
				applyInstanceFields(&inst, args, true)
				servers[i].Instances = append(servers[i].Instances, inst)
				created = inst
				return servers, nil
			}
			return nil, fmt.Errorf("server %q not found", srvName)
		}); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"server": srvName, "instance": domain.MaskInstanceConfig(created)}, nil

	case "update_instance":
		srvName, _ := args["server"].(string)
		instName, _ := args["instance"].(string)
		var updated domain.InstanceConfig
		if err := store.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
			for i, s := range servers {
				if s.Name != srvName {
					continue
				}
				for j, existing := range s.Instances {
					if existing.Name != instName {
						continue
					}
					next := existing
					applyInstanceFields(&next, args, false)
					next = domain.MergeMaskedInstanceSecrets(next, existing)
					servers[i].Instances[j] = next
					updated = next
					return servers, nil
				}
				return nil, fmt.Errorf("instance %q not found on server %q", instName, srvName)
			}
			return nil, fmt.Errorf("server %q not found", srvName)
		}); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"server": srvName, "instance": domain.MaskInstanceConfig(updated)}, nil

	case "remove_instance":
		srvName, _ := args["server"].(string)
		instName, _ := args["instance"].(string)
		if err := store.UpdateServers(func(servers []domain.ServerConfig) ([]domain.ServerConfig, error) {
			for i, s := range servers {
				if s.Name != srvName {
					continue
				}
				var next []domain.InstanceConfig
				found := false
				for _, existing := range s.Instances {
					if existing.Name == instName {
						found = true
						continue
					}
					next = append(next, existing)
				}
				if !found {
					return nil, fmt.Errorf("instance %q not found on server %q", instName, srvName)
				}
				servers[i].Instances = next
				return servers, nil
			}
			return nil, fmt.Errorf("server %q not found", srvName)
		}); err != nil {
			return nil, err
		}
		sup.SyncFromConfig()
		return map[string]any{"server": srvName, "removed": instName}, nil

	case "create_profile":
		rawBytes, _ := json.Marshal(args)
		var prof domain.Profile
		if err := json.Unmarshal(rawBytes, &prof); err != nil {
			return nil, err
		}
		if err := domain.ValidateSlug(prof.Name); err != nil {
			return nil, err
		}
		if prof.Access == nil {
			prof.Access = make(map[string]domain.ProfileServerAccess)
		}
		if prof.SelfManagement == "" {
			prof.SelfManagement = domain.SelfMgmtDisabled
		}
		profiles := store.GetProfiles()
		for _, p := range profiles {
			if p.Name == prof.Name {
				return nil, fmt.Errorf("profile %q already exists", prof.Name)
			}
		}
		if err := config.ValidateAllowedProfiles(&prof, profiles); err != nil {
			return nil, err
		}
		profiles = append(profiles, prof)
		if err := store.SaveProfiles(profiles); err != nil {
			return nil, err
		}
		return prof, nil

	case "update_profile":
		name, _ := args["name"].(string)
		// Self-protection: prevent downgrading own selfManagement
		if name == callerProfile.Name {
			if sm, ok := args["selfManagement"].(string); ok && sm != string(domain.SelfMgmtAdmin) {
				return nil, fmt.Errorf("SELF_PROTECTION_VIOLATION: cannot downgrade selfManagement on active profile %q", name)
			}
		}
		profiles := store.GetProfiles()
		idx := -1
		for i, p := range profiles {
			if p.Name == name {
				idx = i
				break
			}
		}
		if idx == -1 {
			return nil, fmt.Errorf("profile %q not found", name)
		}
		if desc, ok := args["description"].(string); ok {
			profiles[idx].Description = desc
		}
		if sm, ok := args["selfManagement"].(string); ok {
			profiles[idx].SelfManagement = domain.SelfManagementLevel(sm)
		}
		if accRaw, ok := args["access"]; ok {
			b, _ := json.Marshal(accRaw)
			var acc map[string]domain.ProfileServerAccess
			if err := json.Unmarshal(b, &acc); err == nil {
				profiles[idx].Access = acc
			}
		}
		if apRaw, ok := args["allowedProfiles"]; ok {
			b, _ := json.Marshal(apRaw)
			var ap []string
			if err := json.Unmarshal(b, &ap); err == nil {
				profiles[idx].AllowedProfiles = ap
			}
		}
		if err := config.ValidateAllowedProfiles(&profiles[idx], profiles); err != nil {
			return nil, err
		}
		if err := store.SaveProfiles(profiles); err != nil {
			return nil, err
		}
		return profiles[idx], nil

	case "delete_profile":
		name, _ := args["name"].(string)
		if name == callerProfile.Name {
			return nil, fmt.Errorf("SELF_PROTECTION_VIOLATION: cannot delete the currently active profile %q", name)
		}
		profiles := store.GetProfiles()
		var next []domain.Profile
		found := false
		for _, p := range profiles {
			if p.Name == name {
				found = true
				continue
			}
			next = append(next, p)
		}
		if !found {
			return nil, fmt.Errorf("profile %q not found", name)
		}
		if err := store.SaveProfiles(next); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": name}, nil

	default:
		return nil, fmt.Errorf("unknown codeway_mcp tool %q", toolName)
	}
}

func isReadOnlyTool(name string) bool {
	switch name {
	case "list_servers", "get_server_status", "list_profiles", "list_workflows", "get_workflow", "list_skills", "get_skill", "query_logs", "check_runtimes":
		return true
	default:
		return false
	}
}

func objSchema(props map[string]any, req []string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}

func strProp(desc string) map[string]any  { return map[string]any{"type": "string", "description": desc} }
func numProp(desc string) map[string]any  { return map[string]any{"type": "number", "description": desc} }
func boolProp(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
func arrProp(desc string) map[string]any  { return map[string]any{"type": "array", "description": desc} }
func objProp(desc string) map[string]any  { return map[string]any{"type": "object", "description": desc} }

func applyServerFields(srv *domain.ServerConfig, args map[string]any) {
	if d, ok := args["description"].(string); ok {
		srv.Description = d
	}
	if su, ok := args["sourceUrl"].(string); ok {
		srv.SourceURL = su
	}
	if tp, ok := args["type"].(string); ok {
		srv.Type = domain.TransportType(tp)
	}
	if cmd, ok := args["command"].(string); ok {
		srv.Command = cmd
	}
	if cwd, ok := args["cwd"].(string); ok {
		srv.Cwd = cwd
	}
	if u, ok := args["url"].(string); ok {
		srv.URL = u
	}
	if lc, ok := args["lifecycle"].(string); ok {
		srv.Lifecycle = domain.LifecycleMode(lc)
	}
	if dis, ok := args["disabled"].(bool); ok {
		srv.Disabled = dis
	}
	if sec, ok := args["idleTimeoutSec"].(float64); ok {
		srv.IdleTimeoutSec = int(sec)
	}
	if sec, ok := args["startupTimeoutSec"].(float64); ok {
		srv.StartupTimeoutSec = int(sec)
	}
	if parsedArgs, ok := extractStringSlice(args["args"]); ok {
		srv.Args = parsedArgs
	}
	if pubEnv, ok := extractStringSlice(args["publicEnv"]); ok {
		srv.PublicEnv = pubEnv
	}
	srv.Env = applyMapArg(srv.Env, args, "env", "replaceEnv", false)
	srv.Headers = applyMapArg(srv.Headers, args, "headers", "replaceHeaders", false)
}

func applyInstanceFields(inst *domain.InstanceConfig, args map[string]any, replaceAll bool) {
	if d, ok := args["description"].(string); ok {
		inst.Description = d
	}
	if cwd, ok := args["cwd"].(string); ok {
		inst.Cwd = cwd
	}
	if u, ok := args["url"].(string); ok {
		inst.URL = u
	}
	if lc, ok := args["lifecycle"].(string); ok {
		inst.Lifecycle = domain.LifecycleMode(lc)
	}
	if dis, ok := args["disabled"].(bool); ok {
		inst.Disabled = dis
	}
	if sec, ok := args["idleTimeoutSec"].(float64); ok {
		inst.IdleTimeoutSec = int(sec)
	}
	if sec, ok := args["startupTimeoutSec"].(float64); ok {
		inst.StartupTimeoutSec = int(sec)
	}
	if parsedArgs, ok := extractStringSlice(args["args"]); ok {
		inst.Args = parsedArgs
	}
	if pubEnv, ok := extractStringSlice(args["publicEnv"]); ok {
		inst.PublicEnv = pubEnv
	}
	inst.Env = applyMapArg(inst.Env, args, "env", "replaceEnv", replaceAll)
	inst.Headers = applyMapArg(inst.Headers, args, "headers", "replaceHeaders", replaceAll)
}

func extractStringSlice(raw any) ([]string, bool) {
	if rawArgs, ok := raw.([]any); ok {
		out := make([]string, 0, len(rawArgs))
		for _, item := range rawArgs {
			if s, ok := item.(string); ok {
				out = append(out, s)
			} else if item != nil {
				out = append(out, fmt.Sprintf("%v", item))
			}
		}
		return out, true
	}
	if strArgs, ok := raw.([]string); ok {
		return append([]string(nil), strArgs...), true
	}
	return nil, false
}

func applyMapArg(existing map[string]string, args map[string]any, key, replaceKey string, replaceAll bool) map[string]string {
	replaceFlag, _ := args[replaceKey].(bool)
	replace := replaceAll || replaceFlag
	if raw, ok := args[key].(map[string]any); ok {
		return mergeStringMap(existing, raw, replace)
	}
	if strMap, ok := args[key].(map[string]string); ok {
		return mergeStringMapDirect(existing, strMap, replace)
	}
	return existing
}

func mergeStringMap(existing map[string]string, incoming map[string]any, replace bool) map[string]string {
	var out map[string]string
	if replace || existing == nil {
		out = make(map[string]string, len(incoming))
	} else {
		out = make(map[string]string, len(existing)+len(incoming))
		for k, v := range existing {
			out[k] = v
		}
	}
	for k, v := range incoming {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = fmt.Sprintf("%v", v)
	}
	return out
}

func mergeStringMapDirect(existing map[string]string, incoming map[string]string, replace bool) map[string]string {
	var out map[string]string
	if replace || existing == nil {
		out = make(map[string]string, len(incoming))
	} else {
		out = make(map[string]string, len(existing)+len(incoming))
		for k, v := range existing {
			out[k] = v
		}
	}
	for k, v := range incoming {
		out[k] = v
	}
	return out
}
