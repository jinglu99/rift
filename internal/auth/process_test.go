package auth

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// serveCaller answers each request with the task its caller works for, or "user".
func serveCaller(t *testing.T, ps *Processes) (socket string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ra")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket = filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ConnContext: ConnContext, Handler: LocalFrom(ps, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := From(r.Context())
		if !p.Local || !p.Owner {
			t.Errorf("a local request came in as %+v", p)
		}
		if p.AgentTask == "" {
			_, _ = io.WriteString(w, "user")
			return
		}
		_, _ = io.WriteString(w, p.AgentTask)
	}))}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return socket
}

// ask runs a shell that has a shell of its own make the request, once Track has been told of the outer one.
func ask(t *testing.T, socket string, track func(pid int)) string {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl here")
	}
	cmd := exec.Command("/bin/sh", "-c", `read go; /bin/sh -c "curl -s --unix-socket '$1' http://riftd/; true"; true`, "sh", socket)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if track != nil {
		track(cmd.Process.Pid)
	}
	_, _ = io.WriteString(in, "go\n")
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRequestsFromBelowAnAgentCarryItsTask(t *testing.T) {
	ps := &Processes{}
	socket := serveCaller(t, ps)
	if got := ask(t, socket, nil); got != "user" {
		t.Errorf("with no agent running the caller is %q", got)
	}
	defer ps.Track(1<<30, "t_other")()
	if got := ask(t, socket, nil); got != "user" {
		t.Errorf("beside an agent the user's own shell is %q", got)
	}
	var gone func()
	if got := ask(t, socket, func(pid int) { gone = ps.Track(pid, "t_1") }); got != "t_1" {
		t.Errorf("a command two shells below the agent is %q", got)
	}
	gone()
	if task, any := ps.taskOf([]int{1 << 30}); task != "t_other" || !any {
		t.Errorf("ending one agent took another off: %q %v", task, any)
	}
}

func TestTheClosestAgentCounts(t *testing.T) {
	ps := &Processes{}
	ps.Track(10, "outer")
	ps.Track(20, "inner")
	if task, _ := ps.taskOf([]int{30, 20, 10, 1}); task != "inner" {
		t.Errorf("got %q", task)
	}
}

func TestLateGoneLeavesTheNextAgentAlone(t *testing.T) {
	ps := &Processes{}
	first := ps.Track(10, "t_1")
	ps.Track(10, "t_2")
	first()
	if task, _ := ps.taskOf([]int{10}); task != "t_2" {
		t.Errorf("got %q", task)
	}
}
