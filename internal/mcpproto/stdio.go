package mcpproto

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// StdioTransport communicates with an MCP server over piped stdin/stdout lines (JSON-RPC 2.0).
type StdioTransport struct {
	stdin    io.WriteCloser
	writeMu  sync.Mutex
	nextID   atomic.Int64
	mu       sync.Mutex
	pending  map[string]chan RPCResponse
	closed   atomic.Bool
	closeCh  chan struct{}
	onNotify func(method string)
}

// NewStdioTransport creates and starts reading from stdout of a child process.
func NewStdioTransport(stdin io.WriteCloser, stdout io.Reader, onNotify func(method string)) *StdioTransport {
	t := &StdioTransport{
		stdin:    stdin,
		pending:  make(map[string]chan RPCResponse),
		closeCh:  make(chan struct{}),
		onNotify: onNotify,
	}
	go t.readLoop(stdout)
	return t
}

func (t *StdioTransport) readLoop(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024) // up to 16MB per JSON-RPC line
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg RPCResponse
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		if len(msg.ID) == 0 || string(msg.ID) == "null" {
			if msg.Method != "" && t.onNotify != nil {
				t.onNotify(msg.Method)
			}
			continue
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
	_ = t.Close()
}

func (t *StdioTransport) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := t.nextID.Add(1)
	idKey := strconv.FormatInt(id, 10)
	ch := make(chan RPCResponse, 1)

	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return nil, fmt.Errorf("transport closed")
	}
	t.pending[idKey] = ch
	t.mu.Unlock()

	req := RPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}
	if err := t.send(req); err != nil {
		t.mu.Lock()
		delete(t.pending, idKey)
		t.mu.Unlock()
		return nil, err
	}

	select {
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, idKey)
		t.mu.Unlock()
		return nil, ctx.Err()
	case <-t.closeCh:
		return nil, fmt.Errorf("stdio transport closed before response")
	case resp, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("stdio transport closed")
		}
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	}
}

func (t *StdioTransport) Notify(_ context.Context, method string, params any) error {
	return t.send(RPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (t *StdioTransport) send(msg RPCRequest) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.closed.Load() {
		return fmt.Errorf("transport closed")
	}
	_, err = t.stdin.Write(data)
	return err
}

func (t *StdioTransport) IsClosed() bool {
	return t.closed.Load()
}

func (t *StdioTransport) Close() error {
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
	if t.stdin != nil {
		_ = t.stdin.Close()
	}
	return nil
}

func normalizeID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) && len(s) >= 2 {
		return s[1 : len(s)-1]
	}
	return s
}
