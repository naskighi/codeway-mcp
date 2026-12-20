package mcpproto

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// HTTPTransport implements MCP Streamable HTTP (and basic SSE JSON response parsing).
type HTTPTransport struct {
	endpoint  string
	headers   map[string]string
	headerFn  HeaderProvider
	client    *http.Client
	sessionID string
	mu        sync.Mutex
	nextID    atomic.Int64
	closed    atomic.Bool
}

// NewHTTPTransport creates an HTTP client transport for remote MCP servers.
func NewHTTPTransport(endpoint string, headers map[string]string) *HTTPTransport {
	return NewHTTPTransportWithHeaders(endpoint, headers, nil)
}

// NewHTTPTransportWithHeaders creates an HTTP client transport with an optional dynamic HeaderProvider.
func NewHTTPTransportWithHeaders(endpoint string, headers map[string]string, headerFn HeaderProvider) *HTTPTransport {
	return &HTTPTransport{
		endpoint: endpoint,
		headers:  headers,
		headerFn: headerFn,
		client:   &http.Client{}, // per-request timeout governed by caller ctx
	}
}

func (t *HTTPTransport) IsClosed() bool {
	return t.closed.Load()
}

func (t *HTTPTransport) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return nil, fmt.Errorf("http transport closed")
	}
	sid := t.sessionID
	t.mu.Unlock()

	var dynHeaders map[string]string
	if t.headerFn != nil {
		var err error
		dynHeaders, err = t.headerFn(ctx)
		if err != nil {
			return nil, err
		}
	}

	id := t.nextID.Add(1)
	reqBody, err := json.Marshal(RPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	for k, v := range dynHeaders {
		req.Header.Set(k, v)
	}
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if newSid := resp.Header.Get("Mcp-Session-Id"); newSid != "" {
		t.mu.Lock()
		t.sessionID = newSid
		t.mu.Unlock()
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(bodyBytes))
		if resp.StatusCode == http.StatusNotFound && sid != "" {
			t.mu.Lock()
			t.sessionID = ""
			t.mu.Unlock()
			t.closed.Store(true)
			return nil, fmt.Errorf("%w: http 404: %s", ErrSessionExpired, msg)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("%w: http 401: %s", ErrUnauthorized, msg)
		}
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, msg)
	}

	ct := resp.Header.Get("Content-Type")
	var rpcResp RPCResponse
	if strings.Contains(ct, "text/event-stream") {
		rpcResp, err = readFirstSSEResponse(resp.Body)
		if err != nil {
			return nil, err
		}
	} else {
		if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
			return nil, fmt.Errorf("decode rpc response: %w", err)
		}
	}

	if rpcResp.Error != nil {
		return nil, rpcResp.Error
	}
	return rpcResp.Result, nil
}

func (t *HTTPTransport) Notify(ctx context.Context, method string, params any) error {
	t.mu.Lock()
	sid := t.sessionID
	t.mu.Unlock()

	var dynHeaders map[string]string
	if t.headerFn != nil {
		var err error
		dynHeaders, err = t.headerFn(ctx)
		if err != nil {
			return err
		}
	}

	reqBody, err := json.Marshal(RPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	for k, v := range dynHeaders {
		req.Header.Set(k, v)
	}
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (t *HTTPTransport) Close() error {
	t.mu.Lock()
	if !t.closed.CompareAndSwap(false, true) {
		t.mu.Unlock()
		return nil
	}
	sid := t.sessionID
	t.mu.Unlock()

	if sid != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.endpoint, nil)
		if err == nil {
			req.Header.Set("Mcp-Session-Id", sid)
			for k, v := range t.headers {
				req.Header.Set(k, v)
			}
			if resp, err := t.client.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}
	}
	return nil
}

func readFirstSSEResponse(r io.Reader) (RPCResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	var dataLines []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if len(dataLines) > 0 {
				payload := strings.Join(dataLines, "\n")
				dataLines = nil
				var resp RPCResponse
				if err := json.Unmarshal([]byte(payload), &resp); err == nil && (len(resp.Result) > 0 || resp.Error != nil) {
					return resp, nil
				}
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if len(dataLines) > 0 {
		payload := strings.Join(dataLines, "\n")
		var resp RPCResponse
		if err := json.Unmarshal([]byte(payload), &resp); err == nil {
			return resp, nil
		}
	}
	return RPCResponse{}, fmt.Errorf("no JSON-RPC response in SSE stream")
}
