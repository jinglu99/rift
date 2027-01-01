package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

var (
	ErrInitRunning   = errors.New("初始化脚本正在运行，请等它结束")
	ErrInitPending   = errors.New("初始化脚本还没有成功，请先重新运行初始化脚本")
	ErrInitDelivered = errors.New("这个任务已经开始了，不用再运行初始化脚本")
)

const initScriptTimeout = 10 * time.Minute

// Projects lists the allowlisted directories with their settings, the repository each is in and when it last got a new
// task.
func (m *Manager) Projects(ctx context.Context) ([]protocol.Project, error) {
	list := m.opt.Workdirs.Projects()
	all, err := m.opt.Store.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	last := map[string]string{}
	owner := map[string]string{}
	for _, t := range all {
		if t.Chat {
			continue
		}
		path, seen := owner[t.Workdir]
		if !seen {
			p, _ := m.opt.Workdirs.ProjectFor(t.Workdir)
			path, owner[t.Workdir] = p.Path, p.Path
		}
		if path != "" && t.CreatedAt > last[path] {
			last[path] = t.CreatedAt
		}
	}
	for i := range list {
		list[i].LastUsedAt = last[list[i].Path]
	}
	m.addRepos(list)
	return list, nil
}

func (m *Manager) UpdateProject(ctx context.Context, req protocol.UpdateProjectRequest) (protocol.Project, error) {
	if b := req.DefaultBranch; b != nil {
		clean, err := cleanDefaultBranch(*b)
		if err != nil {
			return protocol.Project{}, err
		}
		req.DefaultBranch = &clean
	}
	m.FollowProjects()
	if now, ok := m.projectAt(req.Path); ok && req.NameWas != nil && *req.NameWas == req.Name {
		req.Name = ""
		if !now.DefaultName {
			req.Name = now.Name
		}
	}
	p, err := m.opt.Workdirs.UpdateProjectSettings(req)
	var ne *workdirs.NameError
	if errors.As(err, &ne) {
		return protocol.Project{}, &UserError{ne.Msg}
	}
	var ae *workdirs.AgentEnvError
	if errors.As(err, &ae) {
		return protocol.Project{}, &UserError{ae.Msg}
	}
	var ge *workdirs.GroupError
	if errors.As(err, &ge) {
		return protocol.Project{}, &UserError{ge.Msg}
	}
	if err != nil {
		return protocol.Project{}, err
	}
	m.FollowProjects()
	m.broadcast(Notice{Projects: true})
	if req.AgentStartupEnv != nil {
		m.clearCommandCache(p.Path)
	}
	all, err := m.Projects(ctx)
	if err != nil {
		return protocol.Project{}, err
	}
	for _, q := range all {
		if q.Path == p.Path {
			return q, nil
		}
	}
	return p, nil
}

// DeviceAgentEnv returns this device's default startup environment scripts per agent.
func (m *Manager) DeviceAgentEnv() protocol.DeviceAgentEnv {
	return m.opt.Workdirs.DeviceAgentEnv()
}

// SetDeviceAgentEnv replaces this device's default startup environment scripts per agent and clears command cache.
func (m *Manager) SetDeviceAgentEnv(_ context.Context, req protocol.DeviceAgentEnv) (protocol.DeviceAgentEnv, error) {
	got, err := m.opt.Workdirs.SetDeviceAgentEnv(req.Agents)
	var ae *workdirs.AgentEnvError
	if errors.As(err, &ae) {
		return protocol.DeviceAgentEnv{}, &UserError{ae.Msg}
	}
	if err != nil {
		return protocol.DeviceAgentEnv{}, err
	}
	m.clearCommandCache("")
	return got, nil
}

// TestAgentEnv tests an unsaved device or project startup environment script and returns sanitized variable names only.
func (m *Manager) TestAgentEnv(ctx context.Context, req protocol.TestAgentEnvRequest) (protocol.TestAgentEnvResponse, error) {
	if !req.Agent.Valid() {
		return protocol.TestAgentEnvResponse{}, &UserError{"不支持的 Agent：" + string(req.Agent)}
	}
	switch req.Scope {
	case protocol.AgentEnvScopeDevice:
		dir, _ := os.UserHomeDir()
		if dir == "" {
			dir = os.TempDir()
		}
		return agent.TestEnv(ctx, agent.EnvInitRequest{
			Agent:        req.Agent,
			Dir:          dir,
			DeviceScript: req.Script,
			Timeout:      m.opt.EnvInitTimeout,
			BaseEnv:      m.plainEnv(),
		}), nil
	case protocol.AgentEnvScopeProject:
		if strings.TrimSpace(req.ProjectPath) == "" {
			return protocol.TestAgentEnvResponse{}, &UserError{"缺少项目路径"}
		}
		proj, ok := m.opt.Workdirs.ProjectFor(req.ProjectPath)
		if !ok {
			return protocol.TestAgentEnvResponse{}, workdirs.ErrNotProject
		}
		devScript := ""
		if !req.NoInherit {
			devScript = m.opt.Workdirs.DeviceAgentEnv().Agents[req.Agent]
		}
		return agent.TestEnv(ctx, agent.EnvInitRequest{
			Agent:         req.Agent,
			Dir:           proj.Path,
			ProjectPath:   proj.Path,
			DeviceScript:  devScript,
			ProjectScript: req.Script,
			Timeout:       m.opt.EnvInitTimeout,
			BaseEnv:       m.plainEnv(),
		}), nil
	default:
		return protocol.TestAgentEnvResponse{}, &UserError{"scope 只能是 device 或 project"}
	}
}

// PrepareDeviceAgentEnv runs only this device's default startup environment script for kind (used by agent login & remote host).
func (m *Manager) PrepareDeviceAgentEnv(ctx context.Context, kind protocol.AgentKind, dir string) ([]string, error) {
	devScript := m.opt.Workdirs.DeviceAgentEnv().Agents[kind]
	return agent.PrepareEnv(ctx, agent.EnvInitRequest{
		Agent:        kind,
		Dir:          dir,
		DeviceScript: devScript,
		Timeout:      m.opt.EnvInitTimeout,
	})
}

// prepareAgentEnv runs the startup scripts on base, or on this process's environment when that is nil, and is base itself
// when there are none.
func (m *Manager) prepareAgentEnv(ctx context.Context, kind protocol.AgentKind, workdir, projectLookupDir string, base []string) ([]string, error) {
	devScript, projScript, projPath, _ := m.opt.Workdirs.EffectiveAgentEnv(projectLookupDir, kind)
	env, err := agent.PrepareEnv(ctx, agent.EnvInitRequest{
		Agent:         kind,
		Dir:           workdir,
		ProjectPath:   projPath,
		DeviceScript:  devScript,
		ProjectScript: projScript,
		Timeout:       m.opt.EnvInitTimeout,
		BaseEnv:       base,
	})
	if env == nil && err == nil {
		return base, nil
	}
	return env, err
}

func (m *Manager) clearCommandCache(projectPath string) {
	m.cmdMu.Lock()
	defer m.cmdMu.Unlock()
	if projectPath == "" {
		clear(m.cmdCache)
		return
	}
	for k := range m.cmdCache {
		_, rest, ok := strings.Cut(k, "\x00")
		if !ok {
			delete(m.cmdCache, k)
			continue
		}
		dir, _, _ := strings.Cut(rest, "\x00")
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			realDir = dir
		}
		if dir == projectPath || strings.HasPrefix(dir, projectPath+string(os.PathSeparator)) ||
			realDir == projectPath || strings.HasPrefix(realDir, projectPath+string(os.PathSeparator)) {
			delete(m.cmdCache, k)
		}
	}
}

// initScript returns the script a new task in workdir runs first, and the project it belongs to.
func (m *Manager) initScript(workdir string) (protocol.Project, string) {
	p, ok := m.opt.Workdirs.ProjectFor(workdir)
	if !ok || strings.TrimSpace(p.InitScript) == "" {
		return p, ""
	}
	return p, p.InitScript
}

// taskInitScript is the init script t runs before its first message: a worktree runs its project's, in the worktree.
func (m *Manager) taskInitScript(t protocol.Task) (protocol.Project, string) {
	if m.noScriptIn(t) {
		return protocol.Project{}, ""
	}
	if t.WorktreeOf == "" {
		return m.initScript(t.Workdir)
	}
	p, script := m.initScript(t.WorktreeOf)
	p.Path = t.Workdir
	return p, script
}

// restoreInit finds out, once per task loaded from the store, whether its first message is still
// waiting for an init script: there is an init_script_start and no user_message, counting only what
// came after a fork's copied history. A fork in a worktree with neither still runs it first. Caller holds t.mu.
func (m *Manager) restoreInit(ctx context.Context, t *task) error {
	if !t.checkInit {
		return nil
	}
	evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	if err != nil {
		return err
	}
	t.checkInit = false
	forked := -1
	for i, ev := range evs {
		if ev.Type == protocol.EventForked {
			forked = i
		}
	}
	evs = evs[forked+1:]
	sawInit := false
	prompt := ""
	var atts []protocol.AttachmentRef
	for _, ev := range evs {
		switch ev.Type {
		case protocol.EventUserMessage:
			return nil
		case protocol.EventInitScriptStart:
			sawInit = true
			prompt = ev.Text
			atts = ev.Attachments
		}
	}
	if sawInit {
		t.firstPending, t.firstPrompt, t.firstAttachments, t.started = true, prompt, atts, false
	} else if forked >= 0 && t.t.WorktreeOf != "" {
		// Only a fork that got its own worktree runs the script; one that stayed in its source's did not.
		if src, err := m.opt.Store.Task(ctx, t.t.ForkedFromTaskID); err == nil {
			t.forkInit = src.Workdir != t.t.Workdir
		} else {
			// Deleting the source wrote down which kind this one is.
			t.forkInit, _ = m.opt.Store.ForkInit(ctx, t.t.ID)
		}
	} else if forked < 0 && !t.t.Chat && !t.t.Role.Bossy() {
		// It was made while another task was changing its folder, and has not begun yet.
		t.forkInit = true
	}
	return nil
}

// initBlocked refuses messages that would reach the agent before the first one. Caller holds t.mu.
func initBlocked(t *task) error {
	if t.scriptCancel != nil {
		return ErrInitRunning
	}
	if t.firstPending {
		return ErrInitPending
	}
	return nil
}

// RetryInitScript runs the project's current init script again for a task whose first message never reached the agent.
func (m *Manager) RetryInitScript(ctx context.Context, id string) error {
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	if chatArchived(t) {
		return ErrChatArchived
	}
	if t.scriptCancel != nil {
		return ErrInitRunning
	}
	if err := m.restoreInit(ctx, t); err != nil {
		return err
	}
	if !t.firstPending || t.sess != nil {
		return ErrInitDelivered
	}
	// Rerunning is the user carrying on, so a queue held by the failed run goes again once the first turn ends.
	if t.paused {
		t.paused = false
		if err := m.emitQueue(ctx, t); err != nil {
			return err
		}
	}
	if err := m.unstop(ctx, t); err != nil {
		return err
	}
	return m.beginFirst(ctx, t)
}

// beginFirst has t start on the message it was made with, after the project's init script as it is now. Caller holds
// t.mu; t.firstPending is set.
func (m *Manager) beginFirst(ctx context.Context, t *task) error {
	defer m.notBegunIn(t)
	if err := m.occupy(ctx, t); err != nil {
		return m.notNow(t, err)
	}
	proj, script := m.taskInitScript(t.t)
	if script == "" {
		return m.deliverFirst(ctx, t)
	}
	return m.startInit(ctx, t, proj, script)
}

// startInit logs the start of a run and launches the script. Caller holds t.mu; t.firstPending is set.
func (m *Manager) startInit(ctx context.Context, t *task, proj protocol.Project, script string) error {
	// The script changes the folder as well.
	defer m.notBegunIn(t)
	if err := m.occupy(ctx, t); err != nil {
		return err
	}
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventInitScriptStart, Text: t.firstPrompt, Attachments: t.firstAttachments}); err != nil {
		return err
	}
	if err := m.setStatus(ctx, t, protocol.TaskRunning, ""); err != nil {
		return err
	}
	rctx, cancel := context.WithTimeout(context.Background(), m.opt.InitScriptTimeout)
	t.scriptCancel = cancel
	if m.closing.Load() {
		// See attach.
		cancel()
	}
	m.pumps.Go(func() { m.runInit(rctx, cancel, t, proj, script) })
	return nil
}

// runInit runs the script in its own process group so a timeout or interrupt also kills what it started.
func (m *Manager) runInit(ctx context.Context, cancel context.CancelFunc, t *task, proj protocol.Project, script string) {
	defer cancel()
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell, "-lc", script)
	cmd.Dir = proj.Path
	cmd.Env = append(os.Environ(), "RIFT_PROJECT_PATH="+proj.Path, "RIFT_TASK_ID="+t.t.ID)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	outcome := "初始化脚本没能启动"
	stopped := ""
	pr, pw, err := os.Pipe()
	if err == nil {
		cmd.Stdout, cmd.Stderr = pw, pw
		err = cmd.Start()
		pw.Close()
	}
	if err == nil {
		read := make(chan struct{})
		go func() {
			defer close(read)
			buf := make([]byte, 4096)
			for {
				n, err := pr.Read(buf)
				if n > 0 {
					t.mu.Lock()
					if err := m.emit(context.Background(), t, protocol.Event{Type: protocol.EventInitScriptOutput, Text: string(buf[:n])}); err != nil {
						log.Printf("task %s: %v", t.t.ID, err)
					}
					t.mu.Unlock()
				}
				if err != nil {
					return
				}
			}
		}()
		waited := make(chan error, 1)
		go func() { waited <- cmd.Wait() }()
		var werr error
		select {
		case werr = <-waited:
		case <-ctx.Done():
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			werr = <-waited
			stopped = "初始化脚本超时"
			if errors.Is(ctx.Err(), context.Canceled) {
				stopped = "初始化脚本被中断"
			}
		}
		// A background child may keep the pipe open after the script exits; stop reading after a moment.
		select {
		case <-read:
		case <-time.After(2 * time.Second):
			pr.Close()
			<-read
		}
		var ee *exec.ExitError
		switch {
		case stopped != "":
			outcome = stopped
		case werr == nil:
			outcome = ""
		case errors.As(werr, &ee) && ee.ExitCode() >= 0:
			outcome = fmt.Sprintf("初始化脚本失败（退出码 %d）", ee.ExitCode())
		default:
			outcome = "初始化脚本异常退出"
		}
	}
	if pr != nil {
		pr.Close()
	}

	bg := context.Background()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scriptCancel = nil
	// The script may have ended just before it was told to: the stop counts all the same.
	interrupted := errors.Is(ctx.Err(), context.Canceled)
	if interrupted {
		outcome = "初始化脚本被中断"
	}
	if err := m.finishInit(bg, t, outcome, interrupted); err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
}

// finishInit records how the script ended and, on success, hands the first message to the agent. Caller holds t.mu.
func (m *Manager) finishInit(ctx context.Context, t *task, failure string, interrupted bool) error {
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventInitScriptDone, IsError: failure != "", Text: failure}); err != nil {
		return err
	}
	switch {
	case interrupted && m.closing.Load() && t.stop == nil:
		return m.cutOff(ctx, t, &protocol.CutOff{Cause: protocol.CutRestart, Break: m.left})
	case interrupted:
		why := t.interruptWhy
		t.interruptWhy = ""
		return errors.Join(m.setStatus(ctx, t, protocol.TaskInterrupted, why), m.stopped(ctx, t))
	case failure != "":
		if err := m.pauseQueue(ctx, t); err != nil {
			return err
		}
		return m.setStatus(ctx, t, protocol.TaskError, failure)
	}
	m.wasSetUp(t.t)
	return m.deliverFirst(ctx, t)
}

// deliverFirst starts the agent and sends the first message. Caller holds t.mu.
func (m *Manager) deliverFirst(ctx context.Context, t *task) error {
	sess, release, err := m.start(ctx, t, false)
	if err != nil {
		msg := notStarted(t, err)
		if errors.Is(err, agent.ErrNotImplemented) {
			msg = "这个 Agent 还不能用来创建任务"
		}
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventError, Text: msg})
		return m.setStatus(ctx, t, protocol.TaskError, msg)
	}
	m.attach(t, sess, release)
	prompt, atts, from := t.firstPrompt, t.firstAttachments, t.firstFrom
	t.firstPending, t.firstPrompt, t.firstAttachments, t.firstFrom = false, "", nil, nil
	return m.send(ctx, t, prompt, atts, from...)
}
