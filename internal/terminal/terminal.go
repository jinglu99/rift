// Package terminal runs the owner's interactive shells for tasks (decision 0058); output lives only in memory.
package terminal

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

var (
	ErrTooMany = errors.New("这台设备上开着的终端太多了，先关掉几个")
	ErrClosed  = errors.New("终端已经关闭")
)

// Options configures a Manager; zero values pick the decision 0058 defaults.
type Options struct {
	// Shell and ShellArgs override the login shell, mainly for tests.
	Shell     string
	ShellArgs []string
	// Env is the base environment; nil means os.Environ().
	Env      []string
	MaxTotal int
	Idle     time.Duration
	Buffer   int
	// Grace is how long a hung-up shell gets before SIGKILL.
	Grace time.Duration
	// Start launches the shell on a new pseudo-terminal; tests count spawns through it.
	Start func(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error)
	Logf  func(format string, args ...any)
}

type Manager struct {
	opt Options
	mu  sync.Mutex
	m   map[string]*session
}

func New(opt Options) *Manager {
	if opt.MaxTotal == 0 {
		opt.MaxTotal = 8
	}
	if opt.Idle == 0 {
		opt.Idle = 30 * time.Minute
	}
	if opt.Buffer == 0 {
		opt.Buffer = 256 << 10
	}
	if opt.Grace == 0 {
		opt.Grace = 2 * time.Second
	}
	if opt.Start == nil {
		opt.Start = func(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error) {
			return pty.StartWithAttrs(cmd, size, &syscall.SysProcAttr{Setsid: true, Setctty: true})
		}
	}
	if opt.Logf == nil {
		opt.Logf = log.Printf
	}
	if opt.Shell == "" {
		opt.Shell, opt.ShellArgs = loginShell(), []string{"-l"}
	}
	return &Manager{opt: opt, m: map[string]*session{}}
}

// Hello is what an attaching client learns first: which shell it is on and where the replay starts.
type Hello struct {
	SessionID string
	Offset    int64
	Restarted bool
	Truncated bool
}

// Attach joins the task's terminal, starting one in dir if none is running.
// since and known are the client's last offset and session; replay holds the output after since.
func (m *Manager) Attach(taskID, dir string, cols, rows uint16, known string, since int64) (*Attachment, Hello, []byte, error) {
	return m.attach(taskID, append([]string{m.opt.Shell}, m.opt.ShellArgs...), nil, nil, dir, cols, rows, known, since)
}

// AttachCommand is Attach for a terminal that runs argv, with env added, instead of a shell; key names it the way a task ID does.
func (m *Manager) AttachCommand(key string, argv, env []string, dir string, cols, rows uint16, known string, since int64) (*Attachment, Hello, []byte, error) {
	return m.attach(key, argv, nil, env, dir, cols, rows, known, since)
}

// AttachCommandWithBaseEnv is AttachCommand using baseEnv (when non-nil) instead of the manager's default environment.
func (m *Manager) AttachCommandWithBaseEnv(key string, argv, baseEnv, env []string, dir string, cols, rows uint16, known string, since int64) (*Attachment, Hello, []byte, error) {
	return m.attach(key, argv, baseEnv, env, dir, cols, rows, known, since)
}

func (m *Manager) attach(taskID string, argv, baseEnv, env []string, dir string, cols, rows uint16, known string, since int64) (*Attachment, Hello, []byte, error) {
	for range 2 {
		m.mu.Lock()
		s, existing := m.m[taskID]
		if !existing {
			if len(m.m) >= m.opt.MaxTotal {
				m.mu.Unlock()
				return nil, Hello{}, nil, ErrTooMany
			}
			var err error
			if s, err = m.start(taskID, argv, baseEnv, env, dir, cols, rows); err != nil {
				m.mu.Unlock()
				return nil, Hello{}, nil, err
			}
			m.m[taskID] = s
		}
		m.mu.Unlock()
		a, hello, replay, err := s.attach(known, since)
		if errors.Is(err, ErrClosed) && existing {
			// It is on its way out; start a fresh one.
			m.remove(s)
			continue
		}
		if err == nil {
			_ = a.Resize(cols, rows)
		}
		return a, hello, replay, err
	}
	return nil, Hello{}, nil, ErrClosed
}

// Running is how many terminals have a program running, whether or not a window shows them.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.m)
}

// Open is whether the task has a terminal with a program running in it.
func (m *Manager) Open(taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[taskID] != nil
}

// CloseTask ends the task's terminal, if any; it returns once the shell has been told to hang up.
func (m *Manager) CloseTask(taskID string) {
	m.mu.Lock()
	s := m.m[taskID]
	m.mu.Unlock()
	if s != nil {
		s.close()
	}
}

// Close ends every terminal and waits for the shells to exit.
func (m *Manager) Close() {
	m.mu.Lock()
	list := make([]*session, 0, len(m.m))
	for _, s := range m.m {
		list = append(list, s)
	}
	m.mu.Unlock()
	for _, s := range list {
		s.close()
	}
	for _, s := range list {
		<-s.exited
	}
}

func (m *Manager) start(taskID string, argv, baseEnv, env []string, dir string, cols, rows uint16) (*session, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	base := m.opt.Env
	if baseEnv != nil {
		base = baseEnv
	}
	cmd.Env = append(shellEnv(base), env...)
	if cols == 0 || rows == 0 {
		cols, rows = 80, 24
	}
	f, err := m.opt.Start(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, fmt.Errorf("终端没能启动：%w", err)
	}
	s := &session{
		m: m, id: "term_" + randHex(8), task: taskID, cmd: cmd, pty: f,
		max: m.opt.Buffer, exited: make(chan struct{}), readDone: make(chan struct{}),
	}
	m.opt.Logf("terminal: task=%s opened", taskID)
	go s.read()
	go s.wait()
	return s, nil
}

func (m *Manager) remove(s *session) {
	m.mu.Lock()
	if m.m[s.task] == s {
		delete(m.m, s.task)
	}
	m.mu.Unlock()
}

type session struct {
	m    *Manager
	id   string
	task string
	cmd  *exec.Cmd
	pty  *os.File

	mu       sync.Mutex
	buf      []byte
	start    int64 // offset of buf[0]
	max      int
	client   *Attachment
	idle     *time.Timer
	closing  bool
	code     int
	exited   chan struct{}
	readDone chan struct{}
}

func (s *session) read() {
	defer close(s.readDone)
	b := make([]byte, 32<<10)
	for {
		n, err := s.pty.Read(b)
		if n > 0 {
			chunk := append([]byte(nil), b[:n]...)
			s.mu.Lock()
			s.buf = append(s.buf, chunk...)
			if over := len(s.buf) - s.max; over > 0 {
				s.buf = append([]byte(nil), s.buf[over:]...)
				s.start += int64(over)
			}
			if c := s.client; c != nil {
				select {
				case c.out <- chunk:
				default:
					// Too slow to keep up: drop it; it reconnects and replays from its offset.
					s.detachLocked(c)
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *session) wait() {
	err := s.cmd.Wait()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	// Give the reader a moment for the shell's last words; a background job may hold the terminal open forever.
	select {
	case <-s.readDone:
	case <-time.After(300 * time.Millisecond):
	}
	_ = s.pty.Close()
	s.m.remove(s)
	s.mu.Lock()
	s.code = code
	if s.idle != nil {
		s.idle.Stop()
	}
	if c := s.client; c != nil {
		c.exitCode, c.exited = code, true
		s.detachLocked(c)
	}
	s.mu.Unlock()
	s.m.opt.Logf("terminal: task=%s closed exit=%d", s.task, code)
	close(s.exited)
}

func (s *session) attach(known string, since int64) (*Attachment, Hello, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.exited:
		return nil, Hello{}, nil, ErrClosed
	default:
	}
	if s.closing {
		return nil, Hello{}, nil, ErrClosed
	}
	if old := s.client; old != nil {
		old.replaced = true
		s.detachLocked(old)
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	h := Hello{SessionID: s.id, Offset: s.start}
	if known != "" && known != s.id {
		h.Restarted = true
		since = 0
	}
	end := s.start + int64(len(s.buf))
	if known == s.id && since >= s.start && since <= end {
		h.Offset = since
	} else {
		h.Truncated = s.start > 0
	}
	replay := append([]byte(nil), s.buf[h.Offset-s.start:]...)
	a := &Attachment{s: s, out: make(chan []byte, 256), done: make(chan struct{})}
	s.client = a
	return a, h, replay, nil
}

func (s *session) detachLocked(a *Attachment) {
	if s.client != a {
		return
	}
	s.client = nil
	close(a.done)
	select {
	case <-s.exited:
		return
	default:
	}
	if !s.closing && s.idle == nil {
		s.idle = time.AfterFunc(s.m.opt.Idle, func() {
			s.m.opt.Logf("terminal: task=%s idle, closing", s.task)
			s.close()
		})
	}
}

// close hangs up the shell and every job in its session like closing a terminal window; shells do not
// reliably pass SIGHUP on (bash on Linux exits without it). Processes that left with setsid are not chased.
func (s *session) close() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.closing = true
	if s.idle != nil {
		s.idle.Stop()
	}
	s.mu.Unlock()
	if p := s.cmd.Process; p != nil {
		groups, err := sessionGroups(p.Pid)
		if err != nil {
			s.m.opt.Logf("terminal: task=%s hang up jobs: %v", s.task, err)
		}
		_ = p.Signal(syscall.SIGHUP)
		for _, g := range groups {
			if g != p.Pid {
				_ = syscall.Kill(-g, syscall.SIGHUP)
			}
		}
	}
	_ = s.pty.Close()
	go func() {
		select {
		case <-s.exited:
		case <-time.After(s.m.opt.Grace):
			if p := s.cmd.Process; p != nil {
				_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
				_ = p.Kill()
			}
		}
	}()
}

// Attachment is one client's view of a terminal; at most one is live per terminal.
type Attachment struct {
	s        *session
	out      chan []byte
	done     chan struct{}
	replaced bool
	exited   bool
	exitCode int
}

// Out delivers output after the replay; Done closes when this client is detached for any reason.
func (a *Attachment) Out() <-chan []byte    { return a.out }
func (a *Attachment) Done() <-chan struct{} { return a.done }

// Ended reports why Done closed: replaced by another client, or the shell exited with code.
func (a *Attachment) Ended() (replaced, exited bool, code int) {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	return a.replaced, a.exited, a.exitCode
}

func (a *Attachment) Write(p []byte) error {
	if !a.live() {
		return ErrClosed
	}
	_, err := a.s.pty.Write(p)
	return err
}

func (a *Attachment) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 || cols > 1000 || rows > 1000 {
		return nil
	}
	if !a.live() {
		return ErrClosed
	}
	return pty.Setsize(a.s.pty, &pty.Winsize{Cols: cols, Rows: rows})
}

// Close ends the terminal itself, not just this client.
func (a *Attachment) Close() { a.s.close() }

// Detach leaves the terminal running for a later attach.
func (a *Attachment) Detach() {
	a.s.mu.Lock()
	a.s.detachLocked(a)
	a.s.mu.Unlock()
}

func (a *Attachment) live() bool {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	return a.s.client == a && !a.s.closing
}

// shellEnv drops Rift's own variables and sets what xterm.js understands.
func shellEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	out := make([]string, 0, len(base)+3)
	hasLang := false
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(k, "RIFT_"), k == "TERM", k == "COLORTERM":
			continue
		case k == "LANG", k == "LC_ALL", k == "LC_CTYPE":
			hasLang = true
		}
		out = append(out, kv)
	}
	out = append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
	if !hasLang {
		// A launchd service has no locale; without one zsh garbles non-ASCII input.
		out = append(out, "LANG=en_US.UTF-8")
	}
	return out
}

func loginShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	if runtime.GOOS == "linux" {
		if sh := passwdShell(); sh != "" {
			return sh
		}
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

func passwdShell() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ":")
		if len(parts) == 7 && parts[2] == u.Uid {
			return parts[6]
		}
	}
	return ""
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
