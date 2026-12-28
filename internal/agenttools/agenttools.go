// Package agenttools is the MCP stdio server riftd hands to agents: it delivers images into the conversation, tells
// which variables there are, and keeps memories.
package agenttools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"

	"rift/internal/memory"
	"rift/internal/protocol"
)

const (
	ServerName = "rift"
	ToolName   = "send_image"
	// TokenEnv carries the per-task token from riftd to the MCP server process.
	TokenEnv = "RIFT_AGENT_TOKEN"
)

// Publisher stores the image at path as an attachment of the calling task.
type Publisher func(ctx context.Context, path string) (protocol.PublishImageResponse, error)

const toolDescription = "Show an image to the user in the Rift conversation. " +
	"Pass the path of a PNG, JPEG, GIF, WebP or SVG file (up to 5 MiB) inside the project directory or your temporary directory. " +
	"The tool returns a rift-attachment:// URL; to display the image, put it in your reply as Markdown, e.g. ![chart](rift-attachment://a_123). " +
	"Use it whenever you created or found an image the user should see: looking at an image yourself does not show it to the user, " +
	"and saying it was sent or giving a local path is not enough."

// Tools is what the server offers; what is nil or, with Only set, called otherwise is left out.
type Tools struct {
	Publish Publisher
	EnvRefs EnvRefs
	Memory  Memory
	// Hub reaches the user's other tasks with those of HubTools, separated by commas.
	Hub      Hub
	HubTools string
	// View reads an image, for an agent given ViewImageName among HubTools.
	View Viewer
	Only string
}

func (t Tools) has(name string) bool {
	offered := t.Only == "" || slices.Contains(strings.Split(t.Only, ","), name)
	return offered && (name == ToolName || (name == EnvToolName || name == RequestEnvName) && t.EnvRefs != nil || memoryActions[name] != "" && t.Memory != nil || t.hasHub(name) || t.views(name))
}

var imageTool = map[string]any{
	"name":        ToolName,
	"description": toolDescription,
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{"type": "string", "description": "Absolute path, or a path relative to the project directory"},
			"alt":  map[string]any{"type": "string", "description": "Short description of the image"},
		},
		"required": []string{"path"},
	},
}

const envToolDescription = "List the names of the credentials the user keeps in Rift, and how to run a command with one. Never shows a value."

// list describes the offered tools. An agent given only some is not given instructions either, so
// the descriptions have them.
func (t Tools) list(ctx context.Context) []map[string]any {
	out := []map[string]any{}
	if t.has(ToolName) {
		out = append(out, imageTool)
	}
	if t.has(ViewImageName) {
		out = append(out, viewTool)
	}
	if t.has(EnvToolName) {
		desc := envToolDescription
		if t.Only != "" {
			if g := t.guideNow(ctx); g != "" {
				desc += "\n\n" + g
			}
		}
		out = append(out, map[string]any{"name": EnvToolName, "description": desc, "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}})
	}
	if t.has(RequestEnvName) {
		out = append(out, requestEnvTool)
	}
	for _, m := range memoryTools {
		if !t.has(m["name"].(string)) {
			continue
		}
		if t.Only != "" && m["name"] == SearchMemoryName {
			m = maps.Clone(m)
			m["description"] = fmt.Sprintf("%s Call it once with an empty query before you start working, to see what there is.\n\n%s", m["description"], memory.Guide)
		}
		out = append(out, m)
	}
	for _, h := range hubTools {
		if t.has(h["name"].(string)) {
			out = append(out, h)
		}
	}
	return out
}

type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Serve answers newline-delimited JSON-RPC requests from r on w until r ends or ctx is done.
func Serve(ctx context.Context, r io.Reader, w io.Writer, tools Tools) error {
	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for sc.Scan() {
			line := append([]byte(nil), sc.Bytes()...)
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			}
		}
		scanErr <- sc.Err()
	}()
	enc := json.NewEncoder(w)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-scanErr:
			if err != nil {
				return fmt.Errorf("read mcp request: %w", err)
			}
			return nil
		case line := <-lines:
			if len(strings.TrimSpace(string(line))) == 0 {
				continue
			}
			resp, ok := handle(ctx, line, tools)
			if !ok {
				continue
			}
			if err := enc.Encode(resp); err != nil {
				return fmt.Errorf("write mcp response: %w", err)
			}
		}
	}
}

// handle returns false for notifications, which get no reply.
func handle(ctx context.Context, line []byte, tools Tools) (response, bool) {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}}, true
	}
	if len(req.ID) == 0 {
		return response{}, false
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		result := map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": ServerName, "version": fmt.Sprint(protocol.Version)},
		}
		if g := tools.guideNow(ctx); g != "" {
			result["instructions"] = g
		}
		resp.Result = result
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": tools.list(ctx)}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || !tools.has(p.Name) {
			resp.Error = &rpcError{-32602, "unknown tool"}
			break
		}
		if memoryActions[p.Name] != "" {
			resp.Result = tools.callMemory(ctx, p.Name, p.Arguments)
			break
		}
		if hubActions[p.Name] != "" {
			resp.Result = tools.callHub(ctx, p.Name, p.Arguments)
			break
		}
		var args struct {
			Path  string `json:"path"`
			Name  string `json:"name"`
			Alt   string `json:"alt"`
			Image string `json:"image"`
		}
		_ = json.Unmarshal(p.Arguments, &args)
		if p.Name == ViewImageName {
			resp.Result = tools.callView(ctx, args.Image)
			break
		}
		if p.Name == EnvToolName {
			resp.Result = tools.callListEnv(ctx)
			break
		}
		if p.Name == RequestEnvName {
			resp.Result = tools.callRequestEnv(ctx, args.Name)
			break
		}
		resp.Result = callSendImage(ctx, tools.Publish, args.Path, args.Alt)
	default:
		resp.Error = &rpcError{-32601, "method not found: " + req.Method}
	}
	return resp, true
}

func textResult(s string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": isErr}
}

func callSendImage(ctx context.Context, publish Publisher, path, alt string) map[string]any {
	text := textResult
	if strings.TrimSpace(path) == "" {
		return text("send_image needs a path", true)
	}
	if publish == nil {
		return text("Rift is not available", true)
	}
	out, err := publish(ctx, path)
	if err != nil {
		return text("Could not send the image: "+err.Error(), true)
	}
	if alt = strings.TrimSpace(alt); alt == "" {
		alt = "图片"
	}
	return text(fmt.Sprintf("Image ready: %s\nInclude it in your reply exactly like this so the user sees it:\n![%s](%s)", out.URL, alt, out.URL), false)
}

func socketClient(socket string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}}
}

// SocketPublisher publishes through riftd's local socket using the task token.
func SocketPublisher(socket, token string) Publisher {
	client := socketClient(socket)
	return func(ctx context.Context, path string) (protocol.PublishImageResponse, error) {
		var out protocol.PublishImageResponse
		body, err := json.Marshal(protocol.PublishImageRequest{Path: path})
		if err != nil {
			return out, fmt.Errorf("encode request: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://riftd/v1/agent/images", strings.NewReader(string(body)))
		if err != nil {
			return out, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return out, errors.New("连不上 riftd")
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return out, fmt.Errorf("read response: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			var e protocol.ErrorResponse
			if json.Unmarshal(data, &e) == nil && e.Error != "" {
				return out, errors.New(e.Error)
			}
			return out, fmt.Errorf("riftd 返回 %d", resp.StatusCode)
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return out, fmt.Errorf("decode response: %w", err)
		}
		return out, nil
	}
}
