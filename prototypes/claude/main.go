// Command claude is the M1-A prototype: it drives the real Claude Code CLI over stream-json
// and records every line in both directions so the run can be replayed by a fake agent.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type recorder struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (r *recorder) add(phase, dir, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.enc.Encode(map[string]any{"phase": phase, "dir": dir, "line": json.RawMessage(line)})
}

type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan map[string]any
	rec    *recorder
	phase  string
	nextID int
}

func start(ctx context.Context, rec *recorder, phase, workdir string, args ...string) (*proc, error) {
	base := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--permission-prompt-tool", "stdio", "--include-partial-messages"}
	cmd := exec.CommandContext(ctx, "claude", append(base, args...)...)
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
		return nil, fmt.Errorf("start claude: %w", err)
	}
	p := &proc{cmd: cmd, stdin: in, lines: make(chan map[string]any, 1024), rec: rec, phase: phase}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			line := sc.Text()
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) != nil {
				log.Printf("non-json stdout: %s", line)
				continue
			}
			rec.add(p.phase, "out", line)
			p.lines <- m
		}
		close(p.lines)
	}()
	return p, nil
}

func (p *proc) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	p.rec.add(p.phase, "in", string(b))
	_, err = p.stdin.Write(append(b, '\n'))
	return err
}

func (p *proc) control(sub string, extra map[string]any) error {
	p.nextID++
	req := map[string]any{"subtype": sub}
	for k, v := range extra {
		req[k] = v
	}
	return p.write(map[string]any{"type": "control_request", "request_id": fmt.Sprintf("req_%d", p.nextID), "request": req})
}

func (p *proc) user(text string) error {
	return p.write(map[string]any{"type": "user", "session_id": "", "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": text}})
}

// turn runs until a result message; onPermission decides can_use_tool, onDelta may act on streaming.
func (p *proc) turn(timeout time.Duration, onPermission func(req map[string]any) map[string]any, onDelta func(n int)) (map[string]any, error) {
	deadline := time.After(timeout)
	deltas := 0
	for {
		select {
		case <-deadline:
			return nil, fmt.Errorf("turn timeout")
		case m, ok := <-p.lines:
			if !ok {
				return nil, fmt.Errorf("claude exited")
			}
			switch m["type"] {
			case "result":
				return m, nil
			case "stream_event":
				deltas++
				if onDelta != nil {
					onDelta(deltas)
				}
			case "control_request":
				req, _ := m["request"].(map[string]any)
				if req["subtype"] != "can_use_tool" {
					log.Printf("unhandled control_request %v", req["subtype"])
					continue
				}
				log.Printf("permission request: tool=%v input=%v", req["tool_name"], req["input"])
				resp := onPermission(req)
				if err := p.write(map[string]any{"type": "control_response", "response": map[string]any{
					"subtype": "success", "request_id": m["request_id"], "response": resp}}); err != nil {
					return nil, err
				}
			case "control_response":
				log.Printf("control_response: %v", m["response"])
			case "system":
				log.Printf("system/%v", m["subtype"])
			}
		}
	}
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func allow(req map[string]any) map[string]any {
	return map[string]any{"behavior": "allow", "updatedInput": req["input"]}
}

func deny(req map[string]any) map[string]any {
	return map[string]any{"behavior": "deny", "message": "用户拒绝了这条命令"}
}

func summary(label string, r map[string]any) {
	res, _ := r["result"].(string)
	if len(res) > 200 {
		res = res[:200] + "…"
	}
	log.Printf("[%s] result subtype=%v is_error=%v session=%v denials=%v\n  %s", label, r["subtype"], r["is_error"], r["session_id"], r["permission_denials"], res)
}

func run(ctx context.Context, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("create record: %w", err)
	}
	defer f.Close()
	rec := &recorder{enc: json.NewEncoder(f)}
	workdir, err := os.MkdirTemp("", "rift-proto-claude")
	if err != nil {
		return fmt.Errorf("workdir: %w", err)
	}
	sid := uuid()
	log.Printf("session %s in %s", sid, workdir)

	p, err := start(ctx, rec, "first", workdir, "--session-id", sid)
	if err != nil {
		return err
	}
	if err := p.control("initialize", map[string]any{"hooks": nil}); err != nil {
		return err
	}

	p.phase = "allow"
	if err := p.user("请用 Bash 工具执行命令 `echo rift-proto > hello.txt && cat hello.txt`，然后只回复命令输出。"); err != nil {
		return err
	}
	r, err := p.turn(3*time.Minute, allow, nil)
	if err != nil {
		return fmt.Errorf("allow turn: %w", err)
	}
	summary("allow", r)

	p.phase = "deny"
	if err := p.user("请用 Bash 工具执行 `rm hello.txt`。如果被拒绝，不要重试，直接回复“已被拒绝”。"); err != nil {
		return err
	}
	r, err = p.turn(3*time.Minute, deny, nil)
	if err != nil {
		return fmt.Errorf("deny turn: %w", err)
	}
	summary("deny", r)

	p.phase = "interrupt"
	if err := p.user("不要使用任何工具。从 1 数到 300，每行一个数字。"); err != nil {
		return err
	}
	sent := false
	r, err = p.turn(3*time.Minute, deny, func(n int) {
		if n == 30 && !sent {
			sent = true
			log.Printf("sending interrupt after %d stream events", n)
			if err := p.control("interrupt", nil); err != nil {
				log.Printf("interrupt: %v", err)
			}
		}
	})
	if err != nil {
		return fmt.Errorf("interrupt turn: %w", err)
	}
	summary("interrupt", r)

	p.phase = "after-interrupt"
	if err := p.user("不要使用工具，只回复：还在"); err != nil {
		return err
	}
	r, err = p.turn(3*time.Minute, deny, nil)
	if err != nil {
		return fmt.Errorf("after interrupt: %w", err)
	}
	summary("after-interrupt", r)

	_ = p.stdin.Close()
	if err := p.cmd.Wait(); err != nil {
		log.Printf("first process exit: %v", err)
	}
	for range p.lines {
	}
	log.Printf("first process exit code %d", p.cmd.ProcessState.ExitCode())

	p, err = start(ctx, rec, "resume", workdir, "--resume", sid)
	if err != nil {
		return err
	}
	if err := p.control("initialize", map[string]any{"hooks": nil}); err != nil {
		return err
	}
	if err := p.user("不要使用工具。我们之前创建的文件叫什么名字？只回复文件名。"); err != nil {
		return err
	}
	r, err = p.turn(3*time.Minute, deny, nil)
	if err != nil {
		return fmt.Errorf("resume turn: %w", err)
	}
	summary("resume", r)
	_ = p.stdin.Close()
	_ = p.cmd.Wait()
	for range p.lines {
	}
	if b, err := os.ReadFile(workdir + "/hello.txt"); err == nil {
		log.Printf("hello.txt still present: %q", strings.TrimSpace(string(b)))
	} else {
		log.Printf("hello.txt: %v", err)
	}
	return nil
}

func main() {
	out := flag.String("record", "claude-session.jsonl", "where to write the recorded transcript")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := run(ctx, *out); err != nil {
		log.Fatal(err)
	}
}
