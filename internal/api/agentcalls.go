package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/tasks"
)

const (
	// maxAgentCall bounds how much of a call's body is read to say on the card what it is about.
	maxAgentCall = 1 << 20
	// maxCallText bounds, in characters, how much of a message to a task the card shows.
	maxCallText = 2000
)

// agentCalls lets a request a command of an agent makes on the local socket through only once the user has said yes: on
// this socket it would otherwise count as the user (decision 0203). What the agents' own tools call checks their token
// itself and is not asked about; there a command may only use its own task's token (decision 0230).
func (s Services) agentCalls(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := auth.From(r.Context())
		agents := strings.HasPrefix(r.URL.Path, "/v1/agent/")
		if agents && p.AgentTask != "" && s.Tasks != nil && s.Tasks.OthersToken(bearerToken(r), p.AgentTask) {
			writeError(w, http.StatusForbidden, "这个令牌是别的任务的，只有那个任务自己能用")
			return
		}
		if p.AgentTask == "" || agents {
			next.ServeHTTP(w, r)
			return
		}
		device, path := onDevice(r.URL.Path)
		if s.Tasks == nil || usersAlone(r.Method, path) {
			writeError(w, http.StatusForbidden, "这个操作只能由用户自己来做")
			return
		}
		call := map[string]any{"method": r.Method, "path": path, "what": whatCall(r.Method, path)}
		if device != "" {
			call["device"] = s.deviceName(device)
		}
		if err := describeBody(r, path, call); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		if fields, _ := call["fields"].([]string); slices.ContainsFunc(fields, func(f string) bool { return strings.EqualFold(f, "todo_id") }) {
			// Beginning something on the board is agreeing to it.
			writeError(w, http.StatusForbidden, "这个操作只能由用户自己来做")
			return
		}
		if err := s.reachesModel(r, p.AgentTask, device, path); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		err := s.Tasks.AgentCalls(r.Context(), p.AgentTask, call)
		var denied *tasks.APIDeniedError
		switch {
		case err == nil:
			next.ServeHTTP(w, r)
		case errors.As(err, &denied):
			writeError(w, http.StatusForbidden, denied.Msg)
		case r.Context().Err() != nil:
		default:
			log.Printf("ask about a call of task %s: %v", p.AgentTask, err)
			writeError(w, http.StatusInternalServerError, "没能请用户批准，请稍后再试")
		}
	})
}

// reachesModel says why a call may not go on that would have a model outside the limit of the agent's boss hear of
// something, before the user is even asked (decision 0268).
func (s Services) reachesModel(r *http.Request, by, device, path string) error {
	part := strings.Split(strings.Trim(path, "/"), "/")
	if r.Method == http.MethodGet || r.Method == http.MethodHead || len(part) != 2 && len(part) < 4 || part[1] != "tasks" {
		return nil
	}
	head, err := io.ReadAll(io.LimitReader(r.Body, maxAgentCall))
	if err != nil {
		return err
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	var body struct {
		Agent      protocol.AgentKind `json:"agent"`
		ProviderID string             `json:"provider_id"`
	}
	_ = json.NewDecoder(bytes.NewReader(head)).Decode(&body)
	target := ""
	if len(part) > 3 {
		// Archiving, renaming and the like say nothing to a model.
		if !slices.Contains([]string{"messages", "side-questions", "provider", "agent", "continue", "queue", "fork"}, part[3]) {
			return nil
		}
		target = part[2]
	}
	return s.Tasks.AgentMay(r.Context(), by, target, body.Agent, body.ProviderID)
}

// onDevice splits the path of a request passed on to another device; device is "" for one about this device.
func onDevice(path string) (device, rest string) {
	after, ok := strings.CutPrefix(path, "/v1/devices/")
	if !ok {
		return "", path
	}
	device, rest, ok = strings.Cut(after, "/")
	if !ok || device == "" {
		return "", path
	}
	return device, "/" + rest
}

func (s Services) deviceName(id string) string {
	if d := s.joined().Devices; d != nil {
		if dev, ok := d.Get(id); ok && dev.Info.Name != "" {
			return dev.Info.Name
		}
	}
	return id
}

// usersAlone are what no approval covers. Approving, and changing what needs approval, would let an agent answer for the
// user from then on; a terminal runs commands riftd neither asks about nor records.
func usersAlone(method, path string) bool {
	part := strings.Split(strings.Trim(path, "/"), "/")
	if len(part) > 1 && part[1] == "categories" && method != http.MethodGet && method != http.MethodHead {
		// How a boss works is for the user to say; a boss has its own tool for passing that on.
		return true
	}
	if len(part) > 1 && part[1] == "todos" && method != http.MethodGet && method != http.MethodHead {
		// Approving something and calling it done are the user's; an agent has tools for its part of the board.
		return true
	}
	if len(part) > 1 && part[1] == "project-marks" && method != http.MethodGet && method != http.MethodHead {
		// Whether to be told of what agents do is not for them to say.
		return true
	}
	if len(part) > 1 && part[1] == "project-rules" {
		// They are what the user has agents go by.
		return true
	}
	if len(part) > 1 && part[1] == "memory-plan" && method != http.MethodGet && method != http.MethodHead {
		// Once shared, what is remembered cannot be called back.
		return true
	}
	if len(part) > 1 && part[1] == "works" {
		// What they made is for the user to call right and to clear away; a boss has tools for its part of a work.
		return true
	}
	if len(part) < 4 || part[0] != "v1" {
		return false
	}
	reads := method == http.MethodGet || method == http.MethodHead
	switch part[1] {
	case "tasks":
		// What they have read ends things on the board (decision 0271).
		// Nor may one agent push another out of a folder they share (decision 0296).
		return part[3] == "permissions" || part[3] == "terminal" || part[3] == "let-others" || !reads && (part[3] == "permission_mode" || part[3] == "plan" || part[3] == "agent" || part[3] == "seen")
	case "agents":
		return part[3] == "login"
	}
	return false
}

var callThings = []struct{ prefix, name string }{
	{"/v1/tasks", "任务"}, {"/v1/providers", "模型供应商"}, {"/v1/env-var", "环境变量"}, {"/v1/memor", "记忆"},
	{"/v1/legacy-memories", "记忆"}, {"/v1/extensions", "技能和 MCP"}, {"/v1/device-settings", "设备设置"},
	{"/v1/workdirs", "项目"}, {"/v1/project", "项目"}, {"/v1/devices", "设备"}, {"/v1/account", "账号"},
	{"/v1/categories", "总管"}, {"/v1/todos", "任务板"}, {"/v1/works", "工作"}, {"/v1/login", "登录"}, {"/v1/logout", "登录"}, {"/v1/update", "Rift 的更新"}, {"/v1/port", "本机网页的开放设置"},
}

// whatCall says in the user's words what a call is about.
func whatCall(method, path string) string {
	name := "Rift 的设置"
	for _, t := range callThings {
		if strings.HasPrefix(path, t.prefix) {
			name = t.name
			break
		}
	}
	switch method {
	case http.MethodGet, http.MethodHead:
		return "查看" + name
	case http.MethodDelete:
		return "删除" + name
	case http.MethodPost:
		return "新增或操作" + name
	}
	return "修改" + name
}

// describeBody adds what a call changes to the card and leaves its body to be read again. Only the names of the fields:
// a value may be a key, and the card stays in the conversation's record. What a task is told is shown, being what the
// user has to judge, and is kept in that task's own record anyway.
func describeBody(r *http.Request, path string, call map[string]any) error {
	if r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	head, err := io.ReadAll(io.LimitReader(r.Body, maxAgentCall))
	if err != nil {
		return err
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	var body map[string]json.RawMessage
	// Read as decode does: what comes after the first value counts for neither.
	if json.NewDecoder(bytes.NewReader(head)).Decode(&body) != nil || len(body) == 0 {
		return nil
	}
	fields := make([]string, 0, len(body))
	for k := range body {
		fields = append(fields, k)
	}
	slices.Sort(fields)
	call["fields"] = fields
	if !strings.HasPrefix(path, "/v1/tasks") {
		return nil
	}
	for _, k := range []string{"prompt", "text"} {
		var text string
		if json.Unmarshal(body[k], &text) == nil && text != "" {
			if long := []rune(text); len(long) > maxCallText {
				text = string(long[:maxCallText]) + "…"
			}
			call["text"] = text
		}
	}
	for _, k := range []string{"workdir", "permission_mode"} {
		var v string
		if json.Unmarshal(body[k], &v) == nil && v != "" {
			call[k] = v
		}
	}
	return nil
}
