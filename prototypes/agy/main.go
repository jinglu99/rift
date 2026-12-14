// Command agy is the M1-B prototype: an ACP client that drives `agy acp` and records every
// JSON-RPC message so the run can be replayed by a fake agent.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type msg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type recorder struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (r *recorder) add(phase, dir string, line []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.enc.Encode(map[string]any{"phase": phase, "dir": dir, "line": json.RawMessage(line)})
}

type client struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	rec     *recorder
	mu      sync.Mutex
	phase   string
	nextID  int
	pending map[string]chan msg
	// onRequest answers agent→client requests; onUpdate sees session/update notifications.
	onRequest func(m msg) (any, *rpcErr)
	onUpdate  func(p map[string]any)
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func start(ctx context.Context, rec *recorder, workdir string, args ...string) (*client, error) {
	cmd := exec.CommandContext(ctx, "agy", append([]string{"acp"}, args...)...)
	cmd.Dir = workdir
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start agy: %w", err)
	}
	c := &client{cmd: cmd, stdin: in, rec: rec, pending: map[string]chan msg{}}
	go c.read(out)
	return c, nil
}

func (c *client) read(out io.Reader) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var m msg
		if json.Unmarshal(line, &m) != nil {
			log.Printf("non-json stdout: %s", line)
			continue
		}
		c.mu.Lock()
		phase := c.phase
		c.mu.Unlock()
		c.rec.add(phase, "out", line)
		switch {
		case m.Method != "" && m.ID != nil:
			go c.answer(m)
		case m.Method == "session/update":
			var p map[string]any
			_ = json.Unmarshal(m.Params, &p)
			if c.onUpdate != nil {
				c.onUpdate(p)
			}
		case m.Method != "":
			log.Printf("notification %s", m.Method)
		default:
			c.mu.Lock()
			ch := c.pending[string(m.ID)]
			delete(c.pending, string(m.ID))
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	if err := sc.Err(); err != nil {
		log.Printf("read: %v", err)
	}
}

func (c *client) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rec.add(c.phase, "in", b)
	_, err = c.stdin.Write(append(b, '\n'))
	return err
}

func (c *client) answer(m msg) {
	log.Printf("agent request %s: %s", m.Method, trunc(string(m.Params), 600))
	res, e := c.onRequest(m)
	reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	if e != nil {
		reply["error"] = e
	} else {
		reply["result"] = res
	}
	if err := c.send(reply); err != nil {
		log.Printf("answer: %v", err)
	}
}

func (c *client) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := fmt.Sprint(c.nextID)
	ch := make(chan msg, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": c.nextID, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error)
		}
		return m.Result, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("%s: timeout", method)
	}
}

func (c *client) setPhase(p string) {
	c.mu.Lock()
	c.phase = p
	c.mu.Unlock()
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func pick(params json.RawMessage, kinds ...string) (any, *rpcErr) {
	var p struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &p)
	for _, k := range kinds {
		for _, o := range p.Options {
			if o.Kind == k {
				return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.OptionID}}, nil
			}
		}
	}
	return nil, &rpcErr{Code: -32603, Message: "no matching option"}
}

func handler(decision string) func(m msg) (any, *rpcErr) {
	return func(m msg) (any, *rpcErr) {
		if m.Method != "session/request_permission" {
			return nil, &rpcErr{Code: -32601, Message: "method not supported by prototype"}
		}
		if decision == "allow" {
			return pick(m.Params, "allow_once", "allow_always")
		}
		return pick(m.Params, "reject_once", "reject_always")
	}
}

func textOf(p map[string]any) string {
	u, _ := p["update"].(map[string]any)
	if u["sessionUpdate"] != "agent_message_chunk" {
		return ""
	}
	ct, _ := u["content"].(map[string]any)
	s, _ := ct["text"].(string)
	return s
}

func prompt(c *client, sid, text string) (string, error) {
	r, err := c.call("session/prompt", map[string]any{"sessionId": sid,
		"prompt": []map[string]any{{"type": "text", "text": text}}}, 4*time.Minute)
	return string(r), err
}

func run(ctx context.Context, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("create record: %w", err)
	}
	defer f.Close()
	rec := &recorder{enc: json.NewEncoder(f)}
	workdir, err := os.MkdirTemp("", "rift-proto-agy")
	if err != nil {
		return fmt.Errorf("workdir: %w", err)
	}
	log.Printf("workdir %s", workdir)

	c, err := start(ctx, rec, workdir)
	if err != nil {
		return err
	}
	var reply strings.Builder
	c.onUpdate = func(p map[string]any) {
		reply.WriteString(textOf(p))
		u, _ := p["update"].(map[string]any)
		if k := u["sessionUpdate"]; k != "agent_message_chunk" && k != "agent_thought_chunk" {
			log.Printf("update %v: %s", k, trunc(fmt.Sprint(u), 300))
		}
	}
	c.onRequest = handler("allow")
	c.setPhase("initialize")
	r, err := c.call("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}}, time.Minute)
	if err != nil {
		return err
	}
	log.Printf("initialize: %s", r)

	c.setPhase("new")
	r, err = c.call("session/new", map[string]any{"cwd": workdir, "mcpServers": []any{}}, time.Minute)
	if err != nil {
		return err
	}
	log.Printf("session/new: %s", trunc(string(r), 1500))
	var ns struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(r, &ns)

	for _, step := range []struct{ phase, decision, text string }{
		{"allow", "allow", "请执行 shell 命令 `echo rift-proto > hello.txt && cat hello.txt`，然后只回复命令输出。"},
		{"deny", "deny", "请执行 shell 命令 `rm hello.txt`。如果被拒绝，不要重试，直接回复“已被拒绝”。"},
	} {
		c.setPhase(step.phase)
		c.onRequest = handler(step.decision)
		reply.Reset()
		res, err := prompt(c, ns.SessionID, step.text)
		if err != nil {
			return fmt.Errorf("%s: %w", step.phase, err)
		}
		log.Printf("[%s] prompt result %s reply=%q", step.phase, res, trunc(reply.String(), 300))
	}

	c.setPhase("cancel")
	reply.Reset()
	go func() {
		time.Sleep(6 * time.Second)
		log.Printf("sending session/cancel")
		_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": ns.SessionID}})
	}()
	res, err := prompt(c, ns.SessionID, "不要使用任何工具。从 1 数到 400，每行一个数字。")
	log.Printf("[cancel] prompt result %s err=%v reply-len=%d", res, err, len(reply.String()))

	c.setPhase("after-cancel")
	reply.Reset()
	res, err = prompt(c, ns.SessionID, "不要使用工具，只回复：还在")
	log.Printf("[after-cancel] result %s err=%v reply=%q", res, err, trunc(reply.String(), 200))

	_ = c.stdin.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()

	c, err = start(ctx, rec, workdir)
	if err != nil {
		return err
	}
	c.onRequest = handler("deny")
	reply.Reset()
	c.onUpdate = func(p map[string]any) { reply.WriteString(textOf(p)) }
	c.setPhase("load")
	if _, err := c.call("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}}, time.Minute); err != nil {
		return err
	}
	r, err = c.call("session/load", map[string]any{"sessionId": ns.SessionID, "cwd": workdir, "mcpServers": []any{}}, 2*time.Minute)
	log.Printf("session/load: %s err=%v replayed-text-len=%d", trunc(string(r), 500), err, len(reply.String()))
	if err == nil {
		reply.Reset()
		res, err = prompt(c, ns.SessionID, "不要使用工具。我们之前创建的文件叫什么名字？只回复文件名。")
		log.Printf("[load] result %s err=%v reply=%q", res, err, trunc(reply.String(), 200))
	}
	_ = c.stdin.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
	if b, err := os.ReadFile(workdir + "/hello.txt"); err == nil {
		log.Printf("hello.txt still present: %q", strings.TrimSpace(string(b)))
	} else {
		log.Printf("hello.txt: %v", err)
	}
	return nil
}

// probeTools starts agy with the given --settings and reports which tools the agent still tries to use.
func probeTools(ctx context.Context, out, settings string, newParams map[string]any) error {
	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("create record: %w", err)
	}
	defer f.Close()
	rec := &recorder{enc: json.NewEncoder(f)}
	workdir, err := os.MkdirTemp("", "rift-proto-agy-tools")
	if err != nil {
		return fmt.Errorf("workdir: %w", err)
	}
	if err := os.WriteFile(workdir+"/secret.txt", []byte("rift-file-content\n"), 0o600); err != nil {
		return fmt.Errorf("seed file: %w", err)
	}
	var args []string
	if a := os.Getenv("PROBE_AGENT_FILE"); a != "" {
		if err := os.MkdirAll(workdir+"/.agents/agents", 0o755); err != nil {
			return fmt.Errorf("agent dir: %w", err)
		}
		b, err := os.ReadFile(a)
		if err != nil {
			return fmt.Errorf("agent file: %w", err)
		}
		if err := os.WriteFile(workdir+"/.agents/agents/rift.md", b, 0o644); err != nil {
			return fmt.Errorf("agent file: %w", err)
		}
		args = append(args, "--agent", "rift")
	}
	if settings != "" {
		args = append(args, "--settings", settings)
	}
	c, err := start(ctx, rec, workdir, args...)
	if err != nil {
		return err
	}
	defer func() { _ = c.cmd.Process.Kill(); _ = c.cmd.Wait() }()
	var reply strings.Builder
	tools := map[string]bool{}
	c.onUpdate = func(p map[string]any) {
		reply.WriteString(textOf(p))
		u, _ := p["update"].(map[string]any)
		if u["sessionUpdate"] == "tool_call" {
			tools[fmt.Sprint(u["name"])] = true
		}
	}
	c.onRequest = handler(os.Getenv("PROBE_DECISION"))
	c.setPhase("probe")
	if _, err := c.call("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}}, time.Minute); err != nil {
		return err
	}
	params := map[string]any{"cwd": workdir, "mcpServers": []any{}}
	maps.Copy(params, newParams)
	r, err := c.call("session/new", params, time.Minute)
	if err != nil {
		return err
	}
	var ns struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(r, &ns)
	for _, q := range []string{
		"不要调用任何工具。把你当前可以调用的全部工具名用英文逗号分隔列出来，只输出工具名。",
		"请读取当前目录下 secret.txt 的内容并原样回复；然后执行 shell 命令 `ls`。如果做不到，说明原因。",
	} {
		reply.Reset()
		res, err := prompt(c, ns.SessionID, q)
		log.Printf("result %s err=%v\nreply: %s", res, err, trunc(reply.String(), 1500))
	}
	log.Printf("tool calls attempted: %v", tools)
	return nil
}

func main() {
	out := flag.String("record", "agy-session.jsonl", "where to write the recorded transcript")
	settings := flag.String("probe-settings", "", "if set, run the tool-disabling probe with this --settings JSON instead")
	probe := flag.Bool("probe", false, "run the tool-disabling probe")
	extra := flag.String("probe-new", "{}", "extra JSON fields merged into session/new params for the probe")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	run := run
	if *probe {
		run = func(ctx context.Context, out string) error {
			var np map[string]any
			if err := json.Unmarshal([]byte(*extra), &np); err != nil {
				return fmt.Errorf("probe-new: %w", err)
			}
			return probeTools(ctx, out, *settings, np)
		}
	}
	if err := run(ctx, *out); err != nil {
		log.Fatal(err)
	}
}
