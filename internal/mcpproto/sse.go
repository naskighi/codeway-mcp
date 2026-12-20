package mcpproto

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// SSETransport implements the legacy MCP HTTP+SSE transport (2024-11-05):
// GET sseURL -> receive `event: endpoint` -> POST JSON-RPC to resolved endpoint -> receive responses on SSE stream.
type SSETransport struct {
	sseURL       string
	headers      map[string]string
	headerFn     HeaderProvider
	streamClient *http.Client
	postClient   *http.Client
	onNotify     func(method string)

	connMu       sync.Mutex
	connected    bool
	postEndpoint string
	streamCancel context.CancelFunc
	readyCh      chan struct{}
	initErr      error

	mu      sync.Mutex
	pending map[string]chan RPCResponse
	closed  atomic.Bool
	closeCh chan struct{}
	nextID  atomic.Int64
}

// NewSSETransport creates a legacy SSE client transport for remote MCP servers.
func NewSSETransport(sseURL string, headers map[string]string, onNotify func(method string)) *SSETransport {
	return NewSSETransportWithHeaders(sseURL, headers, nil, onNotify)
}

// NewSSETransportWithHeaders creates an SSE client transport with an optional dynamic HeaderProvider.
func NewSSETransportWithHeaders(sseURL string, headers map[string]string, headerFn HeaderProvider, onNotify func(method string)) *SSETransport {
	return &SSETransport{
		sseURL:       sseURL,
		headers:      headers,
		headerFn:     headerFn,
		streamClient: &http.Client{}, // persistent SSE stream, cancelled via streamCancel
		postClient:   &http.Client{}, // per-request timeout governed by caller ctx
		onNotify:     onNotify,
		readyCh:      make(chan struct{}),
		pending:      make(map[string]chan RPCResponse),
		closeCh:      make(chan struct{}),
	}
}

func (t *SSETransport) IsClosed() bool {
	return t.closed.Load()
}

func (t *SSETransport) ensureConnected(ctx context.Context) error {
	t.connMu.Lock()
	if t.closed.Load() {
		t.connMu.Unlock()
		return fmt.Errorf("sse transport closed")
	}
	if t.connected {
		t.connMu.Unlock()
		return nil
	}

	var dynHeaders map[string]string
	if t.headerFn != nil {
		var err error
		dynHeaders, err = t.headerFn(ctx)
		if err != nil {
			t.connMu.Unlock()
			return err
		}
	}

	streamCtx, cancel := context.WithCancel(context.Background())
	t.streamCancel = cancel

	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, t.sseURL, nil)
	if err != nil {
		cancel()
		t.connMu.Unlock()
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	for k, v := range dynHeaders {
		req.Header.Set(k, v)
	}

	// Race stream dial against caller ctx timeout
	type dialRes struct {
		resp *http.Response
		err  error
	}
	dialCh := make(chan dialRes, 1)
	go func() {
		resp, err := t.streamClient.Do(req)
		dialCh <- dialRes{resp: resp, err: err}
	}()

	var resp *http.Response
	select {
	case <-ctx.Done():
		cancel()
		t.connMu.Unlock()
		return ctx.Err()
	case dr := <-dialCh:
		if dr.err != nil {
			cancel()
			t.connMu.Unlock()
			return dr.err
		}
		resp = dr.resp
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()
		t.connMu.Unlock()
		return fmt.Errorf("sse connect http %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	t.connected = true
	go t.readLoop(resp.Body)
	t.connMu.Unlock()

	select {
	case <-t.readyCh:
		t.connMu.Lock()
		initErr := t.initErr
		t.connMu.Unlock()
		if initErr != nil {
			_ = t.Close()
			return initErr
		}
		return nil
	case <-t.closeCh:
		t.connMu.Lock()
		initErr := t.initErr
		t.connMu.Unlock()
		if initErr != nil {
			return initErr
		}
		return fmt.Errorf("sse stream closed before receiving endpoint event")
	case <-ctx.Done():
		_ = t.Close()
		return ctx.Err()
	}
}

func (t *SSETransport) readLoop(body io.ReadCloser) {
	defer func() {
		_ = body.Close()
		_ = t.Close()
	}()

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var eventType string
	var dataLines []string
	readyOnce := false

	dispatch := func() {
		if len(dataLines) == 0 {
			eventType = ""
			return
		}
		payload := strings.Join(dataLines, "\n")
		ev := strings.TrimSpace(eventType)
		eventType = ""
		dataLines = nil

		if ev == "endpoint" {
			resolved, err := resolveEndpointURL(t.sseURL, strings.TrimSpace(payload))
			t.connMu.Lock()
			if err != nil {
				t.initErr = err
			} else {
				t.postEndpoint = resolved
			}
			t.connMu.Unlock()
			if !readyOnce {
				readyOnce = true
				close(t.readyCh)
			}
			return
		}

		if ev == "" || ev == "message" {
			var msg RPCResponse
			if err := json.Unmarshal([]byte(payload), &msg); err != nil {
				return
			}
			if len(msg.ID) == 0 || string(msg.ID) == "null" {
				if msg.Method != "" && t.onNotify != nil {
					t.onNotify(msg.Method)
				}
				return
			}
			idKey := normalizeID(msg.ID)
			t.mu.Lock()
			ch, ok := t.pending[idKey]
			if ok {
				delete(t.pending, idKey)
			}
			t.mu.Unlock()
			if ok {
				ch <- msg
				close(ch)
			}
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // SSE comment / keepalive
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	dispatch()
}

func resolveEndpointURL(baseRaw, epRaw string) (string, error) {
	baseU, err := url.Parse(baseRaw)
	if err != nil {
		return "", err
	}
	epU, err := url.Parse(epRaw)
	if err != nil {
		return "", fmt.Errorf("invalid SSE endpoint %q: %w", epRaw, err)
	}
	return baseU.ResolveReference(epU).String(), nil
}

func (t *SSETransport) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err := t.ensureConnected(ctx); err != nil {
		return nil, err
	}

	id := t.nextID.Add(1)
	idKey := strconv.FormatInt(id, 10)
	ch := make(chan RPCResponse, 1)

	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return nil, fmt.Errorf("sse transport closed")
	}
	t.pending[idKey] = ch
	t.mu.Unlock()

	resp, err := t.postJSON(ctx, RPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		t.mu.Lock()
		delete(t.pending, idKey)
		t.mu.Unlock()
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		t.mu.Lock()
		delete(t.pending, idKey)
		t.mu.Unlock()
		msg := strings.TrimSpace(string(bodyBytes))
		if resp.StatusCode == http.StatusNotFound {
			_ = t.Close()
			return nil, fmt.Errorf("%w: http 404: %s", ErrSessionExpired, msg)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			_ = t.Close()
			return nil, fmt.Errorf("%w: http 401: %s", ErrUnauthorized, msg)
		}
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, msg)
	}

	// Support servers that also return direct JSON on POST 200 OK
	if strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		var rpcResp RPCResponse
		if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err == nil && (len(rpcResp.Result) > 0 || rpcResp.Error != nil) {
			t.mu.Lock()
			delete(t.pending, idKey)
			t.mu.Unlock()
			if rpcResp.Error != nil {
				return nil, rpcResp.Error
			}
			return rpcResp.Result, nil
		}
	}

	select {
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, idKey)
		t.mu.Unlock()
		return nil, ctx.Err()
	case <-t.closeCh:
		return nil, fmt.Errorf("sse transport closed before response")
	case rpcResp, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("sse transport closed")
		}
		if rpcResp.Error != nil {
			return nil, rpcResp.Error
		}
		return rpcResp.Result, nil
	}
}

func (t *SSETransport) Notify(ctx context.Context, method string, params any) error {
	if err := t.ensureConnected(ctx); err != nil {
		return err
	}
	resp, err := t.postJSON(ctx, RPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (t *SSETransport) postJSON(ctx context.Context, payload RPCRequest) (*http.Response, error) {
	t.connMu.Lock()
	ep := t.postEndpoint
	t.connMu.Unlock()
	if ep == "" {
		return nil, fmt.Errorf("sse endpoint not initialized")
	}

	var dynHeaders map[string]string
	if t.headerFn != nil {
		var err error
		dynHeaders, err = t.headerFn(ctx)
		if err != nil {
			return nil, err
		}
	}

	reqBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(reqBody))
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
	return t.postClient.Do(req)
}

func (t *SSETransport) Close() error {
	t.mu.Lock()
	if !t.closed.CompareAndSwap(false, true) {
		t.mu.Unlock()
		return nil
	}
	close(t.closeCh)
	for k, ch := range t.pending {
		delete(t.pending, k)
		close(ch)
	}
	t.mu.Unlock()

	t.connMu.Lock()
	cancel := t.streamCancel
	t.connMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}
