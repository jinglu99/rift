package claude

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// message is the subset of a stream-json line riftd reads; unknown fields are ignored.
type message struct {
	Type            string          `json:"type"`
	Subtype         string          `json:"subtype"`
	RequestID       string          `json:"request_id"`
	Request         json.RawMessage `json:"request"`
	Message         json.RawMessage `json:"message"`
	Event           json.RawMessage `json:"event"`
	ParentToolUseID *string         `json:"parent_tool_use_id"`
	Error           string          `json:"error"`
	IsError         bool            `json:"is_error"`
	Result          string          `json:"result"`
	Errors          []string        `json:"errors"`
	TotalCostUSD    float64         `json:"total_cost_usd"`
	SessionID       string          `json:"session_id"`
	UUID            string          `json:"uuid"`
	// task_started / task_notification; output_file is a local path and is not read.
	TaskID         string `json:"task_id"`
	ToolUseID      string `json:"tool_use_id"`
	IsBackgrounded bool   `json:"is_backgrounded"`
	Status         string `json:"status"`
	Summary        string `json:"summary"`
	// background_tasks_changed lists every task now in the background, including what Claude moved
	// there itself (a command past its timeout); it names tasks by task_id only.
	Tasks []struct {
		TaskID string `json:"task_id"`
	} `json:"tasks"`
	// init and status report Claude's permission mode; riftd only tells plan from not plan.
	PermissionMode string `json:"permissionMode"`
	// api_retry; error_status is null when the request got no response at all.
	Attempt      int   `json:"attempt"`
	MaxRetries   int   `json:"max_retries"`
	RetryDelayMS int64 `json:"retry_delay_ms"`
	ErrorStatus  *int  `json:"error_status"`
}

// controlReply is Claude's answer to a control request riftd sent.
type controlReply struct {
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Response  json.RawMessage `json:"response"`
	Error     string          `json:"error"`
}

func parseControlReply(line []byte) (string, controlReply, bool) {
	var m struct {
		Type     string       `json:"type"`
		Response controlReply `json:"response"`
	}
	if json.Unmarshal(line, &m) != nil || m.Type != "control_response" || m.Response.RequestID == "" {
		return "", controlReply{}, false
	}
	return m.Response.RequestID, m.Response, true
}

// parseHookCallback returns the request id of a hook_callback control request.
func parseHookCallback(line []byte) (string, bool) {
	var m struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}
	if json.Unmarshal(line, &m) != nil || m.Type != "control_request" || m.Request.Subtype != "hook_callback" || m.RequestID == "" {
		return "", false
	}
	return m.RequestID, true
}

type permissionRequest struct {
	Subtype   string         `json:"subtype"`
	ToolName  string         `json:"tool_name"`
	Input     map[string]any `json:"input"`
	ToolUseID string         `json:"tool_use_id"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     map[string]any  `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Source    *imageSource    `json:"source"`
}

type imageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type innerMessage struct {
	Content json.RawMessage `json:"content"`
}

type streamEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	} `json:"delta"`
}

// quietSystem are system subtypes that carry nothing a client needs; init is also dropped
// because it enumerates the device's local skills, plugins and MCP servers.
var quietSystem = map[string]bool{"init": true, "status": true, "hook_started": true, "hook_response": true,
	"task_progress": true, "task_updated": true, "control_request_progress": true, "thinking_tokens": true}

// parseLine maps one stdout line to client events. A permission request also returns its input
// so the reply can echo it as updatedInput.
func parseLine(line []byte, customProvider bool) []protocol.Event {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		return []protocol.Event{{Type: protocol.EventRaw, Raw: json.RawMessage(quoteRaw(line))}}
	}
	evs := parseMessage(m, line, customProvider)
	// Clients fold a sub-agent's steps and text into its Agent call instead of the main thread.
	if m.ParentToolUseID != nil && *m.ParentToolUseID != "" {
		for i := range evs {
			evs[i].ParentToolUseID = *m.ParentToolUseID
		}
	}
	return evs
}

func parseMessage(m message, line []byte, customProvider bool) []protocol.Event {
	switch m.Type {
	case "stream_event":
		var se streamEvent
		_ = json.Unmarshal(m.Event, &se)
		if se.Type != "content_block_delta" {
			return nil
		}
		switch {
		case se.Delta.Type == "text_delta" && se.Delta.Text != "":
			return []protocol.Event{{Type: protocol.EventTextDelta, Text: se.Delta.Text}}
		case se.Delta.Type == "thinking_delta" && se.Delta.Thinking != "":
			return []protocol.Event{{Type: protocol.EventThinkingDelta, Text: se.Delta.Thinking}}
		}
		return nil
	case "assistant":
		blocks := contentBlocks(m.Message)
		if m.Error != "" {
			return []protocol.Event{{Type: protocol.EventError, Text: errorText(m.Error, blocks, customProvider)}}
		}
		var out []protocol.Event
		for _, b := range blocks {
			switch b.Type {
			case "text":
				out = append(out, protocol.Event{Type: protocol.EventAssistantText, Text: b.Text})
			case "thinking":
				if b.Thinking != "" {
					out = append(out, protocol.Event{Type: protocol.EventThinking, Text: b.Thinking})
				}
			case "tool_use":
				out = append(out, protocol.Event{Type: protocol.EventToolCall, Tool: b.Name, ToolUseID: b.ID, Input: b.Input})
			}
		}
		for i := range out {
			out[i].AgentMsgID = m.UUID
		}
		return out
	case "user":
		var out []protocol.Event
		for _, b := range contentBlocks(m.Message) {
			if b.Type == "tool_result" {
				out = append(out, protocol.Event{Type: protocol.EventToolResult, ToolUseID: b.ToolUseID, Text: resultText(b.Content),
					IsError: b.IsError, Images: resultImages(b.Content)})
			}
		}
		return out
	case "result":
		ev := protocol.Event{Type: protocol.EventTurnDone, IsError: m.IsError, CostUSD: m.TotalCostUSD}
		if m.IsError {
			ev.Text = m.Result
		}
		if m.IsError && slices.ContainsFunc(m.Errors, recordLost) {
			ev.Text = lostText
			return []protocol.Event{{Type: protocol.EventError, Text: lostText}, ev}
		}
		return []protocol.Event{ev}
	case "control_request":
		var r permissionRequest
		_ = json.Unmarshal(m.Request, &r)
		if r.Subtype != "can_use_tool" {
			return []protocol.Event{{Type: protocol.EventRaw, Raw: line}}
		}
		ev := protocol.Event{Type: protocol.EventPermissionRequest, RequestID: m.RequestID, Tool: r.ToolName, ToolUseID: r.ToolUseID, Input: r.Input}
		if r.ToolName == "Bash" {
			cmd, _ := r.Input["command"].(string)
			ev.SuggestedPrefix = policy.SuggestPrefix(cmd)
		}
		return []protocol.Event{ev}
	case "control_cancel_request":
		return []protocol.Event{{Type: protocol.EventPermissionResolved, RequestID: m.RequestID, Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByCancel}}
	case "control_response", "keep_alive":
		return nil
	case "system":
		switch {
		case (m.Subtype == "init" || m.Subtype == "status") && m.PermissionMode != "":
			return []protocol.Event{{Type: protocol.EventPlanMode, PlanMode: m.PermissionMode == "plan"}}
		case quietSystem[m.Subtype]:
			return nil
		case m.Subtype == "api_retry":
			// Claude's error category is left out: what reaches clients is only numbers (decision 0085).
			ev := protocol.Event{Type: protocol.EventAPIRetry, RetryAttempt: m.Attempt, RetryMax: m.MaxRetries, RetryDelayMS: m.RetryDelayMS}
			if m.ErrorStatus != nil {
				ev.HTTPStatus = *m.ErrorStatus
			}
			return []protocol.Event{ev}
		case m.Subtype == "task_started":
			return []protocol.Event{{Type: protocol.EventTaskStarted, ToolUseID: m.ToolUseID, AgentTaskID: m.TaskID, Background: m.IsBackgrounded}}
		case m.Subtype == "background_tasks_changed":
			var evs []protocol.Event
			for _, t := range m.Tasks {
				evs = append(evs, protocol.Event{Type: protocol.EventTaskStarted, AgentTaskID: t.TaskID, Background: true})
			}
			return evs
		case m.Subtype == "task_notification":
			return []protocol.Event{{Type: protocol.EventTaskFinished, ToolUseID: m.ToolUseID, AgentTaskID: m.TaskID, StepStatus: stepStatus(m.Status), Text: dropHarnessNote(m.Summary)}}
		}
	}
	return []protocol.Event{{Type: protocol.EventRaw, Raw: line}}
}

func stepStatus(s string) protocol.StepStatus {
	switch s {
	case "completed":
		return protocol.StepCompleted
	case "stopped", "killed", "cancelled":
		return protocol.StepStopped
	default:
		return protocol.StepFailed
	}
}

func contentBlocks(raw json.RawMessage) []contentBlock {
	var im innerMessage
	if json.Unmarshal(raw, &im) != nil || len(im.Content) == 0 {
		return nil
	}
	var blocks []contentBlock
	if json.Unmarshal(im.Content, &blocks) == nil {
		return blocks
	}
	var s string
	if json.Unmarshal(im.Content, &s) == nil {
		return []contentBlock{{Type: "text", Text: s}}
	}
	return nil
}

func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []contentBlock
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// resultImages decodes a tool result's base64 image blocks; the task manager checks type and size.
func resultImages(raw json.RawMessage) []protocol.InlineImage {
	var parts []contentBlock
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var out []protocol.InlineImage
	for _, p := range parts {
		if p.Type != "image" || p.Source == nil || p.Source.Type != "base64" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(p.Source.Data)
		if err != nil || len(data) == 0 {
			continue
		}
		out = append(out, protocol.InlineImage{MIME: p.Source.MediaType, Data: data})
	}
	return out
}

// lostText is told each time a message is sent to a conversation that is gone, or whose beginning is.
const lostText = "找不到这段对话之前的记录，接不上前面的内容，所以这条消息没有处理。记录可能被 Claude Code 清理了，或者换了存放位置。能找回来的话，再发一条通常就能接着说；找不回来就请新开一个，把需要的背景重新告诉它。"

// recordLost is whether Claude Code could not start because of why: the conversation is not there, or not the message
// it was to go on after.
func recordLost(why string) bool {
	return strings.HasPrefix(why, "No conversation found with session ID") || strings.HasPrefix(why, "No message found with message.uuid")
}

func errorText(code string, blocks []contentBlock, customProvider bool) string {
	if code == "authentication_failed" {
		// On a provider run the rejected credential is the provider's key, not the user's Claude login.
		if customProvider {
			return "模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥"
		}
		return "Claude Code 未登录，请在终端运行 claude 登录后重试"
	}
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			return b.Text
		}
	}
	return "Claude Code 出错：" + code
}

func quoteRaw(line []byte) []byte {
	b, _ := json.Marshal(string(line))
	return b
}

// lastMessage moves the uuid of a turn's last main-thread assistant message onto its turn_done, where a fork resumes.
type lastMessage struct{ id string }

func (l *lastMessage) pass(ev protocol.Event) protocol.Event {
	switch {
	case ev.Type == protocol.EventTurnDone:
		ev.AgentMsgID, l.id = l.id, ""
	case ev.AgentMsgID != "":
		if ev.ParentToolUseID == "" {
			l.id = ev.AgentMsgID
		}
		ev.AgentMsgID = ""
	}
	return ev
}

// dropHarnessNote removes the note Claude Code puts in front of a background task's last message when the output
// looked instruction-shaped to it ("[harness: …]"). It is written for the model; clients show the message.
func dropHarnessNote(summary string) string {
	if !strings.HasPrefix(summary, "[harness: ") {
		return summary
	}
	if i := strings.Index(summary, "]\n"); i >= 0 {
		return strings.TrimLeft(summary[i+2:], "\n")
	}
	if strings.HasSuffix(summary, "]") {
		return ""
	}
	return summary
}

// keptToolInputs is how many recent tool calls keep their input for requests that arrive without one.
const keptToolInputs = 32

// toolInputs remembers the input of the last tool calls. Claude Code 2.1.327 asks to approve ExitPlanMode
// without echoing its input, and the plan the client is to show is in the call just before the request.
// Only the goroutine reading the process's output uses it.
type toolInputs struct {
	order []string
	byID  map[string]map[string]any
}

func (t *toolInputs) pass(ev *protocol.Event) {
	switch ev.Type {
	case protocol.EventToolCall:
		if ev.ToolUseID == "" || len(ev.Input) == 0 {
			return
		}
		if t.byID == nil {
			t.byID = map[string]map[string]any{}
		}
		if _, seen := t.byID[ev.ToolUseID]; !seen {
			t.order = append(t.order, ev.ToolUseID)
			if len(t.order) > keptToolInputs {
				delete(t.byID, t.order[0])
				t.order = t.order[1:]
			}
		}
		t.byID[ev.ToolUseID] = ev.Input
	case protocol.EventPermissionRequest:
		if len(ev.Input) == 0 && ev.ToolUseID != "" {
			ev.Input = t.byID[ev.ToolUseID]
		}
	}
}
