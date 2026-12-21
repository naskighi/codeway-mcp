package codemode

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/google/uuid"
	"github.com/naskighi/codeway-mcp/internal/domain"
)

const maxProgramCacheEntries = 128

type cachedProgram struct {
	key  string
	prog *goja.Program
}

type programCache struct {
	mu    sync.Mutex
	items map[string]*list.Element
	order *list.List
}

func newProgramCache() *programCache {
	return &programCache{
		items: make(map[string]*list.Element, maxProgramCacheEntries),
		order: list.New(),
	}
}

func (c *programCache) compile(code string) (*goja.Program, error) {
	sum := sha256.Sum256([]byte(code))
	key := hex.EncodeToString(sum[:])

	c.mu.Lock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		prog := el.Value.(*cachedProgram).prog
		c.mu.Unlock()
		return prog, nil
	}
	c.mu.Unlock()

	// Wrap user code in async IIFE so top-level await and return work naturally.
	wrappedTS := fmt.Sprintf("export default (async function __main__() {\n%s\n})();", code)
	tr := api.Transform(wrappedTS, api.TransformOptions{
		Loader: api.LoaderTS,
		Target: api.ES2020,
		Format: api.FormatCommonJS,
	})
	if len(tr.Errors) > 0 {
		e := tr.Errors[0]
		loc := ""
		if e.Location != nil {
			loc = fmt.Sprintf(" (line %d, col %d)", maxInt(1, e.Location.Line-1), e.Location.Column)
		}
		return nil, fmt.Errorf("TypeScript syntax error%s: %s", loc, e.Text)
	}

	execScript := fmt.Sprintf("var module = { exports: {} }; var exports = module.exports;\n%s\nmodule.exports.default;", string(tr.Code))
	prog, err := goja.Compile("__main__.js", execScript, false)
	if err != nil {
		return nil, fmt.Errorf("JS compile error: %w", err)
	}

	c.mu.Lock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		p := el.Value.(*cachedProgram).prog
		c.mu.Unlock()
		return p, nil
	}
	el := c.order.PushFront(&cachedProgram{key: key, prog: prog})
	c.items[key] = el
	for c.order.Len() > maxProgramCacheEntries {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.order.Remove(back)
		delete(c.items, back.Value.(*cachedProgram).key)
	}
	c.mu.Unlock()
	return prog, nil
}

// installWebAPIs injects safe, deterministic JS/Web primitives (sleep, setTimeout, URL, atob/btoa,
// TextEncoder/TextDecoder, crypto.randomUUID, structuredClone) into the isolated VM.
func installWebAPIs(vm *goja.Runtime, execCtx context.Context, enqueueTask func(func()), onFatal func(error)) {
	var timerSeq atomic.Int64
	var timersMu sync.Mutex
	timers := make(map[int64]chan struct{})

	_ = vm.Set("sleep", func(call goja.FunctionCall) goja.Value {
		ms := int64(0)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			ms = call.Arguments[0].ToInteger()
		}
		if ms < 0 {
			ms = 0
		}
		p, resolve, reject := vm.NewPromise()
		go func() {
			t := time.NewTimer(time.Duration(ms) * time.Millisecond)
			defer t.Stop()
			select {
			case <-execCtx.Done():
				enqueueTask(func() {
					if err := reject(vm.NewGoError(execCtx.Err())); err != nil {
						onFatal(err)
					}
				})
			case <-t.C:
				enqueueTask(func() {
					if err := resolve(goja.Undefined()); err != nil {
						onFatal(err)
					}
				})
			}
		}()
		return vm.ToValue(p)
	})

	_ = vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("setTimeout requires a callback function"))
		}
		fn, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			panic(vm.NewTypeError("setTimeout first argument must be a function"))
		}
		ms := int64(0)
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			ms = call.Arguments[1].ToInteger()
		}
		if ms < 0 {
			ms = 0
		}
		var cbArgs []goja.Value
		if len(call.Arguments) > 2 {
			cbArgs = append(cbArgs, call.Arguments[2:]...)
		}
		id := timerSeq.Add(1)
		cancelCh := make(chan struct{})
		timersMu.Lock()
		timers[id] = cancelCh
		timersMu.Unlock()

		go func() {
			t := time.NewTimer(time.Duration(ms) * time.Millisecond)
			defer t.Stop()
			select {
			case <-execCtx.Done():
				return
			case <-cancelCh:
				return
			case <-t.C:
				enqueueTask(func() {
					timersMu.Lock()
					delete(timers, id)
					timersMu.Unlock()
					if _, err := fn(goja.Undefined(), cbArgs...); err != nil {
						onFatal(err)
					}
				})
			}
		}()
		return vm.ToValue(id)
	})

	_ = vm.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			id := call.Arguments[0].ToInteger()
			timersMu.Lock()
			if ch, ok := timers[id]; ok {
				delete(timers, id)
				close(ch)
			}
			timersMu.Unlock()
		}
		return goja.Undefined()
	})

	_ = vm.Set("btoa", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("btoa requires 1 argument"))
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString([]byte(call.Arguments[0].String())))
	})

	_ = vm.Set("atob", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("atob requires 1 argument"))
		}
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(call.Arguments[0].String()))
		if err != nil {
			panic(vm.NewTypeError("Invalid base64 string: %v", err))
		}
		return vm.ToValue(string(b))
	})

	_ = vm.Set("structuredClone", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		return vm.ToValue(call.Arguments[0].Export())
	})

	cryptoObj := vm.NewObject()
	_ = cryptoObj.Set("randomUUID", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(uuid.NewString())
	})
	_ = vm.Set("crypto", cryptoObj)

	_ = vm.Set("TextEncoder", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		_ = obj.Set("encoding", "utf-8")
		_ = obj.Set("encode", func(c goja.FunctionCall) goja.Value {
			s := ""
			if len(c.Arguments) > 0 && !goja.IsUndefined(c.Arguments[0]) {
				s = c.Arguments[0].String()
			}
			b := []byte(s)
			ab := vm.NewArrayBuffer(b)
			ta, err := vm.New(vm.Get("Uint8Array"), vm.ToValue(ab))
			if err != nil {
				return vm.ToValue(b)
			}
			return ta
		})
		return nil
	})

	_ = vm.Set("TextDecoder", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		_ = obj.Set("encoding", "utf-8")
		_ = obj.Set("decode", func(c goja.FunctionCall) goja.Value {
			if len(c.Arguments) == 0 || goja.IsUndefined(c.Arguments[0]) || goja.IsNull(c.Arguments[0]) {
				return vm.ToValue("")
			}
			exp := c.Arguments[0].Export()
			switch v := exp.(type) {
			case []byte:
				return vm.ToValue(string(v))
			case goja.ArrayBuffer:
				return vm.ToValue(string(v.Bytes()))
			case []any:
				b := make([]byte, len(v))
				for i, item := range v {
					if n, ok := item.(int64); ok {
						b[i] = byte(n)
					} else if f, ok := item.(float64); ok {
						b[i] = byte(f)
					}
				}
				return vm.ToValue(string(b))
			default:
				return vm.ToValue(fmt.Sprintf("%v", v))
			}
		})
		return nil
	})

	_ = vm.Set("URLSearchParams", func(call goja.ConstructorCall) *goja.Object {
		vals := url.Values{}
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			raw := call.Arguments[0].String()
			raw = strings.TrimPrefix(raw, "?")
			if parsed, err := url.ParseQuery(raw); err == nil {
				vals = parsed
			}
		}
		return buildURLSearchParamsObj(vm, vals)
	})

	_ = vm.Set("URL", func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("URL requires at least 1 argument"))
		}
		raw := call.Arguments[0].String()
		u, err := url.Parse(raw)
		if err != nil {
			panic(vm.NewTypeError("Invalid URL: %v", err))
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			baseU, err := url.Parse(call.Arguments[1].String())
			if err != nil {
				panic(vm.NewTypeError("Invalid base URL: %v", err))
			}
			u = baseU.ResolveReference(u)
		}
		obj := call.This
		_ = obj.Set("href", u.String())
		_ = obj.Set("protocol", u.Scheme+":")
		_ = obj.Set("host", u.Host)
		_ = obj.Set("hostname", u.Hostname())
		_ = obj.Set("port", u.Port())
		_ = obj.Set("pathname", u.Path)
		search := ""
		if u.RawQuery != "" {
			search = "?" + u.RawQuery
		}
		_ = obj.Set("search", search)
		_ = obj.Set("searchParams", buildURLSearchParamsObj(vm, u.Query()))
		_ = obj.Set("hash", func() string {
			if u.Fragment != "" {
				return "#" + u.Fragment
			}
			return ""
		}())
		_ = obj.Set("toString", func(goja.FunctionCall) goja.Value { return vm.ToValue(u.String()) })
		return nil
	})
}

func buildURLSearchParamsObj(vm *goja.Runtime, vals url.Values) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("get", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			return goja.Null()
		}
		k := c.Arguments[0].String()
		if !vals.Has(k) {
			return goja.Null()
		}
		return vm.ToValue(vals.Get(k))
	})
	_ = obj.Set("getAll", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			return vm.ToValue([]string{})
		}
		return vm.ToValue(vals[c.Arguments[0].String()])
	})
	_ = obj.Set("has", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			return vm.ToValue(false)
		}
		return vm.ToValue(vals.Has(c.Arguments[0].String()))
	})
	_ = obj.Set("set", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) >= 2 {
			vals.Set(c.Arguments[0].String(), c.Arguments[1].String())
		}
		return goja.Undefined()
	})
	_ = obj.Set("append", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) >= 2 {
			vals.Add(c.Arguments[0].String(), c.Arguments[1].String())
		}
		return goja.Undefined()
	})
	_ = obj.Set("delete", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) >= 1 {
			vals.Del(c.Arguments[0].String())
		}
		return goja.Undefined()
	})
	_ = obj.Set("toString", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(vals.Encode())
	})
	return obj
}

const mcpPreludeJS = `
(function() {
  if (typeof mcp !== 'object' || !mcp) return;
  mcp.retry = async function(fn, opts) {
    const attempts = Math.max(1, (opts && opts.attempts) || 3);
    const backoffMs = Math.max(0, (opts && opts.backoffMs) || 250);
    let lastErr;
    for (let i = 0; i < attempts; i++) {
      try {
        return await fn(i);
      } catch (e) {
        lastErr = e;
        if (i < attempts - 1 && backoffMs > 0) {
          await sleep(backoffMs * Math.pow(2, i));
        }
      }
    }
    throw lastErr;
  };
  mcp.parallel = async function(items, concurrency, fn) {
    const list = Array.from(items || []);
    const limit = Math.max(1, Math.min(Number(concurrency) || 4, list.length || 1));
    const results = new Array(list.length);
    let idx = 0;
    async function worker() {
      while (idx < list.length) {
        const cur = idx++;
        results[cur] = await fn(list[cur], cur);
      }
    }
    const workers = [];
    for (let i = 0; i < limit; i++) workers.push(worker());
    await Promise.all(workers);
    return results;
  };
})();
`

func truncateUTF8Bytes(b []byte, maxBytes int) string {
	if maxBytes <= 0 || len(b) <= maxBytes {
		return string(b)
	}
	cut := b[:maxBytes]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut) + "... [truncated]"
}

func suggestSimilarTools(tools []domain.ToolInfo, requested string) []string {
	if len(tools) == 0 || requested == "" {
		return nil
	}
	reqLower := strings.ToLower(requested)
	type cand struct {
		name string
		dist int
	}
	var cands []cand
	for _, t := range tools {
		tLower := strings.ToLower(t.Name)
		if tLower == reqLower {
			return nil
		}
		d := levenshtein(reqLower, tLower)
		if strings.Contains(tLower, reqLower) || strings.Contains(reqLower, tLower) {
			if d > 2 {
				d = 2
			}
		}
		if d <= 4 {
			cands = append(cands, cand{name: t.Name, dist: d})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].dist != cands[j].dist {
			return cands[i].dist < cands[j].dist
		}
		return cands[i].name < cands[j].name
	})
	if len(cands) > 3 {
		cands = cands[:3]
	}
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.name
	}
	return out
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}
