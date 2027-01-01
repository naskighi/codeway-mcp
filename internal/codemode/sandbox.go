package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"runtime/metrics"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/google/uuid"
	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/mcpproto"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
)

// ExecRequest is the input to Code Mode execute.
type ExecRequest struct {
	Code      string
	TimeoutMs int
	Args      map[string]any
	ParentID  string
}

type workflowDepthKey struct{}

const maxWorkflowDepth = 3

func workflowDepth(ctx context.Context) int {
	if v, ok := ctx.Value(workflowDepthKey{}).(int); ok {
		return v
	}
	return 0
}

func withWorkflowDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, workflowDepthKey{}, depth)
}

// SubCallTrace records an individual MCP call made inside an execute script.
type SubCallTrace struct {
	Server     string `json:"server"`
	Instance   string `json:"instance"`
	Tool       string `json:"tool"`
	DurationMs int64  `json:"durationMs"`
	Success    bool   `json:"success"`
	Error      string `json:"error,omitempty"`
}

// ExecResult is the structured output returned from Code Mode execute.
type ExecResult struct {
	Value     any            `json:"value"`
	Logs      []string       `json:"logs,omitempty"`
	Calls     int            `json:"calls"`
	Traces    []SubCallTrace `json:"traces,omitempty"`
	Duration  int64          `json:"durationMs"`
	Truncated bool           `json:"truncated,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// Sandbox executes LLM-generated TypeScript/JavaScript in an isolated goja VM
// with strict timeouts, call limits, output truncation, and profile-scoped MCP bridges.
type Sandbox struct {
	store *config.Store
	sup   *supervisor.Supervisor
	logs  *logstore.Store
	cache *programCache
}

// NewSandbox creates a Sandbox bound to store, supervisor and logstore.
func NewSandbox(store *config.Store, sup *supervisor.Supervisor, logs *logstore.Store) *Sandbox {
	return &Sandbox{store: store, sup: sup, logs: logs, cache: newProgramCache()}
}

// Execute transpiles TypeScript to ES2020 JS via esbuild and runs it in an isolated sandbox.
func (sb *Sandbox) Execute(ctx context.Context, profile domain.Profile, req ExecRequest) (*ExecResult, error) {
	if strings.TrimSpace(req.Code) == "" {
		return nil, fmt.Errorf("code cannot be empty")
	}

	limits := sb.effectiveLimits(profile)
	timeoutMs := limits.ScriptTimeoutMs
	if req.TimeoutMs > 0 && req.TimeoutMs < timeoutMs {
		timeoutMs = req.TimeoutMs
	}
	if timeoutMs <= 0 {
		timeoutMs = 60000
	}

	prog, err := sb.cache.compile(req.Code)
	if err != nil {
		return nil, err
	}

	startTime := time.Now()
	execID := uuid.NewString()
	parentID := req.ParentID
	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))

	// Watchdog: interrupt synchronous infinite loops on timeout/cancel or excessive heap growth.
	// Uses lock-free runtime/metrics instead of runtime.ReadMemStats to avoid global STW pauses.
	var baseHeap uint64
	var memLimitBytes uint64
	if limits.MaxMemoryMB > 0 {
		baseHeap = readLiveHeapBytes()
		memLimitBytes = uint64(limits.MaxMemoryMB) * 1024 * 1024
	}

	doneWatchdog := make(chan struct{})
	defer close(doneWatchdog)
	go func() {
		var memTicker *time.Ticker
		var memTickCh <-chan time.Time
		if memLimitBytes > 0 {
			memTicker = time.NewTicker(75 * time.Millisecond)
			memTickCh = memTicker.C
			defer memTicker.Stop()
		}
		for {
			select {
			case <-execCtx.Done():
				vm.Interrupt("execution timeout exceeded")
				return
			case <-memTickCh:
				cur := readLiveHeapBytes()
				if cur < baseHeap {
					baseHeap = cur
				}
				if cur-baseHeap > memLimitBytes {
					vm.Interrupt(fmt.Sprintf("memory limit exceeded (%d MB)", limits.MaxMemoryMB))
					return
				}
			case <-doneWatchdog:
				return
			}
		}
	}()

	var callCount atomic.Int64
	var logsBuf []string
	var traces []SubCallTrace
	var fatalVMErr error
	taskBuf := 64
	if limits.MaxToolCalls > taskBuf {
		taskBuf = limits.MaxToolCalls
	}
	tasks := make(chan func(), taskBuf)
	enqueueTask := func(fn func()) {
		select {
		case tasks <- fn:
		case <-execCtx.Done():
		}
	}

	// Inject isolated console (capped at 200 lines, 8 KiB/line, 64 KiB total)
	const maxLogLineBytes = 8 * 1024
	const maxTotalLogBytes = 64 * 1024
	totalLogBytes := 0
	consoleObj := vm.NewObject()
	captureLog := func(level string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			if len(logsBuf) >= 200 || totalLogBytes >= maxTotalLogBytes {
				return goja.Undefined()
			}
			var parts []string
			for _, arg := range call.Arguments {
				parts = append(parts, formatJSValue(arg))
			}
			prefix := ""
			if level != "log" {
				prefix = "[" + level + "] "
			}
			line := prefix + strings.Join(parts, " ")
			if len(line) > maxLogLineBytes {
				line = truncateUTF8Bytes([]byte(line), maxLogLineBytes)
			}
			totalLogBytes += len(line)
			logsBuf = append(logsBuf, line)
			return goja.Undefined()
		}
	}
	_ = consoleObj.Set("log", captureLog("log"))
	_ = consoleObj.Set("info", captureLog("info"))
	_ = consoleObj.Set("warn", captureLog("warn"))
	_ = consoleObj.Set("error", captureLog("error"))
	_ = vm.Set("console", consoleObj)

	installWebAPIs(vm, execCtx, enqueueTask, func(err error) {
		if fatalVMErr == nil {
			fatalVMErr = err
		}
	})

	// Helper to settle an async MCP operation as a goja.Promise on the VM goroutine
	dispatchPromise := func(serverName, instanceName, traceName string, fn func(tCtx context.Context) (any, error)) *goja.Promise {
		p, resolve, reject := vm.NewPromise()
		n := callCount.Add(1)
		if int(n) > limits.MaxToolCalls {
			if err := reject(vm.NewTypeError("Maximum MCP tool call limit (%d) exceeded", limits.MaxToolCalls)); err != nil && fatalVMErr == nil {
				fatalVMErr = err
			}
			return p
		}
		go func() {
			tStart := time.Now()
			toolTimeout := time.Duration(limits.ToolTimeoutMs) * time.Millisecond
			if toolTimeout <= 0 {
				toolTimeout = 30 * time.Second
			}
			tCtx, tCancel := context.WithTimeout(execCtx, toolTimeout)
			defer tCancel()

			var outVal any
			var callErr error
			if serverName != "codeway_mcp" && serverName != "workflows" && !profile.AllowsInstance(serverName, instanceName) {
				callErr = fmt.Errorf("ACCESS_DENIED: instance %s/%s is not allowed for profile %q", serverName, instanceName, profile.Name)
			} else {
				outVal, callErr = fn(tCtx)
			}
			dur := time.Since(tStart).Milliseconds()
			enqueueTask(func() {
				trEntry := SubCallTrace{
					Server:     serverName,
					Instance:   instanceName,
					Tool:       traceName,
					DurationMs: dur,
					Success:    callErr == nil,
				}
				if callErr != nil {
					trEntry.Error = callErr.Error()
				}
				traces = append(traces, trEntry)
				var cbErr error
				if callErr != nil {
					cbErr = reject(vm.NewGoError(callErr))
				} else {
					cbErr = resolve(outVal)
				}
				if cbErr != nil && fatalVMErr == nil {
					fatalVMErr = cbErr
				}
			})
		}()
		return p
	}

	dispatchResourceRead := func(serverName, instanceName, uri string) *goja.Promise {
		return dispatchPromise(serverName, instanceName, "$readResource:"+uri, func(tCtx context.Context) (any, error) {
			return sb.sup.ReadResource(tCtx, serverName, instanceName, uri)
		})
	}

	dispatchPromptGet := func(serverName, instanceName, name string, args map[string]string) *goja.Promise {
		return dispatchPromise(serverName, instanceName, "$getPrompt:"+name, func(tCtx context.Context) (any, error) {
			return sb.sup.GetPrompt(tCtx, serverName, instanceName, name, args)
		})
	}

	// Helper to invoke a tool asynchronously via goroutine and settle goja.Promise on the VM goroutine
	dispatchMCPCall := func(serverName, instanceName, toolName string, args map[string]any) *goja.Promise {
		p, resolve, reject := vm.NewPromise()
		n := callCount.Add(1)
		if int(n) > limits.MaxToolCalls {
			if err := reject(vm.NewTypeError("Maximum MCP tool call limit (%d) exceeded", limits.MaxToolCalls)); err != nil && fatalVMErr == nil {
				fatalVMErr = err
			}
			return p
		}

		go func() {
			tStart := time.Now()
			toolTimeout := time.Duration(limits.ToolTimeoutMs) * time.Millisecond
			if toolTimeout <= 0 {
				toolTimeout = 30 * time.Second
			}
			tCtx, tCancel := context.WithTimeout(execCtx, toolTimeout)
			defer tCancel()

			var outVal any
			var callErr error
			if serverName == "codeway_mcp" {
				outVal, callErr = ExecuteSelfAdmin(tCtx, sb.store, sb.sup, sb.logs, profile, toolName, args)
				if sb.logs != nil {
					resStatus := "success"
					errStr := ""
					if callErr != nil {
						resStatus = "error"
						errStr = callErr.Error()
					}
					reqJSON, _ := json.Marshal(args)
					respJSON, _ := json.Marshal(outVal)
					sb.logs.Record(logstore.LogEntry{
						Type:            "self_admin",
						Profile:         profile.Name,
						Server:          "codeway_mcp",
						Instance:        "default",
						Tool:            toolName,
						Result:          resStatus,
						DurationMs:      time.Since(tStart).Milliseconds(),
						ParentID:        execID,
						RequestPayload:  string(reqJSON),
						ResponsePayload: firstNonEmpty(errStr, string(respJSON)),
					})
				}
			} else if serverName == "workflows" {
				depth := workflowDepth(tCtx)
				if depth >= maxWorkflowDepth {
					callErr = fmt.Errorf("WORKFLOW_MAX_DEPTH: nested workflow call depth limit (%d) exceeded", maxWorkflowDepth)
				} else {
					wf, ok := sb.store.GetWorkflow(toolName)
					if !ok {
						callErr = fmt.Errorf("NOT_FOUND: workflow %q does not exist", toolName)
					} else if wf.Disabled {
						callErr = fmt.Errorf("WORKFLOW_DISABLED: workflow %q is disabled", toolName)
					} else if !wf.AllowsProfile(profile.Name) {
						callErr = fmt.Errorf("ACCESS_DENIED: workflow %q is not allowed for profile %q", toolName, profile.Name)
					} else {
						wfArgs := args
						if wfArgs == nil {
							wfArgs = map[string]any{}
						}
						wfRes, wfErr := sb.Execute(withWorkflowDepth(tCtx, depth+1), profile, ExecRequest{
							Code:      WrapWorkflowCode(wf.Code, wf.InputSchema),
							TimeoutMs: limits.ToolTimeoutMs,
							Args:      wfArgs,
							ParentID:  execID,
						})
						if wfErr != nil {
							callErr = wfErr
						} else if wfRes != nil {
							outVal = wfRes.Value
						}
					}
				}
				if sb.logs != nil {
					resStatus := "success"
					errStr := ""
					if callErr != nil {
						resStatus = "error"
						errStr = callErr.Error()
					}
					reqJSON, _ := json.Marshal(args)
					respJSON, _ := json.Marshal(outVal)
					sb.logs.Record(logstore.LogEntry{
						Type:            "workflow_call",
						Profile:         profile.Name,
						Server:          "workflows",
						Instance:        "default",
						Tool:            toolName,
						Result:          resStatus,
						DurationMs:      time.Since(tStart).Milliseconds(),
						ParentID:        execID,
						RequestPayload:  string(reqJSON),
						ResponsePayload: firstNonEmpty(errStr, string(respJSON)),
					})
				}
			} else {
				if !profile.AllowsInstance(serverName, instanceName) {
					callErr = fmt.Errorf("ACCESS_DENIED: instance %s/%s is not allowed for profile %q", serverName, instanceName, profile.Name)
				} else {
					res, err := sb.sup.CallTool(tCtx, serverName, instanceName, toolName, args)
					if err != nil {
						callErr = err
					} else if res.IsError {
						outVal = extractToolText(res)
						callErr = fmt.Errorf("%v", outVal)
					} else {
						outVal = extractToolValue(res)
					}
					if callErr != nil {
						if cat, ok := sb.sup.GetCatalog(serverName, instanceName); ok {
							if sugg := suggestSimilarTools(cat.Tools, toolName); len(sugg) > 0 {
								callErr = fmt.Errorf("%w (similar tools on %s: %s)", callErr, serverName, strings.Join(sugg, ", "))
							}
						}
					}
				}
				if sb.logs != nil {
					resStatus := "success"
					errStr := ""
					if callErr != nil {
						resStatus = "error"
						errStr = callErr.Error()
					}
					reqJSON, _ := json.Marshal(args)
					respJSON, _ := json.Marshal(outVal)
					sb.logs.Record(logstore.LogEntry{
						Type:            "tool_call",
						Profile:         profile.Name,
						Server:          serverName,
						Instance:        instanceName,
						Tool:            toolName,
						Result:          resStatus,
						DurationMs:      time.Since(tStart).Milliseconds(),
						ParentID:        execID,
						RequestPayload:  string(reqJSON),
						ResponsePayload: firstNonEmpty(errStr, string(respJSON)),
					})
				}
			}

			dur := time.Since(tStart).Milliseconds()
			enqueueTask(func() {
				trEntry := SubCallTrace{
					Server:     serverName,
					Instance:   instanceName,
					Tool:       toolName,
					DurationMs: dur,
					Success:    callErr == nil,
				}
				if callErr != nil {
					trEntry.Error = callErr.Error()
				}
				traces = append(traces, trEntry)
				var cbErr error
				if callErr != nil {
					cbErr = reject(vm.NewGoError(callErr))
				} else {
					cbErr = resolve(outVal)
				}
				if cbErr != nil && fatalVMErr == nil {
					fatalVMErr = cbErr
				}
			})
		}()

		return p
	}

	// Build server proxies for every allowed server in the profile
	settings := sb.store.GetSettings()
	defaultIdle := settings.DefaultIdleMinutes * 60

	buildServerProxy := func(srvName string, defaultInst string, tools []domain.ToolInfo) *goja.Object {
		var makeInstObj func(instName string, isRoot bool) *goja.Object
		makeInstObj = func(instName string, isRoot bool) *goja.Object {
			known := make(map[string]goja.Value, len(tools)*2+4)
			var keys []string
			addKnown := func(k string, v goja.Value) {
				if _, exists := known[k]; !exists {
					keys = append(keys, k)
				}
				known[k] = v
			}

			for _, t := range tools {
				toolName := t.Name
				fn := vm.ToValue(func(call goja.FunctionCall) goja.Value {
					var args map[string]any
					if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
						exported := call.Arguments[0].Export()
						if m, ok := exported.(map[string]any); ok {
							args = m
						}
					}
					return vm.ToValue(dispatchMCPCall(srvName, instName, toolName, args))
				})
				addKnown(toolName, fn)
				if safe := SafeIdent(toolName); safe != toolName {
					if _, collision := known[safe]; !collision {
						addKnown(safe, fn)
					}
				}
			}
			if srvName != "codeway_mcp" && srvName != "workflows" {
				addKnown("$readResource", vm.ToValue(func(call goja.FunctionCall) goja.Value {
					if len(call.Arguments) == 0 {
						panic(vm.NewTypeError("$readResource(uri) requires a URI"))
					}
					return vm.ToValue(dispatchResourceRead(srvName, instName, call.Arguments[0].String()))
				}))
				addKnown("$getPrompt", vm.ToValue(func(call goja.FunctionCall) goja.Value {
					if len(call.Arguments) == 0 {
						panic(vm.NewTypeError("$getPrompt(name, args?) requires a prompt name"))
					}
					pArgs := map[string]string{}
					if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
						if m, ok := call.Arguments[1].Export().(map[string]any); ok {
							for k, v := range m {
								pArgs[k] = fmt.Sprintf("%v", v)
							}
						}
					}
					return vm.ToValue(dispatchPromptGet(srvName, instName, call.Arguments[0].String(), pArgs))
				}))
			}
			if isRoot {
				addKnown("with", vm.ToValue(func(call goja.FunctionCall) goja.Value {
					if len(call.Arguments) == 0 {
						panic(vm.NewTypeError("with(instance) requires an instance name"))
					}
					return makeInstObj(call.Arguments[0].String(), false)
				}))
			}

			return vm.NewDynamicObject(&dynamicServerProxy{
				vm:       vm,
				srvName:  srvName,
				instName: instName,
				known:    known,
				keys:     keys,
				dispatch: dispatchMCPCall,
			})
		}

		return makeInstObj(defaultInst, true)
	}

	// Inject authorized servers
	for _, srv := range sb.store.GetServers() {
		if srv.Disabled {
			continue
		}
		ident := SafeIdent(srv.Name)
		if ident == "console" || ident == "mcp" || ident == "codeway_mcp" || ident == "workflows" || ident == "args" {
			continue // reserved sandbox globals; still reachable via mcp.call(srv.Name, ...)
		}
		effs := srv.ResolveInstances(defaultIdle)
		var allowedInsts []string
		var tools []domain.ToolInfo
		for _, eff := range effs {
			if eff.Disabled || !profile.AllowsInstance(srv.Name, eff.InstanceName) {
				continue
			}
			allowedInsts = append(allowedInsts, eff.InstanceName)
			if cat, ok := sb.sup.GetCatalog(srv.Name, eff.InstanceName); ok {
				tools = mergeUniqueTools(tools, cat.Tools)
			}
		}
		if len(allowedInsts) == 0 {
			continue
		}
		_ = vm.Set(ident, buildServerProxy(srv.Name, allowedInsts[0], tools))
	}

	// Inject codeway_mcp if enabled on profile
	if profile.SelfManagement == domain.SelfMgmtReadOnly || profile.SelfManagement == domain.SelfMgmtAdmin {
		selfTools := SelfAdminToolsForContext(profile, !settings.SkillsDisabled)
		_ = vm.Set("codeway_mcp", buildServerProxy("codeway_mcp", "default", selfTools))
	}

	// Inject authorized saved workflows as virtual tools under `workflows.*`
	var wfTools []domain.ToolInfo
	for _, wf := range sb.store.GetWorkflows() {
		if wf.Disabled || !wf.AllowsProfile(profile.Name) {
			continue
		}
		wfTools = append(wfTools, wf.ToToolInfo())
	}
	if len(wfTools) > 0 {
		_ = vm.Set("workflows", buildServerProxy("workflows", "default", wfTools))
	}

	// Inject `args` for workflow executions (always an object when present)
	if req.Args != nil {
		_ = vm.Set("args", req.Args)
	}

	// Inject mcp helper (readResource, getPrompt, call)
	mcpHelper := vm.NewObject()
	_ = mcpHelper.Set("call", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("mcp.call(server, tool, args?, instance?) requires server and tool"))
		}
		srv := call.Arguments[0].String()
		tool := call.Arguments[1].String()
		var args map[string]any
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			if m, ok := call.Arguments[2].Export().(map[string]any); ok {
				args = m
			}
		}
		inst := "default"
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
			inst = call.Arguments[3].String()
		}
		return vm.ToValue(dispatchMCPCall(srv, inst, tool, args))
	})
	_ = mcpHelper.Set("readResource", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("mcp.readResource(server, uri, instance?) requires server and uri"))
		}
		srv := call.Arguments[0].String()
		uri := call.Arguments[1].String()
		inst := "default"
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			inst = call.Arguments[2].String()
		}
		return vm.ToValue(dispatchResourceRead(srv, inst, uri))
	})
	_ = mcpHelper.Set("getPrompt", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("mcp.getPrompt(server, name, args?, instance?) requires server and name"))
		}
		srv := call.Arguments[0].String()
		name := call.Arguments[1].String()
		pArgs := map[string]string{}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			if m, ok := call.Arguments[2].Export().(map[string]any); ok {
				for k, v := range m {
					pArgs[k] = fmt.Sprintf("%v", v)
				}
			}
		}
		inst := "default"
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
			inst = call.Arguments[3].String()
		}
		return vm.ToValue(dispatchPromptGet(srv, inst, name, pArgs))
	})
	_ = vm.Set("mcp", mcpHelper)
	_, _ = vm.RunString(mcpPreludeJS)

	buildPartialResult := func(err error) *ExecResult {
		return &ExecResult{
			Logs:     logsBuf,
			Calls:    int(callCount.Load()),
			Traces:   traces,
			Duration: time.Since(startTime).Milliseconds(),
			Error:    err.Error(),
		}
	}

	// Run the compiled script
	val, err := vm.RunProgram(prog)
	if err != nil {
		sb.recordCodeExec(execID, parentID, profile.Name, req.Code, int(callCount.Load()), startTime, nil, err)
		return buildPartialResult(err), fmt.Errorf("execution error: %w", err)
	}

	// Drain async Promise tasks on VM goroutine until resolved/rejected, uncatchable VM error, or timeout
	if p, ok := val.Export().(*goja.Promise); ok {
		for p.State() == goja.PromiseStatePending && fatalVMErr == nil {
			select {
			case <-execCtx.Done():
				err := fmt.Errorf("execution timeout exceeded (%dms)", timeoutMs)
				sb.recordCodeExec(execID, parentID, profile.Name, req.Code, int(callCount.Load()), startTime, nil, err)
				return buildPartialResult(err), err
			case fn := <-tasks:
				fn()
			}
		}
		if fatalVMErr != nil {
			cancel()
			err := fmt.Errorf("execution error: %w", fatalVMErr)
			sb.recordCodeExec(execID, parentID, profile.Name, req.Code, int(callCount.Load()), startTime, nil, err)
			return buildPartialResult(err), err
		}
		if p.State() == goja.PromiseStateRejected {
			rejErr := fmt.Errorf("%s", formatJSError(p.Result()))
			sb.recordCodeExec(execID, parentID, profile.Name, req.Code, int(callCount.Load()), startTime, nil, rejErr)
			return buildPartialResult(rejErr), rejErr
		}
		val = p.Result()
	}

	var exported any
	if val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
		exported = val.Export()
	}

	truncated := false
	if limits.MaxOutputBytes > 0 && exported != nil {
		if b, err := json.Marshal(exported); err == nil && len(b) > limits.MaxOutputBytes {
			truncated = true
			exported = truncateUTF8Bytes(b, limits.MaxOutputBytes)
		}
	}

	res := &ExecResult{
		Value:     exported,
		Logs:      logsBuf,
		Calls:     int(callCount.Load()),
		Traces:    traces,
		Duration:  time.Since(startTime).Milliseconds(),
		Truncated: truncated,
	}
	sb.recordCodeExec(execID, parentID, profile.Name, req.Code, res.Calls, startTime, res, nil)
	return res, nil
}

func (sb *Sandbox) effectiveLimits(profile domain.Profile) domain.SandboxLimits {
	if profile.SandboxLimits != nil {
		return *profile.SandboxLimits
	}
	return sb.store.GetSettings().Sandbox
}

func (sb *Sandbox) recordCodeExec(execID, parentID, profileName, code string, calls int, start time.Time, res *ExecResult, err error) {
	if sb.logs == nil {
		return
	}
	status := "success"
	var respPayload string
	if err != nil {
		status = "error"
		respPayload = err.Error()
	} else if res != nil {
		b, _ := json.Marshal(res.Value)
		respPayload = string(b)
	}
	sb.logs.Record(logstore.LogEntry{
		ID:              execID,
		ParentID:        parentID,
		Type:            "code_exec",
		Profile:         profileName,
		Tool:            "execute",
		Event:           fmt.Sprintf("calls=%d", calls),
		Result:          status,
		DurationMs:      time.Since(start).Milliseconds(),
		RequestPayload:  code,
		ResponsePayload: respPayload,
	})
}

func extractToolText(res *mcpproto.ToolCallResult) string {
	var parts []string
	for _, c := range res.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func extractToolValue(res *mcpproto.ToolCallResult) any {
	if len(res.Content) == 1 && res.Content[0].Type == "text" {
		txt := strings.TrimSpace(res.Content[0].Text)
		if (strings.HasPrefix(txt, "{") && strings.HasSuffix(txt, "}")) ||
			(strings.HasPrefix(txt, "[") && strings.HasSuffix(txt, "]")) {
			var parsed any
			if err := json.Unmarshal([]byte(txt), &parsed); err == nil {
				return parsed
			}
		}
		return res.Content[0].Text
	}
	return res.Content
}

func formatJSValue(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	if obj, ok := v.(*goja.Object); ok && obj.ClassName() == "Error" {
		return formatJSError(v)
	}
	exp := v.Export()
	switch tv := exp.(type) {
	case string:
		return tv
	case map[string]any:
		if len(tv) == 0 {
			if obj, ok := v.(*goja.Object); ok {
				if s := extractErrorString(obj); s != "" {
					return s
				}
			}
		}
		b, err := json.Marshal(tv)
		if err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", tv)
	default:
		b, err := json.Marshal(tv)
		if err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", tv)
	}
}

func formatJSError(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	if obj, ok := v.(*goja.Object); ok {
		if s := extractErrorString(obj); s != "" {
			return s
		}
	}
	exp := v.Export()
	switch tv := exp.(type) {
	case string:
		return tv
	case error:
		return tv.Error()
	default:
		if b, err := json.Marshal(tv); err == nil && string(b) != "{}" {
			return string(b)
		}
		return v.String()
	}
}

func extractErrorString(obj *goja.Object) string {
	if obj == nil {
		return ""
	}
	if stackVal := obj.Get("stack"); stackVal != nil && !goja.IsUndefined(stackVal) && !goja.IsNull(stackVal) {
		if stackStr := strings.TrimSpace(stackVal.String()); stackStr != "" {
			return stackStr
		}
	}
	var name, msg string
	if nv := obj.Get("name"); nv != nil && !goja.IsUndefined(nv) && !goja.IsNull(nv) {
		name = nv.String()
	}
	if mv := obj.Get("message"); mv != nil && !goja.IsUndefined(mv) && !goja.IsNull(mv) {
		msg = mv.String()
	}
	if name != "" && msg != "" {
		return name + ": " + msg
	}
	if msg != "" {
		return msg
	}
	if name != "" {
		return name
	}
	return ""
}

func readLiveHeapBytes() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() == metrics.KindUint64 {
		return s[0].Value.Uint64()
	}
	return 0
}

type dynamicServerProxy struct {
	vm       *goja.Runtime
	srvName  string
	instName string
	known    map[string]goja.Value
	keys     []string
	dispatch func(srvName, instName, toolName string, args map[string]any) *goja.Promise
}

func (d *dynamicServerProxy) Get(key string) goja.Value {
	if v, ok := d.known[key]; ok {
		return v
	}
	switch key {
	case "then", "toJSON", "valueOf", "toString", "inspect", "constructor":
		return nil
	}
	if d.srvName == "codeway_mcp" || d.srvName == "workflows" {
		return nil
	}
	return d.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		var args map[string]any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			if m, ok := call.Arguments[0].Export().(map[string]any); ok {
				args = m
			}
		}
		return d.vm.ToValue(d.dispatch(d.srvName, d.instName, key, args))
	})
}

func (d *dynamicServerProxy) Set(string, goja.Value) bool { return false }
func (d *dynamicServerProxy) Has(key string) bool         { _, ok := d.known[key]; return ok }
func (d *dynamicServerProxy) Delete(string) bool          { return false }
func (d *dynamicServerProxy) Keys() []string              { return d.keys }

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var jsIdentRe = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*$`)

var reservedWorkflowParams = map[string]bool{
	"args": true, "console": true, "mcp": true, "codeway_mcp": true, "workflows": true,
	"sleep": true, "setTimeout": true, "clearTimeout": true, "crypto": true,
	"URL": true, "URLSearchParams": true, "TextEncoder": true, "TextDecoder": true,
	"atob": true, "btoa": true, "structuredClone": true,
}

// WrapWorkflowCode prepends destructured named parameters (with JSON Schema defaults)
// from inputSchema.properties so workflow bodies can reference parameters directly while
// preserving access to the global `args` object.
func WrapWorkflowCode(code string, inputSchema map[string]any) string {
	if len(inputSchema) == 0 {
		return code
	}
	props, ok := inputSchema["properties"].(map[string]any)
	if !ok || len(props) == 0 {
		return code
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		if !jsIdentRe.MatchString(k) || reservedWorkflowParams[k] {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return code
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if pm, ok := props[k].(map[string]any); ok {
			if def, hasDef := pm["default"]; hasDef {
				if raw, err := json.Marshal(def); err == nil {
					parts = append(parts, fmt.Sprintf("%s = %s", k, string(raw)))
					continue
				}
			}
		}
		parts = append(parts, k)
	}
	return fmt.Sprintf("const { %s } = (typeof args === 'object' && args) ? args : {};\n%s", strings.Join(parts, ", "), code)
}
