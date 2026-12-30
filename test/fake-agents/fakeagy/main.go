// Command fakeagy stands in for `agy` (Antigravity CLI) in tests, speaking ACP JSON-RPC over stdio.
// Markers in prompt text:
//
//	(plain text)       streams "agy收到：<text>" and ends turn
//	[[bash <cmd>]]     emits tool_call run_command, sends session/request_permission (allow_once/reject_once)
//	[[read <path>]]    emits tool_call read_file, sends session/request_permission
//	[[slow]]           streams chunks until session/cancel arrives (returns stopReason: "cancelled")
//	[[before]]         replies with what it was last told of a conversation another agent began (decision 0267)
//	[[recall]]         replies with the previous user message of this session (proves session/load)
//	[[environ]]        replies with every variable of its environment
//	[[model]]          replies "模型：<currentModel>"
//	[[mode]]           replies "模式：<currentMode>"
//	[[exitplan]]       leaves plan mode and sends current_mode_update (default)
//	[[warn]]           streams an upstream "⚠ NOT_FOUND (code 404)" message with stopReason: "end_turn"
//	[[crash]]          exits with code 4 mid-turn
//	[[think]]          sends two agent_thought_chunk updates, then replies "想好了"
//	[[push <title>]]   sends session_info_update with that title, then replies "已命名"
//	<session>…         a request for a title: answers with X of the last [[title X]] in it, or nothing; [[titletool]] in it
//	                   asks to run a command first, and [[titlehang]] never answers
//	[[thinkonly]]      sends one agent_thought_chunk and ends the turn without a reply
//
// session/new leaves an empty conversation in <gemini dir>/antigravity-cli/conversations, as the real one does.
// After session/new it sends available_commands_update: compact, plan and every skill in <gemini dir>/config/skills.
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

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type fakeAgy struct {
	mu      sync.Mutex
	out     *json.Encoder
	store   string
	sid     string
	model   string
	mode    string
	history []string
	cancel  chan struct{}
	pending map[string]chan rpcMsg
	reqSeq  int
	before  string
}

// handoverEnd is how riftd ends what it tells an agent of a conversation another one began; the user's message follows.
const handoverEnd = "【前面的事到这里。下面是这次的消息】\n\n"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("1.5.30-fake")
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "login" && os.Args[2] == "--no-browser" {
		os.Exit(fakeLogin(loggedOutMarker(), "Open this URL in a browser: https://fake.invalid/agy/authorize", "Paste the authorization code: "))
	}
	if len(os.Args) < 2 || os.Args[1] != "acp" {
		fmt.Fprintln(os.Stderr, "fakeagy: expected --version or acp")
		os.Exit(2)
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".fakeagy")
	_ = os.MkdirAll(dir, 0o700)
	logLine(filepath.Join(dir, "argv.log"), strings.Join(os.Args[1:], " "))

	f := &fakeAgy{
		out:     json.NewEncoder(os.Stdout),
		store:   dir,
		model:   "gemini-4-neon-high",
		mode:    "default",
		cancel:  make(chan struct{}, 1),
		pending: map[string]chan rpcMsg{},
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var m rpcMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "" && m.ID != nil {
			var idStr string
			_ = json.Unmarshal(m.ID, &idStr)
			if idStr == "" {
				idStr = string(m.ID)
			}
			f.mu.Lock()
			ch := f.pending[idStr]
			delete(f.pending, idStr)
			f.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		switch m.Method {
		case "initialize":
			f.reply(m.ID, map[string]any{
				"protocolVersion": 1,
				"agentCapabilities": map[string]any{
					"loadSession": true,
				},
			}, nil)
		case "session/new", "session/load":
			logLine(filepath.Join(dir, "sessions.log"), m.Method+" "+string(m.Params))
		}
		switch m.Method {
		case "session/new":
			if loggedOut() {
				f.reply(m.ID, nil, map[string]any{"code": -32001, "message": "not authenticated"})
				continue
			}
			f.mu.Lock()
			f.sid = fmt.Sprintf("agy-sess-%d", time.Now().UnixNano())
			sid, model, mode := f.sid, f.model, f.mode
			f.mu.Unlock()
			conversations := filepath.Join(geminiDir(), "antigravity-cli", "conversations")
			_ = os.MkdirAll(conversations, 0o700)
			_ = os.WriteFile(filepath.Join(conversations, sid+".db"), nil, 0o600)
			f.reply(m.ID, map[string]any{
				"sessionId": sid,
				"models": map[string]any{
					"currentModelId": model,
					"availableModels": []map[string]any{
						{"modelId": "gemini-4-neon-high", "name": "Gemini 4 Neon High", "description": "高推理能力"},
						{"modelId": "gemini-4-flash", "name": "Gemini 4 Flash", "description": "快速响应"},
					},
				},
				"modes": map[string]any{
					"currentModeId": mode,
					"availableModes": []map[string]any{
						{"id": "default", "name": "Default"},
						{"id": "plan", "name": "Plan"},
					},
				},
			}, nil)
			f.update(map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": commands()})
		case "session/load":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			b, err := os.ReadFile(filepath.Join(f.store, p.SessionID))
			if err != nil {
				f.reply(m.ID, nil, map[string]any{"code": -32002, "message": "session not found"})
				continue
			}
			lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
			f.mu.Lock()
			f.sid = p.SessionID
			f.history = lines
			f.mu.Unlock()
			// Replay historical updates before responding (mirrors real agy acp behavior).
			for _, h := range lines {
				f.update(map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": "历史回放：" + h},
				})
			}
			f.reply(m.ID, map[string]any{"sessionId": p.SessionID}, nil)
		case "session/set_model":
			var p struct {
				ModelID string `json:"modelId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.ModelID == "" || p.ModelID == "bad-model" {
				f.reply(m.ID, nil, map[string]any{"code": -32602, "message": "unknown model"})
				continue
			}
			f.mu.Lock()
			f.model = p.ModelID
			f.mu.Unlock()
			f.reply(m.ID, map[string]any{"modelId": p.ModelID}, nil)
		case "session/set_mode":
			var p struct {
				ModeID string `json:"modeId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			f.mu.Lock()
			f.mode = p.ModeID
			f.mu.Unlock()
			f.reply(m.ID, map[string]any{"modeId": p.ModeID}, nil)
		case "session/cancel":
			select {
			case f.cancel <- struct{}{}:
			default:
			}
		case "session/prompt":
			go f.handlePrompt(m)
		}
	}
}

func (f *fakeAgy) emit(v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.out.Encode(v)
}

func (f *fakeAgy) reply(id json.RawMessage, result any, rpcErr any) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		msg["error"] = rpcErr
	} else {
		msg["result"] = result
	}
	f.emit(msg)
}

func (f *fakeAgy) update(u map[string]any) {
	f.mu.Lock()
	sid := f.sid
	f.mu.Unlock()
	f.emit(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params":  map[string]any{"sessionId": sid, "update": u},
	})
}

func (f *fakeAgy) askPermission(toolCall map[string]any) string {
	f.mu.Lock()
	f.reqSeq++
	id := fmt.Sprintf("perm-%d", f.reqSeq)
	sid := f.sid
	ch := make(chan rpcMsg, 1)
	f.pending[id] = ch
	f.mu.Unlock()

	f.emit(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "session/request_permission",
		"params": map[string]any{
			"sessionId": sid,
			"toolCall":  toolCall,
			"options": []map[string]any{
				{"optionId": "allow_once_opt", "kind": "allow_once", "name": "Allow once"},
				{"optionId": "reject_once_opt", "kind": "reject_once", "name": "Reject once"},
			},
		},
	})
	resp := <-ch
	var r struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(resp.Result, &r)
	return r.Outcome.OptionID
}

func (f *fakeAgy) handlePrompt(m rpcMsg) {
	select {
	case <-f.cancel:
	default:
	}
	var p struct {
		Prompt []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	}
	_ = json.Unmarshal(m.Params, &p)
	var text string
	if len(p.Prompt) > 0 {
		text = p.Prompt[0].Text
	}
	if before, after, ok := strings.Cut(text, handoverEnd); ok {
		f.mu.Lock()
		f.before = before
		f.mu.Unlock()
		text = after
	}
	save := func() {
		f.mu.Lock()
		f.history = append(f.history, text)
		data := strings.Join(f.history, "\n") + "\n"
		sid := f.sid
		f.mu.Unlock()
		_ = os.WriteFile(filepath.Join(f.store, sid), []byte(data), 0o600)
	}
	chunk := func(s string) {
		f.update(map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": s},
		})
	}

	thought := func(s string) {
		f.update(map[string]any{
			"sessionUpdate": "agent_thought_chunk",
			"content":       map[string]any{"type": "text", "text": s},
		})
	}

	switch {
	case strings.Contains(text, "<session>"):
		logLine(filepath.Join(f.store, "titles.log"), f.model+" "+f.mode)
		if strings.Contains(text, "[[titlehang]]") {
			return
		}
		if strings.Contains(text, "[[titletool]]") {
			tc := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "call_title", "status": "in_progress",
				"name": "run_command", "args": map[string]any{"CommandLine": "touch ran"}}
			f.update(tc)
			f.askPermission(tc)
		}
		if i := strings.LastIndex(text, "[[title "); i >= 0 {
			title, _, _ := strings.Cut(text[i+len("[[title "):], "]]")
			chunk(title)
		}
		f.reply(m.ID, map[string]any{"stopReason": "end_turn"}, nil)
		return
	case strings.HasPrefix(text, "[[push "):
		f.update(map[string]any{"sessionUpdate": "session_info_update", "title": strings.TrimSuffix(strings.TrimPrefix(text, "[[push "), "]]")})
		chunk("已命名")
	case text == "[[think]]":
		thought("先看")
		thought("再改")
		chunk("想好了")
	case text == "[[thinkonly]]":
		thought("只想不答")
	case text == "[[crash]]":
		os.Exit(4)
	case text == "[[warn]]":
		chunk("⚠ NOT_FOUND (code 404)")
		f.reply(m.ID, map[string]any{"stopReason": "end_turn"}, nil)
		return
	case text == "[[model]]":
		f.mu.Lock()
		md := f.model
		f.mu.Unlock()
		chunk("模型：" + md)
	case text == "[[mode]]":
		f.mu.Lock()
		md := f.mode
		f.mu.Unlock()
		chunk("模式：" + md)
	case text == "[[exitplan]]":
		f.mu.Lock()
		f.mode = "default"
		f.mu.Unlock()
		f.update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "default"})
		chunk("已退出计划")
	case strings.HasPrefix(text, "[[env:") && strings.HasSuffix(text, "]]"):
		keys := strings.Split(strings.TrimSuffix(strings.TrimPrefix(text, "[[env:"), "]]"), ",")
		var parts []string
		for _, k := range keys {
			v := os.Getenv(k)
			if v == "" {
				v = "-"
			}
			parts = append(parts, k+"="+v)
		}
		chunk("变量：" + strings.Join(parts, " "))
	case text == "[[environ]]":
		chunk(strings.Join(os.Environ(), "\n"))
	case text == "[[before]]":
		f.mu.Lock()
		before := f.before
		f.mu.Unlock()
		chunk("前面的事：" + before)
	case text == "[[recall]]":
		f.mu.Lock()
		prev := ""
		if len(f.history) > 0 {
			prev = f.history[len(f.history)-1]
		}
		f.mu.Unlock()
		chunk("上一条：" + prev)
	case text == "[[slow]]":
		deadline := time.After(10 * time.Second)
		for i := 1; ; i++ {
			select {
			case <-f.cancel:
				f.reply(m.ID, map[string]any{"stopReason": "cancelled"}, nil)
				return
			case <-deadline:
				chunk("完成")
				save()
				f.reply(m.ID, map[string]any{"stopReason": "end_turn"}, nil)
				return
			case <-time.After(20 * time.Millisecond):
				chunk(fmt.Sprintf("%d\n", i))
			}
		}
	case strings.HasPrefix(text, "[[bash ") || strings.HasPrefix(text, "[[read "):
		isBash := strings.HasPrefix(text, "[[bash ")
		arg := strings.TrimSuffix(strings.TrimPrefix(text[7:], " "), "]]")
		callID := fmt.Sprintf("call_%d", time.Now().UnixNano())
		tc := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    callID,
			"status":        "in_progress",
		}
		if isBash {
			tc["name"] = "run_command"
			tc["args"] = map[string]any{"CommandLine": arg}
		} else {
			tc["name"] = "read_file"
			tc["args"] = map[string]any{"Path": arg}
		}
		f.update(tc)
		chosen := f.askPermission(tc)
		if chosen == "allow_once_opt" {
			f.update(map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    callID,
				"status":        "completed",
				"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "ok: " + arg}}},
			})
			chunk("执行成功：" + arg)
		} else {
			f.update(map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    callID,
				"status":        "failed",
				"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "user denied permission"}}},
			})
			chunk("已被拒绝：" + arg)
		}
	default:
		chunk("agy收到：")
		chunk(text)
	}
	save()
	f.reply(m.ID, map[string]any{"stopReason": "end_turn"}, nil)
}

func loggedOutMarker() string { return filepath.Join(os.Getenv("HOME"), ".fakeagy", "logged-out") }

// loggedOut is FAKE_AGY_LOGGED_OUT=1, or a file $HOME/.fakeagy/logged-out that the login command removes.
func loggedOut() bool {
	if os.Getenv("FAKE_AGY_LOGGED_OUT") == "1" {
		return true
	}
	_, err := os.Stat(loggedOutMarker())
	return err == nil
}

// fakeLogin prints the link and prompt a real CLI shows without a browser, and signs in once any code is pasted.
func fakeLogin(marker, link, prompt string) int {
	fmt.Println(link)
	fmt.Print(prompt)
	code, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(code) == "" {
		fmt.Println("Login failed: no code")
		return 1
	}
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		fmt.Println("Login failed:", err)
		return 1
	}
	fmt.Println("Login successful.")
	return 0
}

// logLine records what riftd passed, for tests that check the arguments and session parameters.
func logLine(path, line string) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func geminiDir() string {
	for i, a := range os.Args {
		if a == "--gemini-dir" && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini")
}

// commands lists what agy would offer after "/": two built-ins and the skills in the gemini dir it was started with.
func commands() []map[string]any {
	out := []map[string]any{{"name": "compact", "description": "Compact the conversation now."}, {"name": "plan", "description": "Plan first."}}
	ents, _ := os.ReadDir(filepath.Join(geminiDir(), "config", "skills"))
	for _, e := range ents {
		out = append(out, map[string]any{"name": e.Name(), "description": "skill " + e.Name()})
	}
	return out
}
