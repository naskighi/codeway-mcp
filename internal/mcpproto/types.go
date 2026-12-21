package mcpproto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/updater"
)

var (
	// ErrSessionExpired indicates the remote MCP server rejected or expired the active session.
	ErrSessionExpired = errors.New("mcp session expired")
	// ErrUnauthorized indicates the remote MCP server rejected credentials with HTTP 401.
	ErrUnauthorized = errors.New("mcp unauthorized")
)

// HeaderProvider resolves dynamic request headers (e.g., refreshed OAuth tokens) before a call.
type HeaderProvider func(ctx context.Context) (map[string]string, error)

// RPCRequest represents a JSON-RPC 2.0 request or notification.
type RPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// RPCResponse represents a JSON-RPC 2.0 response.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
	Method  string          `json:"method,omitempty"` // present on server->client notifications
}

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("mcp rpc error (%d): %s", e.Code, e.Message)
}

// ToolCallResult represents the result of tools/call.
type ToolCallResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// ToolContent represents a single content item returned by a tool.
type ToolContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// ReadResourceResult represents the result of resources/read.
type ReadResourceResult struct {
	Contents []struct {
		URI      string `json:"uri"`
		MimeType string `json:"mimeType,omitempty"`
		Text     string `json:"text,omitempty"`
		Blob     string `json:"blob,omitempty"`
	} `json:"contents"`
}

// GetPromptResult represents the result of prompts/get.
type GetPromptResult struct {
	Description string `json:"description,omitempty"`
	Messages    []struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	} `json:"messages"`
}

// Transport is an active bidirectional/request-response connection to a child MCP server.
type Transport interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
	Notify(ctx context.Context, method string, params any) error
	Close() error
	IsClosed() bool
}

// Client wraps a Transport with typed MCP protocol operations.
type Client struct {
	transport Transport
}

// NewClient creates a Client over a Transport.
func NewClient(t Transport) *Client {
	return &Client{transport: t}
}

// Initialize performs the MCP initialize handshake and sends notifications/initialized.
func (c *Client) Initialize(ctx context.Context) (serverName, version, description string, err error) {
	params := map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "codeway-mcp",
			"version": updater.Version,
		},
	}
	raw, err := c.transport.Call(ctx, "initialize", params)
	if err != nil {
		return "", "", "", err
	}
	var res struct {
		ServerInfo struct {
			Name        string `json:"name"`
			Version     string `json:"version"`
			Description string `json:"description"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}
	_ = json.Unmarshal(raw, &res)
	desc := res.ServerInfo.Description
	if desc == "" {
		desc = res.Instructions
	}
	_ = c.transport.Notify(ctx, "notifications/initialized", map[string]any{})
	return res.ServerInfo.Name, res.ServerInfo.Version, desc, nil
}

// ListTools fetches tools/list from the server.
func (c *Client) ListTools(ctx context.Context) ([]domain.ToolInfo, error) {
	raw, err := c.transport.Call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res struct {
		Tools []domain.ToolInfo `json:"tools"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Tools, nil
}

// ListResources fetches resources/list (best-effort).
func (c *Client) ListResources(ctx context.Context) ([]domain.ResourceInfo, error) {
	raw, err := c.transport.Call(ctx, "resources/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res struct {
		Resources []domain.ResourceInfo `json:"resources"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Resources, nil
}

// ListPrompts fetches prompts/list (best-effort).
func (c *Client) ListPrompts(ctx context.Context) ([]domain.PromptInfo, error) {
	raw, err := c.transport.Call(ctx, "prompts/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res struct {
		Prompts []domain.PromptInfo `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Prompts, nil
}

// CallTool invokes tools/call on the server.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (*ToolCallResult, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.transport.Call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return nil, err
	}
	var res ToolCallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ReadResource invokes resources/read on the server.
func (c *Client) ReadResource(ctx context.Context, uri string) (*ReadResourceResult, error) {
	raw, err := c.transport.Call(ctx, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return nil, err
	}
	var res ReadResourceResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetPrompt invokes prompts/get on the server.
func (c *Client) GetPrompt(ctx context.Context, name string, args map[string]string) (*GetPromptResult, error) {
	params := map[string]any{"name": name}
	if len(args) > 0 {
		params["arguments"] = args
	}
	raw, err := c.transport.Call(ctx, "prompts/get", params)
	if err != nil {
		return nil, err
	}
	var res GetPromptResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Close closes the underlying transport.
func (c *Client) Close() error {
	return c.transport.Close()
}

// IsClosed reports whether the underlying transport has been closed or disconnected.
func (c *Client) IsClosed() bool {
	return c == nil || c.transport == nil || c.transport.IsClosed()
}
