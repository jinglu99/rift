// Package envrun is rift-env: it runs one command with the values of the variables it names, asked of riftd with the
// task's token, and hides those values in what the command prints (decision 0160).
package envrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	pipeGrace      = 5 * time.Second
	maxAnswerBytes = 8 << 20
)

const usage = "用法：rift-env 变量名 [变量名…] -- 命令 [参数…]\n      rift-env --list\n" +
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

// Run does what args say and returns the exit status: the command's own, or 125 when it was not started.
func Run(args []string, o Options) int {
	refuse := func(msg string) int {
		fmt.Fprintln(o.Stderr, "rift-env: "+msg)
		return exitRefused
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
		printList(o.Stdout, l.Vars)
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
	return start(command, env, got.Values, o)
}

func start(command, env []string, values map[string]string, o Options) int {
	stdout, stderr := NewMasker(o.Stdout, values), NewMasker(o.Stderr, values)
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, o.Stdin, stdout, stderr
	// Something the command left running may keep its output open; that must not keep the agent waiting.
	cmd.WaitDelay = pipeGrace
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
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
	_ = cmd.Wait()
	close(done)
	_, _ = stdout.Flush(), stderr.Flush()
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return cmd.ProcessState.ExitCode()
}

func printList(w io.Writer, vars []protocol.EnvVarRef) {
	if len(vars) == 0 {
		fmt.Fprintln(w, "没有环境变量。用户可以在 Rift 的设置里添加。")
		return
	}
	for _, v := range vars {
		where := "可以使用"
		if !v.HasValue {
			where = "这台设备没有值"
			if len(v.Devices) > 0 {
				where += "，" + strings.Join(v.Devices, "、") + " 上有"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", v.Name, where, v.Note)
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
