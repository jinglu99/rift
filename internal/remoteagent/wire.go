// Package remoteagent implements cross-device local Agent hosting: device B runs the CLI process
// inside a minimal shadow workspace with a loopback reverse MCP tunnel, while execution device A
// executes all file and shell tools locally through internal/policy.
package remoteagent

import "rift/internal/protocol"

const (
	OpCaps  = "caps"
	OpOpen  = "open"
	OpCall  = "call"
	OpReply = "reply"
	OpPoll  = "poll"
	OpClose = "close"
)

const (
	MethodSend              = "send"
	MethodInterrupt         = "interrupt"
	MethodSetModel          = "set_model"
	MethodSetEffort         = "set_effort"
	MethodSetPlanMode       = "set_plan_mode"
	MethodRespondPermission = "respond_permission"
	// MethodTitle names the conversation Text is taken from; the answer is in Response.Text, empty for none.
	MethodTitle = "title"
)

const (
	EntryEvent      = "event"
	EntryMCPRequest = "mcp_request"
	EntryClosed     = "closed"
)

// Request is the JSON payload sent to POST /v1/remote-agent (protected by mutual TLS 1.3 + auth.Remote).
type Request struct {
	Op string `json:"op"`

	RunID        string             `json:"run_id,omitempty"`
	Agent        protocol.AgentKind `json:"agent,omitempty"`
	SessionID    string             `json:"session_id,omitempty"`
	Resume       bool               `json:"resume,omitempty"`
	Model        string             `json:"model,omitempty"`
	Effort       protocol.Effort    `json:"effort,omitempty"`
	Plan         bool               `json:"plan,omitempty"`
	ProjectFiles map[string]string  `json:"project_files,omitempty"`

	// Call fields (idempotent by CallID).
	CallID       string            `json:"call_id,omitempty"`
	Method       string            `json:"method,omitempty"`
	Text         string            `json:"text,omitempty"`
	RequestID    string            `json:"request_id,omitempty"`
	Decision     protocol.Decision `json:"decision,omitempty"`
	Message      string            `json:"message,omitempty"`
	UpdatedInput map[string]any    `json:"updated_input,omitempty"`

	// Reply fields for a reverse MCP HTTP request.
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Body        string `json:"body,omitempty"`

	// Poll fields (byte offset into the append-only NDJSON eventlog).
	Cursor int64 `json:"cursor,omitempty"`
	WaitMS int   `json:"wait_ms,omitempty"`
}

// Response is returned by POST /v1/remote-agent.
type Response struct {
	OK         bool                 `json:"ok"`
	Error      string               `json:"error,omitempty"`
	RunID      string               `json:"run_id,omitempty"`
	Agents     []protocol.AgentInfo `json:"agents,omitempty"`
	Entries    []LogEntry           `json:"entries,omitempty"`
	NextCursor int64                `json:"next_cursor,omitempty"`
	Closed     bool                 `json:"closed,omitempty"`
	Refused    bool                 `json:"refused,omitempty"`
	Text       string               `json:"text,omitempty"`
}

// LogEntry is one line in the run's append-only NDJSON eventlog.
type LogEntry struct {
	Kind   string          `json:"kind"`
	Event  *protocol.Event `json:"event,omitempty"`
	MCPReq *MCPHTTPRequest `json:"mcp_req,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// MCPHTTPRequest is one reverse HTTP JSON-RPC call received on B's loopback rift_exec tunnel.
type MCPHTTPRequest struct {
	RequestID string `json:"request_id"`
	Method    string `json:"method"`
	Body      string `json:"body"`
}

// MCPHTTPResponse is A's answer to a reverse MCPHTTPRequest.
type MCPHTTPResponse struct {
	Status      int
	ContentType string
	Body        string
}
