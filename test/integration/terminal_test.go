package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

// A real riftd opens the owner's terminal over the local socket, and a crashed riftd leaves no shell behind.
func TestTerminalOverLocalSocket(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	workdir, _ = filepath.EvalSymlinks(workdir)
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://riftd/v1/tasks/"+task.ID+"/terminal?cols=100&rows=30", &websocket.DialOptions{HTTPClient: r.client})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("echo \"CWD=$(pwd)\" N=$((40+2)); echo SH=$$\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	want := regexp.MustCompile(regexp.QuoteMeta("CWD="+workdir) + ` N=42[\s\S]*SH=(\d+)`)
	var m []string
	for m == nil {
		typ, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v; got %q", err, out.String())
		}
		if typ == websocket.MessageBinary {
			out.Write(data)
			m = want.FindStringSubmatch(out.String())
		}
	}
	sh, _ := strconv.Atoi(m[1])

	r.kill()
	deadline := time.Now().Add(15 * time.Second)
	for !errors.Is(syscall.Kill(sh, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			t.Fatalf("shell %d outlived riftd", sh)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
