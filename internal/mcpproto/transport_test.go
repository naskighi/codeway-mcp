package mcpproto

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStdioTransport_CallNotifyAndClose(t *testing.T) {
	var notified string
	var notifyMu sync.Mutex

	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()

	tr := NewStdioTransport(stdinW, stdoutR, func(method string) {
		notifyMu.Lock()
		notified = method
		notifyMu.Unlock()
	})
	defer tr.Close()

	go func() {
		defer stdoutW.Close()
		sc := bufio.NewScanner(stdinR)
		for sc.Scan() {
			var req RPCRequest
			if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
				continue
			}
			if req.ID == nil {
				continue
			}
			// Emit a notification before the response
			_, _ = fmt.Fprintln(stdoutW, `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`)
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"echo": req.Method},
			})
			_, _ = fmt.Fprintln(stdoutW, string(resp))
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	raw, err := tr.Call(ctx, "ping", map[string]any{})
	if err != nil {
		t.Fatalf("StdioTransport.Call failed: %v", err)
	}
	if !strings.Contains(string(raw), `"echo":"ping"`) {
		t.Fatalf("unexpected response: %s", string(raw))
	}

	time.Sleep(30 * time.Millisecond)
	notifyMu.Lock()
	gotNotify := notified
	notifyMu.Unlock()
	if gotNotify != "notifications/tools/list_changed" {
		t.Fatalf("expected notification callback, got %q", gotNotify)
	}
}

func TestHTTPTransport_JSON_SSE_And_SessionDelete(t *testing.T) {
	deletedSid := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletedSid = r.Header.Get("Mcp-Session-Id")
			w.WriteHeader(http.StatusOK)
			return
		}
		var req RPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Mcp-Session-Id", "sess-http-1")

		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%v,"result":{"ok":true}}`, req.ID)
		case "sse_method":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%v,\n", req.ID)
			_, _ = fmt.Fprintf(w, "data: \"result\":{\"via\":\"sse\"}}\n\n")
		case "err_status":
			http.Error(w, "boom", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	tr := NewHTTPTransport(srv.URL, map[string]string{"X-Test": "1"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if res, err := tr.Call(ctx, "initialize", nil); err != nil || !strings.Contains(string(res), `"ok":true`) {
		t.Fatalf("JSON Call failed: %s, err=%v", string(res), err)
	}
	if res, err := tr.Call(ctx, "sse_method", nil); err != nil || !strings.Contains(string(res), `"via":"sse"`) {
		t.Fatalf("SSE Call failed: %s, err=%v", string(res), err)
	}
	if _, err := tr.Call(ctx, "err_status", nil); err == nil {
		t.Fatalf("expected error for HTTP 400")
	}

	_ = tr.Close()
	if deletedSid != "sess-http-1" {
		t.Fatalf("expected DELETE with Mcp-Session-Id sess-http-1, got %q", deletedSid)
	}
}
