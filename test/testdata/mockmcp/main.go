package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func main() {
	dbName := os.Getenv("INSTANCE_DB_NAME")
	if dbName == "" {
		dbName = "default-db"
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notification
		}

		var result any
		var rpcErr any

		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "prompts": map[string]any{}},
				"serverInfo":      map[string]any{"name": "mock-db-mcp", "version": "1.0.0", "description": "Mock SQL MCP Server"},
			}
		case "tools/list":
			result = map[string]any{
				"tools": []map[string]any{
					{
						"name":        "query_users",
						"description": "Query users from the configured database instance",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"activeOnly": map[string]any{"type": "boolean"},
							},
						},
					},
					{
						"name":        "insert_audit",
						"description": "Insert an audit summary into the target database instance",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"summary": map[string]any{"type": "string"},
								"count":   map[string]any{"type": "number"},
							},
							"required": []string{"summary", "count"},
						},
					},
				},
			}
		case "resources/list":
			result = map[string]any{
				"resources": []map[string]any{
					{"uri": "db://schema", "name": "schema", "mimeType": "text/plain"},
				},
			}
		case "prompts/list":
			result = map[string]any{
				"prompts": []map[string]any{
					{"name": "analyze_db", "description": "Analyze database schema"},
				},
			}
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &p)
			switch p.Name {
			case "query_users":
				activeOnly, _ := p.Arguments["activeOnly"].(bool)
				users := []map[string]any{
					{"id": 1, "name": "Alice", "active": true, "db": dbName},
					{"id": 2, "name": "Bob", "active": false, "db": dbName},
					{"id": 3, "name": "Carol", "active": true, "db": dbName},
				}
				if activeOnly {
					users = []map[string]any{users[0], users[2]}
				}
				b, _ := json.Marshal(users)
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}}
			case "insert_audit":
				payload, _ := json.Marshal(map[string]any{
					"ok":      true,
					"db":      dbName,
					"summary": p.Arguments["summary"],
					"count":   p.Arguments["count"],
				})
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": string(payload)}}}
			default:
				rpcErr = map[string]any{"code": -32601, "message": fmt.Sprintf("unknown tool %s", p.Name)}
			}
		default:
			rpcErr = map[string]any{"code": -32601, "message": fmt.Sprintf("method %s not found", req.Method)}
		}

		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(req.ID),
		}
		if rpcErr != nil {
			resp["error"] = rpcErr
		} else {
			resp["result"] = result
		}
		b, _ := json.Marshal(resp)
		fmt.Println(string(b))
	}
}
