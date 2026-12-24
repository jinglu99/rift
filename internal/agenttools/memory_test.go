package agenttools

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"rift/internal/memory"
	"rift/internal/policy"
	"rift/internal/protocol"
)

func TestMemoryTools(t *testing.T) {
	var got []protocol.AgentMemoryRequest
	tools := Tools{Memory: func(_ context.Context, req protocol.AgentMemoryRequest) (string, error) {
		got = append(got, req)
		if req.ID == "m_gone" {
			return "", errors.New("没有这条记忆")
		}
		return "已记住：x", nil
	}}
	names, _ := toolNames(t, sessionWith(t, tools, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)[0])
	for _, n := range strings.Split(MemoryTools, ",") {
		if !slices.Contains(names, n) || !policy.MemoryTool("mcp__"+ServerName+"__"+n) {
			t.Errorf("%s: offered %v, known to the policy %v", n, slices.Contains(names, n), policy.MemoryTool("mcp__"+ServerName+"__"+n))
		}
	}
	replies := sessionWith(t, tools,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_memory","arguments":{"title":"x","summary":"s","body":"b","scope":"user","id":"m_1","version":"2.d","action":"delete"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_memory","arguments":{"id":"m_gone"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":7}}}`)
	want := protocol.AgentMemoryRequest{Action: protocol.MemorySave, ID: "m_1", Version: "2.d", Scope: "user", Title: "x", Summary: "s", Body: "b"}
	if len(got) != 2 || got[0] != want {
		t.Errorf("riftd was asked %+v", got)
	}
	for i, isErr := range []bool{false, true, true} {
		if r := replies[i]["result"].(map[string]any); r["isError"] != isErr {
			t.Errorf("reply %d: %v", i, r)
		}
	}

	// agy is given no system prompt, so the tool it should start with says how to remember.
	for only, told := range map[string]bool{"": false, EnvTools + "," + MemoryTools: true} {
		_, described := toolNames(t, sessionWith(t, Tools{Memory: tools.Memory, Only: only}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)[0])
		if got := strings.Contains(described[SearchMemoryName], memory.Guide); got != told {
			t.Errorf("only %q: the rules are in the description: %v", only, got)
		}
	}

	for what, tools := range map[string]Tools{"off": {EnvRefs: refs()}, "not asked for": {Memory: tools.Memory, Only: ToolName}} {
		names, _ := toolNames(t, sessionWith(t, tools, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)[0])
		reply := sessionWith(t, tools, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_memory","arguments":{"id":"m_1"}}}`)[0]
		if slices.Contains(names, ReadMemoryName) || reply["error"] == nil {
			t.Errorf("%s: offered %v, call answered %v", what, names, reply)
		}
	}
}
