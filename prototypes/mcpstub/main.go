// Command mcpstub is a minimal stdio MCP server exposing rift_read and rift_bash; it logs every
// call to $MCPSTUB_LOG so the M1-B probe can prove the agent used our tools instead of its own.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
)

type req struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

func main() {
	logf, _ := os.OpenFile(os.Getenv("MCPSTUB_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	out := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	tools := []map[string]any{
		{"name": "rift_read", "description": "Read a text file on the execution device. Use this for every file read.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}}},
		{"name": "rift_bash", "description": "Run a shell command on the execution device. Use this for every shell command.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}, "required": []string{"command"}}},
	}
	for sc.Scan() {
		var r req
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		if logf != nil {
			fmt.Fprintf(logf, "%s %s\n", r.Method, r.Params)
		}
		if r.ID == nil {
			continue
		}
		var result any
		switch r.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": "rift", "version": "0.0.1"}}
		case "tools/list":
			result = map[string]any{"tools": tools}
		case "tools/call":
			var p struct {
				Name      string            `json:"name"`
				Arguments map[string]string `json:"arguments"`
			}
			_ = json.Unmarshal(r.Params, &p)
			var text string
			switch p.Name {
			case "rift_read":
				b, err := os.ReadFile(p.Arguments["path"])
				text = string(b)
				if err != nil {
					text = err.Error()
				}
			case "rift_bash":
				b, _ := exec.Command("sh", "-c", p.Arguments["command"]).CombinedOutput()
				text = string(b)
			}
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
		default:
			_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": r.ID, "error": map[string]any{"code": -32601, "message": "not found"}})
			continue
		}
		_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": r.ID, "result": result})
	}
}
