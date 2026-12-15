// Command fakeclaude stands in for the Claude Code CLI in tests. It speaks the stream-json protocol
// (shapes follow test/fake-agents/fixtures) and picks a scenario from markers in each user message:
//
//	(plain text)        streams "收到：<text>" and finishes the turn
//	[[bash <command>]]  asks to run Bash; allow → result "ok: <command>", deny → denied result
//	[[read <path>]]     asks to Read the path, same as bash
//	[[slow]]            streams numbers every 20ms for 10s; an interrupt ends the turn early
//	[[stream]]          streams 60 paragraphs at once, then one every 100ms for 60s or until interrupted
//	[[cancelperm]]      asks for Bash, then withdraws the request with control_cancel_request
//	[[crash]]           exits with status 3 mid-turn
//	[[recall]]          replies with the previous user message of this session (proves --resume)
//	[[steps]]           runs a few tools without asking, then replies in Markdown
//	[[subagent]]        runs an Agent call whose sub-agent runs a command and reports back
//	[[nested]]          runs a sub-agent that starts its own sub-agent, which fails
//	[[longtask <kind> <ms> <flags>]]
//	                    starts a Bash (kind bash) or Agent (kind agent) step announced by task_started that
//	                    finishes after <ms>; stop_task ends it as stopped, background_tasks moves it to the
//	                    background and ends the turn. Flags: bg starts it in the background, fail ends it
//	                    as failed, nocontrol answers both control requests with Claude's "not supported" error
//
// initialize answers with the fixed command list fakeCommands; FAKE_CLAUDE_INIT=error answers it with an
// error and FAKE_CLAUDE_INIT=hang never answers it. FAKE_CLAUDE_LOGGED_OUT=1 makes every turn fail like a logged-out CLI. Each invocation's arguments
// are appended to $HOME/.fakeclaude/argv.log; conversations persist in $HOME/.fakeclaude/<session>.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// fakeCommands mirrors the shape of the real initialize response, including an entry without argumentHint.
var fakeCommands = []map[string]any{
	{"name": "compact", "description": "Clear conversation history but keep a summary in context", "argumentHint": "<optional custom summarization instructions>"},
	{"name": "cost", "description": "Show the total cost and duration of the current session", "argumentHint": ""},
	{"name": "review", "description": "Review a pull request", "argumentHint": "[pr-number]"},
	{"name": "context", "description": "Visualize current context usage"},
}

type fake struct {
	mu        sync.Mutex
	out       *json.Encoder
	session   string
	store     string
	history   []string
	responses map[string]chan map[string]any
	interrupt chan struct{}
	permSeq   int
	tasks     map[string]*longTask
}

// longTask is a step that runs until it finishes, is stopped, or is moved to the background.
type longTask struct {
	id, toolUseID string
	refuse        bool
	background    bool
	stop          chan struct{}
	bg            chan struct{}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("9.9.9-fake (Claude Code)")
		return
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".fakeclaude")
	_ = os.MkdirAll(dir, 0o700)
	if f, err := os.OpenFile(filepath.Join(dir, "argv.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
		f.Close()
	}
	f := &fake{out: json.NewEncoder(os.Stdout), responses: map[string]chan map[string]any{}, tasks: map[string]*longTask{}, interrupt: make(chan struct{}, 1)}
	resume := false
	for i, a := range os.Args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(os.Args) {
			f.session = os.Args[i+1]
			resume = a == "--resume"
		}
	}
	f.store = filepath.Join(dir, f.session)
	if resume {
		b, err := os.ReadFile(f.store)
		if err != nil {
			fmt.Fprintln(os.Stderr, "No conversation found with session ID:", f.session)
			os.Exit(1)
		}
		f.history = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}

	turns := make(chan string, 16)
	go f.turnLoop(turns)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch m["type"] {
		case "control_request":
			req, _ := m["request"].(map[string]any)
			switch req["subtype"] {
			case "initialize":
				switch os.Getenv("FAKE_CLAUDE_INIT") {
				case "hang":
				case "error":
					f.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": m["request_id"],
						"error": "initialize failed"}})
				default:
					f.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"],
						"response": map[string]any{"commands": fakeCommands, "account": map[string]any{"tokenSource": "claude.ai"}, "claude_code_version": "9.9.9-fake"}}})
				}
			case "interrupt":
				select {
				case f.interrupt <- struct{}{}:
				default:
				}
				f.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"], "response": map[string]any{}}})
			case "stop_task", "background_tasks":
				f.control(m["request_id"], req)
			}
		case "control_response":
			resp, _ := m["response"].(map[string]any)
			id, _ := resp["request_id"].(string)
			f.mu.Lock()
			ch := f.responses[id]
			delete(f.responses, id)
			f.mu.Unlock()
			if ch != nil {
				inner, _ := resp["response"].(map[string]any)
				ch <- inner
			}
		case "user":
			msg, _ := m["message"].(map[string]any)
			text, _ := msg["content"].(string)
			turns <- text
		}
	}
	close(turns)
	time.Sleep(50 * time.Millisecond)
}

// control answers stop_task and background_tasks the way Claude Code does.
func (f *fake) control(id any, req map[string]any) {
	subtype, _ := req["subtype"].(string)
	f.mu.Lock()
	var lt *longTask
	for _, t := range f.tasks {
		if (subtype == "stop_task" && t.id == req["task_id"]) || (subtype == "background_tasks" && t.toolUseID == req["tool_use_id"]) {
			lt = t
		}
	}
	backgrounded := false
	var errText string
	switch {
	case lt == nil && subtype == "stop_task":
		errText = fmt.Sprintf("No task found with ID: %v", req["task_id"])
	case lt != nil && lt.refuse:
		errText = subtype + " is not supported in this context (callback not registered)"
	case lt != nil && subtype == "stop_task":
		close(lt.stop)
		delete(f.tasks, lt.id)
	case lt != nil && !lt.background:
		lt.background, backgrounded = true, true
		close(lt.bg)
	}
	f.mu.Unlock()
	if errText != "" {
		f.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": errText}})
		return
	}
	resp := map[string]any{}
	if subtype == "background_tasks" {
		resp["backgrounded"] = backgrounded
	}
	f.emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": resp}})
}

func (f *fake) runLongTask(spec string) {
	fields := strings.Fields(spec)
	kind, ms := "bash", 3000
	if len(fields) > 0 {
		kind = fields[0]
	}
	if len(fields) > 1 {
		fmt.Sscan(fields[1], &ms)
	}
	flags := map[string]bool{}
	for _, fl := range fields[min(2, len(fields)):] {
		flags[fl] = true
	}
	id := f.nextToolID()
	lt := &longTask{id: "task_" + id, toolUseID: id, refuse: flags["nocontrol"], background: flags["bg"], stop: make(chan struct{}), bg: make(chan struct{})}
	tool, input, taskType := "Bash", map[string]any{"command": "sleep 30", "run_in_background": flags["bg"]}, "local_bash"
	if kind == "agent" {
		tool, input, taskType = "Agent", map[string]any{"description": "长时间检查", "prompt": "检查所有测试"}, "local_agent"
	}
	f.emit(map[string]any{"type": "assistant", "session_id": f.session, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": id, "name": tool, "input": input}}}})
	f.mu.Lock()
	f.tasks[lt.id] = lt
	f.mu.Unlock()
	f.emit(map[string]any{"type": "system", "subtype": "task_started", "session_id": f.session, "task_id": lt.id, "tool_use_id": id,
		"description": "长时间任务", "task_type": taskType, "is_backgrounded": lt.background})
	end := "completed"
	if flags["fail"] {
		end = "failed"
	}
	finish := func(status string) {
		f.mu.Lock()
		delete(f.tasks, lt.id)
		f.mu.Unlock()
		f.emit(map[string]any{"type": "system", "subtype": "task_notification", "session_id": f.session, "task_id": lt.id, "tool_use_id": id,
			"status": status, "summary": "长时间任务" + status, "output_file": "/tmp/fakeclaude/" + lt.id + ".output"})
	}
	later := func() {
		select {
		case <-lt.stop:
			finish("stopped")
		case <-time.After(time.Duration(ms) * time.Millisecond):
			finish(end)
		}
	}
	if lt.background {
		f.toolResult(id, "已在后台运行，ID："+lt.id, false)
		go later()
		f.reply("已在后台启动")
		return
	}
	select {
	case <-lt.stop:
		f.toolResult(id, "已终止", true)
		finish("stopped")
		f.reply("这一步被终止了")
	case <-lt.bg:
		f.toolResult(id, "已转到后台运行，ID："+lt.id, false)
		go later()
		f.reply("已转到后台")
	case <-f.interrupt:
		f.mu.Lock()
		delete(f.tasks, lt.id)
		f.mu.Unlock()
		f.result(true, "", "error_during_execution")
	case <-time.After(time.Duration(ms) * time.Millisecond):
		f.toolResult(id, "完成", flags["fail"])
		finish(end)
		f.reply("做完了")
	}
}

func (f *fake) emit(v map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.out.Encode(v)
}

func (f *fake) turnLoop(turns chan string) {
	for text := range turns {
		select {
		case <-f.interrupt:
		default:
		}
		f.emit(map[string]any{"type": "system", "subtype": "init", "session_id": f.session, "tools": []string{"Bash", "Read"}})
		if os.Getenv("FAKE_CLAUDE_LOGGED_OUT") == "1" {
			f.emit(map[string]any{"type": "assistant", "session_id": f.session, "error": "authentication_failed",
				"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "Not logged in · Please run /login"}}}})
			f.result(true, "Not logged in · Please run /login", "success")
			continue
		}
		f.turn(text)
		f.history = append(f.history, text)
		_ = os.WriteFile(f.store, []byte(strings.Join(f.history, "\n")+"\n"), 0o600)
	}
}

func (f *fake) turn(text string) {
	switch {
	case strings.HasPrefix(text, "[[bash ") || strings.HasPrefix(text, "[[read "):
		tool, key := "Bash", "command"
		if strings.HasPrefix(text, "[[read ") {
			tool, key = "Read", "file_path"
		}
		arg := strings.TrimSuffix(strings.TrimPrefix(text[7:], " "), "]]")
		f.toolTurn(tool, map[string]any{key: arg}, false)
	case text == "[[cancelperm]]":
		f.toolTurn("Bash", map[string]any{"command": "sleep 100"}, true)
	case text == "[[slow]]":
		deadline := time.After(10 * time.Second)
		for i := 1; ; i++ {
			select {
			case <-f.interrupt:
				f.result(true, "", "error_during_execution")
				return
			case <-deadline:
				f.text("完成")
				f.result(false, "完成", "success")
				return
			case <-time.After(20 * time.Millisecond):
				f.delta(fmt.Sprintf("%d\n", i))
			}
		}
	case text == "[[stream]]":
		for i := 1; i <= 60; i++ {
			f.delta(fmt.Sprintf("第 %d 段\n\n", i))
		}
		deadline := time.After(60 * time.Second)
		for i := 61; ; i++ {
			select {
			case <-f.interrupt:
				f.result(true, "", "error_during_execution")
				return
			case <-deadline:
				f.text("完成")
				f.result(false, "完成", "success")
				return
			case <-time.After(100 * time.Millisecond):
				f.delta(fmt.Sprintf("第 %d 段\n\n", i))
			}
		}
	case text == "[[steps]]":
		f.quietTool("", "Bash", map[string]any{"command": "go vet ./...\necho 第二行"}, "vet ok")
		f.quietTool("", "Bash", map[string]any{"command": "go test ./..."}, "ok  rift/internal")
		f.quietTool("", "Read", map[string]any{"file_path": "README.md"}, "# Rift")
		f.reply("检查完了：\n\n- **vet** 通过\n- 测试 `go test` 通过")
	case text == "[[subagent]]":
		agent := f.nextToolID()
		f.emit(map[string]any{"type": "assistant", "session_id": f.session, "parent_tool_use_id": nil,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": agent, "name": "Agent",
				"input": map[string]any{"description": "查找入口", "prompt": "找到 riftd 的入口", "subagent_type": "general-purpose"}}}}})
		f.quietTool(agent, "Bash", map[string]any{"command": "ls cmd"}, "riftd")
		f.emitAs(agent, map[string]any{"type": "assistant", "session_id": f.session,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "入口在 cmd/riftd"}}}})
		f.toolResult(agent, "入口在 cmd/riftd/main.go", false)
		f.reply("子 agent 找到了**入口**，见[说明](https://example.com/rift)")
	case text == "[[nested]]":
		outer := f.nextToolID()
		f.emitAs("", map[string]any{"type": "assistant", "session_id": f.session,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": outer, "name": "Agent",
				"input": map[string]any{"description": "梳理入口", "prompt": "找到 **riftd** 的入口，再确认 main 函数"}}}}})
		f.quietTool(outer, "Bash", map[string]any{"command": "ls cmd"}, "riftd")
		inner := f.nextToolID()
		f.emitAs(outer, map[string]any{"type": "assistant", "session_id": f.session,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": inner, "name": "Agent",
				"input": map[string]any{"description": "确认 main 函数", "prompt": "读 cmd/riftd/main.go"}}}}})
		f.quietTool(inner, "Read", map[string]any{"file_path": "cmd/riftd/main.go"}, "package main")
		f.emitAs(outer, map[string]any{"type": "user", "session_id": f.session,
			"message": map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": inner, "content": "没找到 main 函数", "is_error": true}}}})
		f.emitAs(outer, map[string]any{"type": "assistant", "session_id": f.session,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "入口在 `cmd/riftd`"}}}})
		f.toolResult(outer, "入口在 cmd/riftd，main 函数没确认", false)
		f.reply("梳理完了")
	case strings.HasPrefix(text, "[[longtask"):
		f.runLongTask(strings.TrimSuffix(strings.TrimPrefix(text, "[[longtask"), "]]"))
	case text == "[[edits]]":
		f.quietTool("", "Edit", map[string]any{"file_path": "internal/stream/replay.go",
			"old_string": "// Replay\n\tevs := h.since(last)\n\treturn evs", "new_string": "// Replay\n\tevs := h.since(last + 1)\n\treturn evs"}, "ok")
		f.quietTool("", "Write", map[string]any{"file_path": "internal/stream/replay_test.go",
			"content": "package stream\n\nfunc TestReplay(t *testing.T) {}\n"}, "ok")
		agent := f.nextToolID()
		f.emitAs("", map[string]any{"type": "assistant", "session_id": f.session,
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": agent, "name": "Agent",
				"input": map[string]any{"description": "补注释", "prompt": "给 Replay 补注释"}}}}})
		f.quietTool(agent, "Edit", map[string]any{"file_path": "internal/stream/replay.go",
			"old_string": "// Replay", "new_string": "// Replay 补发 last 之后的事件"}, "ok")
		f.toolResult(agent, "补好了", false)
		f.reply("改好了")
	case text == "[[crash]]":
		f.delta("要崩溃了")
		os.Exit(3)
	case text == "[[recall]]":
		prev := "（没有）"
		if len(f.history) > 0 {
			prev = f.history[len(f.history)-1]
		}
		f.reply("上一条：" + prev)
	default:
		f.reply("收到：" + text)
	}
}

func (f *fake) reply(s string) {
	r := []rune(s)
	half := len(r) / 2
	f.delta(string(r[:half]))
	f.delta(string(r[half:]))
	f.text(s)
	f.result(false, s, "success")
}

func (f *fake) nextToolID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.permSeq++
	return fmt.Sprintf("toolu_%d", f.permSeq)
}

// emitAs sends a message on behalf of the sub-agent running under the given Agent call.
func (f *fake) emitAs(parent string, v map[string]any) {
	if parent == "" {
		v["parent_tool_use_id"] = nil
	} else {
		v["parent_tool_use_id"] = parent
	}
	f.emit(v)
}

// quietTool runs a tool that needs no approval and returns its output at once.
func (f *fake) quietTool(parent, tool string, input map[string]any, out string) {
	id := f.nextToolID()
	f.emitAs(parent, map[string]any{"type": "assistant", "session_id": f.session,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": id, "name": tool, "input": input}}}})
	f.emitAs(parent, map[string]any{"type": "user", "session_id": f.session,
		"message": map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": out, "is_error": false}}}})
}

func (f *fake) toolTurn(tool string, input map[string]any, cancel bool) {
	f.mu.Lock()
	f.permSeq++
	n := f.permSeq
	f.mu.Unlock()
	toolUseID := fmt.Sprintf("toolu_%d", n)
	reqID := fmt.Sprintf("perm_%d", n)
	f.emit(map[string]any{"type": "assistant", "session_id": f.session, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": toolUseID, "name": tool, "input": input}}}})
	ch := make(chan map[string]any, 1)
	f.mu.Lock()
	f.responses[reqID] = ch
	f.mu.Unlock()
	f.emit(map[string]any{"type": "control_request", "request_id": reqID, "request": map[string]any{
		"subtype": "can_use_tool", "tool_name": tool, "input": input, "tool_use_id": toolUseID, "permission_suggestions": []any{}}})
	if cancel {
		time.Sleep(100 * time.Millisecond)
		f.mu.Lock()
		delete(f.responses, reqID)
		f.mu.Unlock()
		f.emit(map[string]any{"type": "control_cancel_request", "request_id": reqID})
		f.result(true, "", "error_during_execution")
		return
	}
	var resp map[string]any
	select {
	case resp = <-ch:
	case <-f.interrupt:
		f.result(true, "", "error_during_execution")
		return
	}
	if resp["behavior"] == "allow" {
		updated, _ := resp["updatedInput"].(map[string]any)
		arg := fmt.Sprint(updated["command"], updated["file_path"])
		arg = strings.ReplaceAll(arg, "<nil>", "")
		f.toolResult(toolUseID, "ok: "+arg, false)
		f.reply("已执行")
		return
	}
	msg, _ := resp["message"].(string)
	f.toolResult(toolUseID, msg, true)
	f.text("已被拒绝")
	f.emit(map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": f.session, "result": "已被拒绝",
		"permission_denials": []map[string]any{{"tool_name": tool, "tool_use_id": toolUseID, "tool_input": input}}})
}

func (f *fake) toolResult(id, content string, isErr bool) {
	f.emit(map[string]any{"type": "user", "session_id": f.session, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": content, "is_error": isErr}}}})
}

func (f *fake) delta(s string) {
	f.emit(map[string]any{"type": "stream_event", "session_id": f.session, "parent_tool_use_id": nil,
		"event": map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": s}}})
}

func (f *fake) text(s string) {
	f.emit(map[string]any{"type": "assistant", "session_id": f.session, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": s}}}})
}

func (f *fake) result(isErr bool, text, subtype string) {
	f.emit(map[string]any{"type": "result", "subtype": subtype, "is_error": isErr, "session_id": f.session, "result": text,
		"total_cost_usd": 0.001, "permission_denials": []any{}})
}
