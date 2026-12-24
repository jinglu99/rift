package agenttools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"rift/internal/protocol"
)

// The tools an agent keeps and reads memories with. riftd decides which project's; the agent cannot name one.
const (
	SaveMemoryName   = "save_memory"
	ReadMemoryName   = "read_memory"
	SearchMemoryName = "search_memory"
	DeleteMemoryName = "delete_memory"

	MemoryTools = SaveMemoryName + "," + ReadMemoryName + "," + SearchMemoryName + "," + DeleteMemoryName
)

// Memory sends one call of a memory tool to riftd and returns the text for the agent.
type Memory func(ctx context.Context, req protocol.AgentMemoryRequest) (string, error)

var memoryActions = map[string]protocol.MemoryAction{
	SaveMemoryName: protocol.MemorySave, ReadMemoryName: protocol.MemoryRead,
	SearchMemoryName: protocol.MemorySearch, DeleteMemoryName: protocol.MemoryDelete,
}

func text(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func tool(name, desc string, props map[string]any, required ...string) map[string]any {
	return map[string]any{"name": name, "description": desc,
		"inputSchema": map[string]any{"type": "object", "properties": props, "required": append([]string{}, required...)}}
}

var memoryTools = []map[string]any{
	tool(SaveMemoryName, "Remember something for later conversations in this project (scope project) or about the user everywhere (scope user). "+
		"To change a memory, pass its id and the version read_memory showed. Never include a password, key or token: they are refused.",
		map[string]any{
			"title":   text("What it is about, up to 60 characters"),
			"summary": text("One sentence that tells whether it is worth reading, up to 150 characters"),
			"body":    text("The whole memory, up to 8000 characters, with the reason behind it"),
			"scope":   map[string]any{"type": "string", "enum": []string{protocol.MemoryScopeProject, protocol.MemoryScopeUser}},
			"id":      text("Only when changing a memory: its id"),
			"version": text("Only when changing a memory: the version you read"),
		}, "title", "summary", "body", "scope"),
	tool(ReadMemoryName, "Read a memory in full.", map[string]any{"id": text("Its id, such as m_1a2b")}, "id"),
	tool(SearchMemoryName, "Find memories of this project and of the user that contain every given word; an empty query lists them.",
		map[string]any{"query": text("Words separated by spaces")}, "query"),
	tool(DeleteMemoryName, "Delete a memory that is wrong, out of date, or that the user wants forgotten.", map[string]any{"id": text("Its id")}, "id"),
}

func (t Tools) callMemory(ctx context.Context, name string, arguments json.RawMessage) map[string]any {
	var req protocol.AgentMemoryRequest
	if json.Unmarshal(arguments, &req) != nil {
		return textResult("参数格式不对，每一项都应该是文字", true)
	}
	req.Action = memoryActions[name]
	out, err := t.Memory(ctx, req)
	if err != nil {
		return textResult(err.Error(), true)
	}
	return textResult(out, false)
}

// SocketMemory calls riftd over its local socket with the task's token.
func SocketMemory(socket, token string) Memory {
	client := socketClient(socket)
	return func(ctx context.Context, in protocol.AgentMemoryRequest) (string, error) {
		body, err := json.Marshal(in)
		if err != nil {
			return "", fmt.Errorf("encode request: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://riftd/v1/agent/memories", bytes.NewReader(body))
		if err != nil {
			return "", fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", errors.New("连不上 riftd")
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", errors.New("连不上 riftd")
		}
		if resp.StatusCode != http.StatusOK {
			var e protocol.ErrorResponse
			if json.Unmarshal(data, &e) == nil && e.Error != "" {
				return "", errors.New(e.Error)
			}
			return "", fmt.Errorf("riftd 返回 %d", resp.StatusCode)
		}
		var out protocol.AgentMemoryResponse
		if err := json.Unmarshal(data, &out); err != nil {
			return "", errors.New("riftd 的回答读不懂")
		}
		return out.Text, nil
	}
}
