package mcpproto

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestSSETransport_LegacyHandshakeAndToolCall(t *testing.T) {
	var msgChMu sync.Mutex
	msgCh := make(chan string, 16)
	var notified string
	var notifyMu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			fl, _ := w.(http.Flusher)
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?sessionId=s1\n\n")
			if fl != nil {
				fl.Flush()
			}
			for {
				select {
				case <-r.Context().Done():
					return
				case payload := <-msgCh:
					_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
					if fl != nil {
						fl.Flush()
					}
				}
			}

		case "/messages":
			if r.URL.Query().Get("sessionId") != "s1" {
				http.Error(w, "bad session", http.StatusBadRequest)
				return
			}
			if r.Header.Get("X-Custom") != "secret-hdr" {
				http.Error(w, "missing header", http.StatusUnauthorized)
				return
			}
			var req RPCRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)

			if req.ID == nil {
				return // notification
			}

			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": "2024-11-05",
					"serverInfo":      map[string]any{"name": "legacy-sse-mock", "version": "1.0.0"},
				}
			case "tools/list":
				result = map[string]any{
					"tools": []map[string]any{{"name": "ping_sse", "description": "Ping over SSE"}},
				}
			case "tools/call":
				result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": "pong-sse"}},
				}
			}
			respBytes, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  result,
			})
			msgChMu.Lock()
			msgCh <- string(respBytes)
			if req.Method == "tools/call" {
				msgCh <- `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`
			}
			msgChMu.Unlock()

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tr := NewSSETransport(srv.URL+"/sse", map[string]string{"X-Custom": "secret-hdr"}, func(method string) {
		notifyMu.Lock()
		notified = method
		notifyMu.Unlock()
	})
	client := NewClient(tr)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	srvName, ver, _, err := client.Initialize(ctx)
	if err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if srvName != "legacy-sse-mock" || ver != "1.0.0" {
		t.Fatalf("unexpected serverInfo: %s %s", srvName, ver)
	}

	tools, err := client.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "ping_sse" {
		t.Fatalf("unexpected ListTools: %+v, err=%v", tools, err)
	}

	res, err := client.CallTool(ctx, "ping_sse", map[string]any{})
	if err != nil || len(res.Content) != 1 || res.Content[0].Text != "pong-sse" {
		t.Fatalf("unexpected CallTool: %+v, err=%v", res, err)
	}

	time.Sleep(50 * time.Millisecond)
	notifyMu.Lock()
	gotNotify := notified
	notifyMu.Unlock()
	if gotNotify != "notifications/tools/list_changed" {
		t.Fatalf("expected tools/list_changed notification, got %q", gotNotify)
	}
}
