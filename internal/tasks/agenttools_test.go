package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"rift/internal/agenttools"
	"rift/internal/protocol"
)

var pngHead = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func toolsEnv(t *testing.T, shared string) (*env, string) {
	t.Helper()
	e := setup(t)
	e.opt.AgentTools = &AgentTools{Command: "/opt/rift/riftd", Socket: "/s/riftd.sock"}
	if shared != "" {
		e.opt.Shared = func(uid string) ([]string, bool) { return []string{shared}, uid == "u_alice" }
	}
	e.m.Close()
	e.m = e.newManager(t)
	tmp := filepath.Join(filepath.Dir(e.workdir), "claude-tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	e.m.agentTemp = []string{tmp}
	return e, tmp
}

// tokenOf reads the token riftd wrote into the task's MCP config, checking the file's shape and mode.
func tokenOf(t *testing.T, e *env, id string) string {
	t.Helper()
	p := filepath.Join(e.opt.DataDir, "agent-tools", id+".json")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", fi.Mode())
	}
	var cfg struct {
		MCPServers map[string]struct {
			Type, Command string
			Args          []string
			Env           map[string]string
		} `json:"mcpServers"`
	}
	data, _ := os.ReadFile(p)
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	s := cfg.MCPServers[agenttools.ServerName]
	if s.Type != "stdio" || s.Command != "/opt/rift/riftd" || len(s.Args) < 3 || s.Args[2] != "/s/riftd.sock" {
		t.Fatalf("config: %s", data)
	}
	tok := s.Env[agenttools.TokenEnv]
	if len(tok) != 64 {
		t.Fatalf("token %q", tok)
	}
	return tok
}

func write(t *testing.T, p string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublishImageOwner(t *testing.T) {
	e, tmp := toolsEnv(t, "")
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAuto, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	tok := tokenOf(t, e, task.ID)

	outside := filepath.Join(filepath.Dir(e.workdir), "outside")
	write(t, filepath.Join(e.workdir, "out", "shot.png"), pngHead)
	write(t, filepath.Join(tmp, "gen.png"), pngHead)
	write(t, filepath.Join(outside, "secret.png"), pngHead)
	write(t, filepath.Join(e.workdir, "notes.txt"), []byte("hello"))
	write(t, filepath.Join(e.workdir, "big.png"), append(append([]byte{}, pngHead...), make([]byte, MaxImageBytes)...))
	if err := os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(e.workdir, "link.png")); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, path string
		want       string // "" ok, "user", "large"
	}{
		{"relative", "out/shot.png", ""},
		{"absolute", filepath.Join(e.workdir, "out", "shot.png"), ""},
		{"claude temp", filepath.Join(tmp, "gen.png"), ""},
		{"outside", filepath.Join(outside, "secret.png"), "user"},
		{"symlink escape", "link.png", "user"},
		{"dotdot", "../outside/secret.png", "user"},
		{"not image", "notes.txt", "user"},
		{"directory", "out", "user"},
		{"missing", "nope.png", "user"},
		{"empty", "  ", "user"},
		{"too large", "big.png", "large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := e.m.PublishImage(ctx, tok, tc.path)
			var ue *UserError
			var te *TooLargeError
			switch tc.want {
			case "":
				if err != nil || out.URL != protocol.AttachmentURLPrefix+out.Attachment.ID || out.Attachment.Kind != protocol.AttachmentImage {
					t.Fatalf("got %+v, %v", out, err)
				}
				_, rc, err := e.m.OpenAttachment(ctx, task.ID, out.Attachment.ID)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := io.ReadAll(rc)
				rc.Close()
				if !bytes.Equal(b, pngHead) {
					t.Fatalf("bytes %q", b)
				}
			case "user":
				if !errors.As(err, &ue) {
					t.Fatalf("want UserError, got %+v, %v", out, err)
				}
			case "large":
				if !errors.As(err, &te) {
					t.Fatalf("want TooLargeError, got %v", err)
				}
			}
		})
	}

	for _, bad := range []string{"", "x", tok[:63] + "0"} {
		if bad == tok {
			continue
		}
		if _, err := e.m.PublishImage(ctx, bad, "out/shot.png"); !errors.Is(err, ErrAgentToken) {
			t.Fatalf("token %q: %v", bad, err)
		}
	}

	if err := e.m.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.opt.DataDir, "agent-tools")); !os.IsNotExist(err) {
		t.Fatalf("agent-tools after purge: %v", err)
	}
	if _, err := e.m.PublishImage(ctx, tok, "out/shot.png"); !errors.Is(err, ErrAgentToken) {
		t.Fatalf("after purge: %v", err)
	}
}

func TestPublishImageSharedUser(t *testing.T) {
	shared := filepath.Join(t.TempDir(), "shared")
	e, tmp := toolsEnv(t, shared)
	ctx := context.Background()
	write(t, filepath.Join(shared, "a.png"), pngHead)
	write(t, filepath.Join(tmp, "gen.png"), pngHead)
	write(t, filepath.Join(e.workdir, "owner.png"), pngHead)
	alice := Creator{UserID: "u_alice", Name: "Alice"}
	task, err := e.m.CreateAs(ctx, alice, protocol.CreateTaskRequest{Workdir: shared, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "hi", ClientMsgID: "sh-1"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	tok := tokenOf(t, e, task.ID)

	out, err := e.m.PublishImage(ctx, tok, "a.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.m.OpenAttachment(ctx, task.ID, out.Attachment.ID); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	for _, p := range []string{filepath.Join(tmp, "gen.png"), filepath.Join(e.workdir, "owner.png")} {
		if _, err := e.m.PublishImage(ctx, tok, p); !errors.As(err, &ue) {
			t.Fatalf("%s: %v", p, err)
		}
	}
	// Once the share is gone, even the shared directory is refused.
	e.m.opt.Shared = func(string) ([]string, bool) { return nil, false }
	if _, err := e.m.PublishImage(ctx, tok, "a.png"); !errors.As(err, &ue) {
		t.Fatalf("after unshare: %v", err)
	}
}

func TestPublishImageChat(t *testing.T) {
	e, tmp := toolsEnv(t, "")
	e.m.Close()
	e.opt.ChatRoot = filepath.Join(filepath.Dir(e.workdir), "chats")
	e.m = e.newManager(t)
	e.m.agentTemp = []string{tmp}
	ctx := context.Background()
	chat, other := e.createChat(t, "hi"), e.createChat(t, "hi")
	e.wait(t, chat.ID, protocol.TaskIdle)
	e.wait(t, other.ID, protocol.TaskIdle)
	tok := tokenOf(t, e, chat.ID)

	own := write(t, filepath.Join(chat.Workdir, "own.png"), pngHead)
	outside := write(t, filepath.Join(filepath.Dir(e.workdir), "outside", "pic.png"), pngHead)
	others := write(t, filepath.Join(other.Workdir, "other.png"), pngHead)
	if err := os.Symlink(outside, filepath.Join(chat.Workdir, "link.png")); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{"own.png", own, outside} {
		if _, err := e.m.PublishImage(ctx, tok, p); err != nil {
			t.Errorf("own agent, %s: %v", p, err)
		}
	}

	// A borrowed agent's chat stays inside its own folder (decision 0115).
	tk, err := e.m.get(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	tk.mu.Lock()
	tk.t.AgentDeviceID = "d_lender"
	tk.mu.Unlock()
	if _, err := e.m.PublishImage(ctx, tok, "own.png"); err != nil {
		t.Errorf("borrowed agent, own folder: %v", err)
	}
	for _, p := range []string{outside, others, "link.png"} {
		var ue *UserError
		if _, err := e.m.PublishImage(ctx, tok, p); !errors.As(err, &ue) {
			t.Errorf("borrowed agent, %s: want UserError, got %v", p, err)
		}
	}
}

func TestNoAgentToolsWithoutOption(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAuto, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := os.Stat(filepath.Join(e.opt.DataDir, "agent-tools")); !os.IsNotExist(err) {
		t.Fatalf("agent-tools dir: %v", err)
	}
}

func TestPublishImageSVG(t *testing.T) {
	e, _ := toolsEnv(t, "")
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAuto, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	tok := tokenOf(t, e, task.ID)

	svg := []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><circle r="4"/></svg>`)
	write(t, filepath.Join(e.workdir, "pelican.svg"), svg)
	write(t, filepath.Join(e.workdir, "upper.SVG"), svg)
	write(t, filepath.Join(e.workdir, "fake.svg"), []byte("hello"))
	write(t, filepath.Join(e.workdir, "svg.txt"), svg)
	write(t, filepath.Join(e.workdir, "nul.svg"), append(append([]byte{}, svg...), 0))

	for _, name := range []string{"pelican.svg", "upper.SVG"} {
		out, err := e.m.PublishImage(ctx, tok, name)
		if err != nil || out.Attachment.MIME != "image/svg+xml" || out.Attachment.Kind != protocol.AttachmentImage {
			t.Fatalf("%s: got %+v, %v", name, out, err)
		}
		_, rc, err := e.m.OpenAttachment(ctx, task.ID, out.Attachment.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		if !bytes.Equal(b, svg) {
			t.Fatalf("%s: bytes %q", name, b)
		}
	}
	for _, name := range []string{"fake.svg", "svg.txt", "nul.svg"} {
		var ue *UserError
		if out, err := e.m.PublishImage(ctx, tok, name); !errors.As(err, &ue) {
			t.Fatalf("%s: want UserError, got %+v, %v", name, out, err)
		}
	}
}
