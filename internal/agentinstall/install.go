// Package agentinstall installs an agent CLI on this device with its official install script (decision 0099).
package agentinstall

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// Official are the only scripts production installs from; requests name an agent, never an address.
var Official = map[protocol.AgentKind]string{
	protocol.AgentClaudeCode:  "https://claude.ai/install.sh",
	protocol.AgentAntigravity: "https://antigravity.google/cli/install.sh",
}

// OfficialRedirects are the other hosts an official script address may send the download to.
var OfficialRedirects = map[protocol.AgentKind][]string{
	protocol.AgentClaudeCode: {"downloads.claude.ai"},
}

// Commands are what each install must leave findable.
var Commands = map[protocol.AgentKind]string{
	protocol.AgentClaudeCode:  "claude",
	protocol.AgentAntigravity: "agy",
}

// LoginArgs sign each agent in on a terminal without a browser: it prints a link and waits for the pasted code.
var LoginArgs = map[protocol.AgentKind][]string{
	protocol.AgentClaudeCode:  {"auth", "login"},
	protocol.AgentAntigravity: {"login", "--no-browser"},
}

// LoginEnv is added to each agent's login command. Claude Code otherwise waits on its non-essential requests (telemetry,
// update checks) before drawing anything, and where one of them hangs the login terminal stays blank.
var LoginEnv = map[protocol.AgentKind][]string{
	protocol.AgentClaudeCode: {"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"},
}

// Names are the agents as users see them.
var Names = map[protocol.AgentKind]string{
	protocol.AgentClaudeCode:  "Claude Code",
	protocol.AgentAntigravity: "agy",
}

const (
	maxOutput = 64 << 10
	maxScript = 1 << 20
)

var ErrUnknownAgent = errors.New("不认识的 Agent")

// BusyError refuses an install while another agent is being installed on this device.
type BusyError struct{ Running protocol.AgentKind }

func (e *BusyError) Error() string {
	return fmt.Sprintf("正在安装 %s，装完再试", Names[e.Running])
}

type Options struct {
	Scripts  map[protocol.AgentKind]string
	Commands map[protocol.AgentKind]string
	// Redirects lists, per agent, the hosts besides the script's own that its download may be redirected to.
	Redirects map[protocol.AgentKind][]string
	// HTTP fetches the scripts; nil uses a client with a 60-second timeout.
	HTTP *http.Client
	// Bash runs the script from its standard input; empty means "bash" on PATH.
	Bash    string
	Timeout time.Duration
	// OnDone runs after each install ends, so cached agent detection can be dropped.
	OnDone func(protocol.AgentKind)
	// Unsupported says why this device cannot run an agent ("" when it can); nil checks nothing. Production uses CPUProblem.
	Unsupported func(protocol.AgentKind) string
}

type Manager struct {
	opt    Options
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	states map[protocol.AgentKind]protocol.AgentInstallState
	out    *tail
	wg     sync.WaitGroup
}

func New(opt Options) *Manager {
	if opt.HTTP == nil {
		opt.HTTP = &http.Client{Timeout: 60 * time.Second}
	}
	if opt.Bash == "" {
		opt.Bash = "bash"
	}
	if opt.Timeout == 0 {
		opt.Timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{opt: opt, ctx: ctx, cancel: cancel, states: map[protocol.AgentKind]protocol.AgentInstallState{}}
}

// Close stops a running install and waits for it.
func (m *Manager) Close() {
	m.cancel()
	m.wg.Wait()
}

// Running is how many agents are being installed right now.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, st := range m.states {
		if st.Status == protocol.InstallRunning {
			n++
		}
	}
	return n
}

// State is the latest install of kind; idle when none ran since riftd started.
func (m *Manager) State(kind protocol.AgentKind) protocol.AgentInstallState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked(kind)
}

func (m *Manager) stateLocked(kind protocol.AgentKind) protocol.AgentInstallState {
	st, ok := m.states[kind]
	if !ok {
		return protocol.AgentInstallState{Agent: kind, Status: protocol.InstallIdle}
	}
	if st.Status == protocol.InstallRunning && m.out != nil {
		st.Output = m.out.String()
	}
	return st
}

// Unsupported says why this device cannot run kind; "" when it can.
func (m *Manager) Unsupported(kind protocol.AgentKind) string {
	if m.opt.Unsupported == nil {
		return ""
	}
	return m.opt.Unsupported(kind)
}

// Start begins installing kind, or reports the install of kind already running.
func (m *Manager) Start(_ context.Context, kind protocol.AgentKind) (protocol.AgentInstallState, error) {
	script, ok := m.opt.Scripts[kind]
	command := m.opt.Commands[kind]
	if !ok || command == "" {
		return protocol.AgentInstallState{}, ErrUnknownAgent
	}
	if msg := m.Unsupported(kind); msg != "" {
		return protocol.AgentInstallState{}, &UnsupportedError{Msg: msg}
	}
	u, err := url.Parse(script)
	if err != nil || u.Scheme != "https" {
		return protocol.AgentInstallState{}, fmt.Errorf("安装脚本地址必须是 https：%s", script)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, st := range m.states {
		if st.Status != protocol.InstallRunning {
			continue
		}
		if k == kind {
			return m.stateLocked(kind), nil
		}
		return protocol.AgentInstallState{}, &BusyError{Running: k}
	}
	st := protocol.AgentInstallState{Agent: kind, Status: protocol.InstallRunning, StartedAt: stamp()}
	m.states[kind] = st
	m.out = &tail{}
	m.wg.Add(1)
	go m.run(kind, u, m.opt.Redirects[kind], command, m.out)
	return st, nil
}

func (m *Manager) run(kind protocol.AgentKind, u *url.URL, redirects []string, command string, out *tail) {
	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(m.ctx, m.opt.Timeout)
	defer cancel()
	st := protocol.AgentInstallState{Agent: kind, Status: protocol.InstallFailed}
	script, err := m.fetch(ctx, u, redirects)
	switch {
	case err != nil:
		st.Error = "这台设备下载不了安装脚本，可以在这台设备上手动运行下面的命令"
		st.ManualCommand = "curl -fsSL " + u.String() + " | bash"
	default:
		err = m.exec(ctx, script, out)
		var exit *exec.ExitError
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			st.Error = fmt.Sprintf("安装超时（超过 %s），已停止", m.opt.Timeout)
		case ctx.Err() != nil:
			st.Error = "安装被中止"
		case errors.As(err, &exit):
			st.Error = fmt.Sprintf("安装脚本出错退出（退出码 %d）", exit.ExitCode())
		case err != nil:
			st.Error = "没能运行安装脚本：" + err.Error()
		default:
			if _, lerr := agent.LookPath(command); lerr != nil {
				st.Error = "装完了，但还是找不到 " + command
			} else {
				st.Status = protocol.InstallDone
			}
		}
	}
	m.mu.Lock()
	st.StartedAt = m.states[kind].StartedAt
	st.EndedAt = stamp()
	st.Output = out.String()
	m.states[kind] = st
	m.out = nil
	m.mu.Unlock()
	if m.opt.OnDone != nil {
		m.opt.OnDone(kind)
	}
}

func (m *Manager) fetch(ctx context.Context, u *url.URL, redirects []string) ([]byte, error) {
	c := *m.opt.HTTP
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Scheme != "https" || (req.URL.Host != u.Host && !slices.Contains(redirects, req.URL.Host)) {
			return errors.New("installer redirected away")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("installer answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxScript+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxScript {
		return nil, errors.New("installer too large")
	}
	return b, nil
}

func (m *Manager) exec(ctx context.Context, script []byte, out *tail) error {
	cmd := exec.CommandContext(ctx, m.opt.Bash, "-s")
	cmd.Stdin = bytes.NewReader(script)
	cmd.Stdout, cmd.Stderr = out, out
	// The script starts its own children (curl, tar); stopping it must stop them too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

func stamp() string { return time.Now().UTC().Format(time.RFC3339) }

// tail keeps the last maxOutput bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > maxOutput {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-maxOutput:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
