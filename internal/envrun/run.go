// Package envrun is rift-env: it runs one command with the values of the variables it names, asked of riftd with the
// task's token, and hides those values in what the command prints (decision 0180).
package envrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"rift/internal/agenttools"
	"rift/internal/protocol"
)

const (
	// Name is what agents call it: a link to the riftd binary, which looks at the name it was started by.
	Name = "rift-env"
	// TaskFileEnv says where the task's config with its token is; the token itself stays out of the environment, which
	// an agent prints freely.
	TaskFileEnv = "RIFT_TASK_FILE"

	exitRefused    = 125
	exitCannotRun  = 126
	exitNotFound   = 127
	askTimeout     = 30 * time.Second
	maxAnswerBytes = 8 << 20
	// maxPiped is past the longest value, so a longer one is refused rather than cut.
	maxPiped = 64 << 10
)

// pipeGrace is how long, once the command has ended, its output may stay silent before what still holds it open is left
// behind; tests shorten it.
var pipeGrace = 5 * time.Second

const usage = "用法：rift-env 变量名 [变量名…] -- 命令 [参数…]\n      rift-env --list\n      取得值的命令 | rift-env --set 变量名 [--note 说明]\n" +
	"命令里要直接写变量时用单引号：rift-env TOKEN -- sh -c 'curl -H \"Authorization: $TOKEN\" 网址'"

var name = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\z`)

type Options struct {
	TaskFile string
	Environ  []string
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
}

// Install makes dir/rift-env a link to exe, the running riftd.
func Install(dir, exe string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	link := filepath.Join(dir, Name)
	if got, err := os.Readlink(link); err == nil && got == exe {
		return nil
	}
	tmp := link + ".tmp"
	_ = os.Remove(tmp)
	if err := os.Symlink(exe, tmp); err != nil {
		return fmt.Errorf("link %s: %w", Name, err)
	}
	if err := os.Rename(tmp, link); err != nil {
		return fmt.Errorf("replace %s: %w", Name, err)
	}
	return nil
}

// save keeps what is piped in as a variable, without showing it.
func save(args []string, o Options, refuse func(string) int) int {
	withNote := len(args) == 4 && args[2] == "--note"
	if len(args) != 2 && !withNote || !name.MatchString(args[1]) {
		return refuse(usage)
	}
	r, err := open(o.TaskFile)
	if err != nil {
		return refuse(err.Error())
	}
	b, err := io.ReadAll(io.LimitReader(o.Stdin, maxPiped))
	v := strings.TrimSpace(string(b))
	if err != nil || v == "" {
		return refuse("没有读到值，请用管道把值传进来：取得值的命令 | rift-env --set " + args[1])
	}
	req := protocol.AgentSaveEnvRequest{Name: args[1], Value: v}
	if withNote {
		req.Note = args[3]
	}
	if err := r.ask(http.MethodPut, req, &struct{}{}); err != nil {
		return refuse(err.Error())
	}
	fmt.Fprintf(o.Stdout, "已保存 %s。这样使用：rift-env %s -- 命令\n", args[1], args[1])
	return 0
}

// Run does what args say and returns the exit status: the command's own, or 125 when it was not started.
func Run(args []string, o Options) int {
	refuse := func(msg string) int {
		fmt.Fprintln(o.Stderr, "rift-env: "+msg)
		return exitRefused
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(o.Stdout, usage)
		return 0
	}
	if len(args) > 0 && args[0] == "--set" {
		return save(args, o, refuse)
	}
	list := len(args) == 1 && args[0] == "--list"
	at := slices.Index(args, "--")
	if !list && (at < 1 || at == len(args)-1 || slices.ContainsFunc(args[:at], func(n string) bool { return !name.MatchString(n) })) {
		return refuse(usage)
	}
	r, err := open(o.TaskFile)
	if err != nil {
		return refuse(err.Error())
	}
	if list {
		var l protocol.AgentEnvList
		if err := r.ask(http.MethodGet, nil, &l); err != nil {
			return refuse(err.Error())
		}
		fmt.Fprint(o.Stdout, agenttools.FormatEnv(l.Vars))
		return 0
	}
	names, command := args[:at], args[at+1:]
	var got protocol.AgentEnvResponse
	if err := r.ask(http.MethodPost, protocol.AgentEnvRequest{Names: names}, &got); err != nil {
		return refuse(err.Error())
	}
	env := slices.DeleteFunc(slices.Clone(o.Environ), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, k)
	})
	for i, n := range names {
		v, ok := got.Values[n]
		if !ok {
			return refuse("没有拿到 " + n + " 的值")
		}
		if !slices.Contains(names[:i], n) {
			env = append(env, n+"="+v)
		}
	}
	hide := maps.Clone(got.Values)
	maps.DeleteFunc(hide, func(n, _ string) bool { return slices.Contains(got.Plain, n) })
	return start(command, env, hide, o)
}

// start runs command with env, hiding values in what it prints.
func start(command, env []string, values map[string]string, o Options) int {
	stdout, stderr := NewMasker(o.Stdout, values), NewMasker(o.Stderr, values)
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env, cmd.Stdin = env, o.Stdin
	// The pipes are ours rather than exec's: its WaitDelay would drop output that a slow reader has not got to yet.
	outR, outW, err := os.Pipe()
	if err != nil {
		fmt.Fprintln(o.Stderr, "rift-env: 没能运行 "+command[0])
		return exitCannotRun
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_, _ = outR.Close(), outW.Close()
		fmt.Fprintln(o.Stderr, "rift-env: 没能运行 "+command[0])
		return exitCannotRun
	}
	defer outR.Close()
	defer errR.Close()
	cmd.Stdout, cmd.Stderr = outW, errW
	// Stdin that is no file is copied by exec; it must not keep the agent waiting once the command has ended.
	cmd.WaitDelay = pipeGrace
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	err = cmd.Start()
	_, _ = outW.Close(), errW.Close()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(o.Stderr, "rift-env: 找不到命令 "+command[0])
			return exitNotFound
		}
		fmt.Fprintln(o.Stderr, "rift-env: 没能运行 "+command[0])
		return exitCannotRun
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	var ended atomic.Bool
	var copies sync.WaitGroup
	copies.Go(func() { pass(outR, stdout, &ended) })
	copies.Go(func() { pass(errR, stderr, &ended) })
	_ = cmd.Wait()
	close(done)
	ended.Store(true)
	quiet := time.Now().Add(pipeGrace)
	_, _ = outR.SetReadDeadline(quiet), errR.SetReadDeadline(quiet)
	copies.Wait()
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return cmd.ProcessState.ExitCode()
}

// pass copies r to m until r ends, or, once the command has ended, until nothing has come for pipeGrace: something it
// left running may hold r open for ever.
func pass(r *os.File, m *Masker, ended *atomic.Bool) {
	buf := make([]byte, 32<<10)
	for {
		if ended.Load() {
			_ = r.SetReadDeadline(time.Now().Add(pipeGrace))
		}
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := m.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			_ = m.Flush()
			return
		}
	}
}

// daemon is where the task's riftd listens and the token that says which task is asking.
type daemon struct{ socket, token string }

func open(taskFile string) (daemon, error) {
	outside := errors.New("只能在 Rift 的任务里使用")
	b, err := os.ReadFile(taskFile)
	if taskFile == "" || err != nil {
		return daemon{}, outside
	}
	var cfg struct {
		Servers map[string]struct {
			Args []string          `json:"args"`
			Env  map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return daemon{}, outside
	}
	s := cfg.Servers[agenttools.ServerName]
	r := daemon{token: s.Env[agenttools.TokenEnv]}
	if i := slices.Index(s.Args, "--socket"); i >= 0 && i+1 < len(s.Args) {
		r.socket = s.Args[i+1]
	}
	if r.socket == "" || r.token == "" {
		return daemon{}, outside
	}
	return r, nil
}

// ask calls riftd; its errors are for the agent to read and never hold the token or a value.
func (r daemon) ask(method string, body, out any) error {
	var b bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			return errors.New("请求写不出来")
		}
	}
	client := &http.Client{Timeout: askTimeout, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", r.socket)
	}}}
	req, err := http.NewRequest(method, "http://riftd/v1/agent/env", &b)
	if err != nil {
		return errors.New("请求写不出来")
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("连不上 Rift，它可能正在重启，请稍后再试")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if err != nil {
		return errors.New("连不上 Rift，它可能正在重启，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK {
		var e protocol.ErrorResponse
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("Rift 返回 %d", resp.StatusCode)
	}
	if json.Unmarshal(data, out) != nil {
		return errors.New("看不懂 Rift 的回答，它的版本可能不同，请重新开始任务")
	}
	return nil
}
