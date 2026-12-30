package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// turnEnds are the seqs of the task's main-thread turn_done events, oldest first.
func (e *env) turnEnds(t *testing.T, id string) []int64 {
	t.Helper()
	var out []int64
	for _, ev := range find(e.events(t, id), protocol.EventTurnDone) {
		if ev.ParentToolUseID == "" {
			out = append(out, ev.Seq)
		}
	}
	return out
}

func (e *env) fork(t *testing.T, id string, at int64) protocol.Task {
	t.Helper()
	msgN++
	f, err := e.m.Fork(context.Background(), Creator{}, id, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: fmt.Sprint("f", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// ask sends text and returns the agent's reply once the turn is over.
func (e *env) ask(t *testing.T, id, text string) string {
	t.Helper()
	e.send(t, id, text)
	e.wait(t, id, protocol.TaskIdle)
	return lastText(e.events(t, id))
}

func (e *env) threeTurns(t *testing.T) protocol.Task {
	t.Helper()
	task := e.create(t, protocol.PermissionAuto, "一")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.ask(t, task.ID, "二")
	e.ask(t, task.ID, "三")
	return task
}

func TestForkCopiesHistoryAndResumesAtTheTurn(t *testing.T) {
	e := setup(t)
	src := e.threeTurns(t)
	if _, err := e.m.SetPlanMode(context.Background(), src.ID, true); err != nil {
		t.Fatal(err)
	}
	ends := e.turnEnds(t, src.ID)
	if len(ends) != 3 {
		t.Fatalf("turn ends %v", ends)
	}
	f := e.fork(t, src.ID, ends[1])
	if f.Status != protocol.TaskIdle || f.Title != "一（分叉）" || f.ForkedFromTaskID != src.ID || f.ForkedFromSeq != ends[1] ||
		f.Workdir != src.Workdir || f.PermissionMode != protocol.PermissionAuto || f.PlanMode || f.AgentSessionID == src.AgentSessionID {
		t.Fatalf("fork = %+v", f)
	}
	srcEvents, forkEvents := e.events(t, src.ID), e.events(t, f.ID)
	if len(forkEvents) == 0 || forkEvents[len(forkEvents)-1].Type != protocol.EventForked || forkEvents[len(forkEvents)-1].Text != "一" || forkEvents[len(forkEvents)-1].ForkedTurns != 2 {
		t.Fatalf("fork events end with %+v", forkEvents[len(forkEvents)-1])
	}
	for i, ev := range forkEvents[:len(forkEvents)-1] {
		if ev.Seq != srcEvents[i].Seq || ev.Type != srcEvents[i].Type || ev.Text != srcEvents[i].Text || ev.Seq > ends[1] {
			t.Fatalf("event %d = %+v, source %+v", i, ev, srcEvents[i])
		}
	}
	if got, _ := e.m.Task(context.Background(), f.ID); got.LastSeq != ends[1]+1 {
		t.Fatalf("last seq %d", got.LastSeq)
	}

	// A fork of a fork that has not run yet starts from the conversation the turn happened in.
	ff := e.fork(t, f.ID, ends[0])
	if got := e.ask(t, ff.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork of a fork remembers %q", got)
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一 | 二" {
		t.Fatalf("fork remembers %q", got)
	}
	// From the second message on it is an ordinary task resuming its own conversation.
	e.m.Close()
	e.m = e.newManager(t)
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一 | 二 | [[history]]" {
		t.Fatalf("fork after restart remembers %q", got)
	}
	if got := e.ask(t, src.ID, "[[history]]"); got != "历史：一 | 二 | 三" {
		t.Fatalf("source remembers %q", got)
	}
}

func TestForkWhileTheSourceRuns(t *testing.T) {
	e := setup(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	e.send(t, src.ID, "[[slow 3000]]")
	e.wait(t, src.ID, protocol.TaskRunning)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork remembers %q", got)
	}
}

func TestForkRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	end := e.turnEnds(t, src.ID)[0]
	user := find(e.events(t, src.ID), protocol.EventUserMessage)[0].Seq
	// A turn that ended before forking existed has no message to resume at.
	old, err := e.st.AppendEvent(ctx, protocol.Event{TaskID: src.ID, Type: protocol.EventTurnDone})
	if err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	for _, tc := range []struct {
		name string
		by   Creator
		id   string
		req  protocol.ForkTaskRequest
		ok   func(error) bool
	}{
		{"no client id", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end}, func(err error) bool { return errors.As(err, &ue) }},
		{"unknown task", Creator{}, "t_missing", protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r1"}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"another user's task", Creator{UserID: "u_amy", Name: "Amy"}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r2"},
			func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"not a turn end", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: user, ClientMsgID: "r3"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "一轮回答结束") }},
		{"no such seq", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: 999, ClientMsgID: "r4"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "一轮回答结束") }},
		{"turn before forking existed", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: old.Seq, ClientMsgID: "r5"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "早于分叉功能") }},
	} {
		if _, err := e.m.Fork(ctx, tc.by, tc.id, tc.req); !tc.ok(err) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	e.fork(t, src.ID, end)
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: fmt.Sprint("f", msgN)}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("same client id twice = %v", err)
	}
	// A refused fork leaves its client id free for another try.
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r3"}); err != nil {
		t.Fatalf("retry with a refused id = %v", err)
	}

	agy := &specAdapter{kind: protocol.AgentAntigravity}
	a := setup(t, agy)
	at, err := a.m.Create(ctx, protocol.CreateTaskRequest{Workdir: a.workdir, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "agy-fork"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.m.Fork(ctx, Creator{}, at.ID, protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "agy-f"}); !errors.Is(err, ErrForkUnsupported) {
		t.Fatalf("agy = %v", err)
	}
	remote, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_remote", Workdir: e.workdir, Agent: protocol.AgentClaudeCode, AgentDeviceID: "dev_other",
		Status: protocol.TaskIdle, PermissionMode: protocol.PermissionAsk, Title: "远端"})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.Fork(ctx, Creator{}, remote.ID, protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "remote-f"}); !errors.Is(err, ErrForkUnsupported) {
		t.Fatalf("remote agent = %v", err)
	}
}

// A fork whose agent cannot start keeps waiting to start from the fork point.
func TestForkFirstStartFailureKeepsTheForkPoint(t *testing.T) {
	e := setup(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	conv := filepath.Join(os.Getenv("HOME"), ".fakeclaude", src.AgentSessionID)
	saved, err := os.ReadFile(conv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(conv); err != nil {
		t.Fatal(err)
	}
	e.send(t, f.ID, "二")
	e.wait(t, f.ID, protocol.TaskError)
	if err := os.WriteFile(conv, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	e.ask(t, f.ID, "三")
	if got := e.ask(t, f.ID, "[[history]]"); !strings.HasPrefix(got, "历史：一 | ") || strings.Count(got, "二") != 1 || !strings.HasSuffix(got, "三") {
		t.Fatalf("retry remembers %q", got)
	}
}

func TestForkCopiesAttachments(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	staged, err := e.m.UploadStaging(ctx, Creator{}, "note.txt", "text/plain", strings.NewReader("附件内容"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "看附件", ClientMsgID: "att-src", AttachmentIDs: []string{staged.ID}})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	msg := find(e.events(t, f.ID), protocol.EventUserMessage)[0]
	if len(msg.Attachments) != 1 || msg.Attachments[0].ID == staged.ID {
		t.Fatalf("fork message attachments %+v", msg.Attachments)
	}
	read := func(task, id string) string {
		_, rc, err := e.m.OpenAttachment(ctx, task, id)
		if err != nil {
			t.Fatalf("open %s/%s: %v", task, id, err)
		}
		defer rc.Close()
		b, _ := io.ReadAll(rc)
		return string(b)
	}
	if read(f.ID, msg.Attachments[0].ID) != "附件内容" || read(src.ID, staged.ID) != "附件内容" {
		t.Fatal("attachment content differs")
	}
	if _, _, err := e.m.OpenAttachment(ctx, f.ID, staged.ID); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("fork opens the source's attachment: %v", err)
	}
}

// A shared user forks their own task in the shared directory, and loses that once the share is withdrawn.
func TestSharedUserForks(t *testing.T) {
	e, share, granted := sharedEnv(t)
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	src, err := e.createAs(amy, share, protocol.PermissionAsk, "一")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, src.ID, protocol.TaskIdle)
	end := e.turnEnds(t, src.ID)[0]
	f, err := e.m.Fork(ctx, amy, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "amy-f1"})
	if err != nil {
		t.Fatal(err)
	}
	if f.CreatedBy != "u_amy" || f.CreatedByName != "Amy" || f.Workdir != share {
		t.Fatalf("fork = %+v", f)
	}
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "owner-f"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner forks amy's task: %v", err)
	}
	granted.Store(false)
	var ue *UserError
	if _, err := e.m.Fork(ctx, amy, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "amy-f2"}); !errors.As(err, &ue) {
		t.Fatalf("after the share is withdrawn: %v", err)
	}
}

// worktreeEnv makes the test project a git repository and gives the manager a worktree root.
func worktreeEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := setup(t)
	gitRepo(t, e.workdir)
	root := filepath.Join(filepath.Dir(e.workdir), "Rift", "worktrees")
	e.m.Close()
	e.opt.WorktreeRoot = root
	e.m = e.newManager(t)
	return e, root
}

func (e *env) forkInto(t *testing.T, id string, at int64, branch string, carry bool) (protocol.Task, error) {
	t.Helper()
	msgN++
	return e.m.Fork(context.Background(), Creator{}, id, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: fmt.Sprint("w", msgN),
		Worktree: &protocol.ForkWorktree{Branch: branch, CarryChanges: carry}})
}

func TestForkIntoWorktree(t *testing.T) {
	e, root := worktreeEnv(t)
	ctx := context.Background()
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	writeFile(t, filepath.Join(e.workdir, "draft.txt"), "草稿\n")

	opts, err := e.m.ForkOptions(ctx, Creator{}, src.ID)
	if err != nil || !opts.WorktreeOK || opts.WorktreeReason != "" || !opts.Dirty || !strings.HasPrefix(opts.DefaultBranch, "rift/") {
		t.Fatalf("options = %+v %v", opts, err)
	}
	if checkBranch(ctx, e.workdir, opts.DefaultBranch) != nil {
		t.Fatalf("default branch %q is not usable", opts.DefaultBranch)
	}
	f, err := e.forkInto(t, src.ID, e.turnEnds(t, src.ID)[0], "rift/try", true)
	if err != nil {
		t.Fatal(err)
	}
	dir := worktreeDir(root, e.workdir, "rift/try")
	if f.Workdir != dir || f.WorktreeOf != e.workdir || f.Branch != "rift/try" {
		t.Fatalf("fork = %+v", f)
	}
	if readFile(t, filepath.Join(dir, "draft.txt")) != "草稿\n" {
		t.Fatal("uncommitted changes did not come along")
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork remembers %q", got)
	}
	e.send(t, f.ID, "[[pwd]]")
	e.wait(t, f.ID, protocol.TaskIdle)
	e.wantCwd(t, f.ID, dir)
	if got, err := e.m.TerminalDir(ctx, f.ID); err != nil || got != dir {
		t.Fatalf("terminal dir %q %v", got, err)
	}
	ls, err := e.m.ListFiles(ctx, f.ID, "")
	if err != nil || !slices.ContainsFunc(ls.Entries, func(fe protocol.FileEntry) bool { return fe.Name == "draft.txt" }) {
		t.Fatalf("files = %+v %v", ls, err)
	}

	// A fork of the worktree task belongs to the same project, whether it stays or gets its own worktree.
	same := e.fork(t, f.ID, e.turnEnds(t, f.ID)[1])
	if same.Workdir != dir || same.WorktreeOf != e.workdir || same.Branch != "rift/try" {
		t.Fatalf("same-dir fork = %+v", same)
	}
	again, err := e.forkInto(t, f.ID, e.turnEnds(t, f.ID)[1], "rift/again", false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Workdir != worktreeDir(root, e.workdir, "rift/again") || again.WorktreeOf != e.workdir {
		t.Fatalf("worktree of a worktree = %+v", again)
	}

	// Taking the project off the whitelist takes its worktrees with it.
	if _, err := e.wd.Remove(e.workdir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.TerminalDir(ctx, f.ID); !errors.Is(err, ErrProjectGone) {
		t.Fatalf("terminal after removal: %v", err)
	}
	if _, err := e.m.ListFiles(ctx, f.ID, ""); err == nil {
		t.Fatal("files after removal")
	}
	e.m.Close()
	e.m = e.newManager(t)
	msgN++
	if _, err := e.m.Send(ctx, f.ID, protocol.SendMessageRequest{Text: "还在吗", ClientMsgID: fmt.Sprint("m", msgN)}); err == nil {
		t.Fatal("sent after the project was removed")
	}
}

// The project's init script runs in a new worktree before the fork's first message, also after a restart, and not for a fork in place.
func TestForkIntoWorktreeRunsTheInitScript(t *testing.T) {
	e, root := worktreeEnv(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	e.withScript(t, `pwd > ran`)
	at := e.turnEnds(t, src.ID)[0]
	f, err := e.forkInto(t, src.ID, at, "rift/a", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork remembers %q", got)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(f.Workdir, "ran"))); realPath(t, got) != realPath(t, f.Workdir) {
		t.Fatalf("script ran in %q", got)
	}
	if len(find(e.events(t, f.ID), protocol.EventInitScriptStart)) != 1 {
		t.Fatal("no init_script_start after the fork")
	}

	// g copies f's history, init script run and all, before its own fork point.
	g, err := e.forkInto(t, f.ID, e.turnEnds(t, f.ID)[1], "rift/b", false)
	if err != nil {
		t.Fatal(err)
	}
	same := e.fork(t, f.ID, e.turnEnds(t, f.ID)[1])
	e.m.Close()
	e.m = e.newManager(t)
	e.ask(t, g.ID, "继续")
	if readFile(t, filepath.Join(worktreeDir(root, e.workdir, "rift/b"), "ran")) == "<missing>" {
		t.Fatal("the script did not run after a restart")
	}
	if err := os.Remove(filepath.Join(f.Workdir, "ran")); err != nil {
		t.Fatal(err)
	}
	e.ask(t, same.ID, "继续")
	if readFile(t, filepath.Join(f.Workdir, "ran")) != "<missing>" {
		t.Fatal("a fork in place ran the script")
	}
}

func TestForkIntoWorktreeRefusals(t *testing.T) {
	e, root := worktreeEnv(t)
	ctx := context.Background()
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	at := e.turnEnds(t, src.ID)[0]
	if _, err := git(ctx, e.workdir, nil, "branch", "taken"); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	for _, tc := range []struct{ branch, want string }{{"taken", "已存在"}, {"-x", "不能以 -"}, {"a..b", "不合法"}} {
		if _, err := e.forkInto(t, src.ID, at, tc.branch, true); !errors.As(err, &ue) || !strings.Contains(ue.Msg, tc.want) {
			t.Errorf("%q: %v", tc.branch, err)
		}
	}
	// The same request twice makes one worktree.
	req := protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: "dup", Worktree: &protocol.ForkWorktree{Branch: "rift/dup"}}
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, req); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, req); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "已存在") {
		t.Fatalf("again: %v", err)
	}
	// A worktree made for a fork that then fails is removed with its branch.
	staged, err := e.m.UploadStaging(ctx, Creator{}, "note.txt", "text/plain", strings.NewReader("附件"))
	if err != nil {
		t.Fatal(err)
	}
	withAtt, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "看附件", ClientMsgID: "att", AttachmentIDs: []string{staged.ID}})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, withAtt.ID, protocol.TaskIdle)
	rec, err := e.st.Attachment(ctx, staged.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(e.workdir), "attachments", withAtt.ID, rec.DiskName)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.forkInto(t, withAtt.ID, e.turnEnds(t, withAtt.ID)[0], "rift/bad", false); err == nil {
		t.Fatal("forked without the attachment")
	}
	if entries, _ := os.ReadDir(filepath.Dir(worktreeDir(root, e.workdir, "x"))); len(entries) != 1 {
		t.Fatalf("worktrees: %v", entries)
	}
	if _, err := git(ctx, e.workdir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/rift/bad"); err == nil {
		t.Fatal("branch left")
	}

	sub := filepath.Join(e.workdir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	inSub, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: sub, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "一", ClientMsgID: "sub"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, inSub.ID, protocol.TaskIdle)
	if opts, err := e.m.ForkOptions(ctx, Creator{}, inSub.ID); err != nil || opts.WorktreeOK || !strings.Contains(opts.WorktreeReason, "根目录") {
		t.Fatalf("sub dir options = %+v %v", opts, err)
	}
	if _, err := e.forkInto(t, inSub.ID, e.turnEnds(t, inSub.ID)[0], "rift/sub", false); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "根目录") {
		t.Fatalf("sub dir fork: %v", err)
	}

	e.m.Close()
	e.opt.WorktreeRoot = ""
	e.m = e.newManager(t)
	if opts, _ := e.m.ForkOptions(ctx, Creator{}, src.ID); opts.WorktreeOK || opts.WorktreeReason != "这台设备不支持新建 worktree" {
		t.Fatalf("no root: %+v", opts)
	}
}

// A shared user may fork only in place, and never reaches the worktree folder even when a share covers it.
func TestSharedUserAndWorktrees(t *testing.T) {
	e, share, _ := sharedEnv(t)
	ctx := context.Background()
	gitRepo(t, share)
	root := filepath.Join(share, "worktrees")
	e.m.Close()
	e.opt.WorktreeRoot = root
	e.m = e.newManager(t)
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	src, err := e.createAs(amy, share, protocol.PermissionAsk, "一")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, src.ID, protocol.TaskIdle)
	if opts, err := e.m.ForkOptions(ctx, amy, src.ID); err != nil || opts.WorktreeOK || opts.WorktreeReason != ErrWorktreeOwnerOnly.Error() {
		t.Fatalf("options = %+v %v", opts, err)
	}
	_, err = e.m.Fork(ctx, amy, src.ID, protocol.ForkTaskRequest{AtSeq: e.turnEnds(t, src.ID)[0], ClientMsgID: "amy-w",
		Worktree: &protocol.ForkWorktree{Branch: "rift/amy"}})
	if !errors.Is(err, ErrWorktreeOwnerOnly) {
		t.Fatalf("fork = %v", err)
	}
	if e.m.allowed("u_amy", filepath.Join(root, "proj-abc123", "x"), "") || !e.m.allowed("u_amy", share, "") {
		t.Fatal("worktree folder inside a share")
	}
}
