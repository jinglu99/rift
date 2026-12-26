package tasks

import (
	"context"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// TodoTalk is what the user asked about something and heard, oldest first.
func (m *Manager) TodoTalk(ctx context.Context, id string) ([]protocol.TodoTalk, error) {
	if _, err := m.opt.Store.Todo(ctx, id); err != nil {
		return nil, err
	}
	return m.opt.Store.TodoTalks(ctx, id)
}

// AskTodo asks about something without having anything done. Who knows answers: the task that does it, else a copy of
// the one that added it, else a new conversation in its project that may only look.
func (m *Manager) AskTodo(ctx context.Context, id, text string) (protocol.TodoTalk, error) {
	var none protocol.TodoTalk
	q := strings.TrimSpace(text)
	switch {
	case q == "":
		return none, &UserError{"请写清楚要问什么"}
	case utf8.RuneCountInString(q) > maxAsk:
		return none, &UserError{fmt.Sprintf("问题太长，最多 %d 字", maxAsk)}
	}
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return none, err
	}
	before, err := m.opt.Store.TodoTalks(ctx, id)
	if err != nil {
		return none, err
	}
	if n := len(before); n > 0 && before[n-1].Answer == "" {
		return none, &UserError{"上一个问题还在回答，等它答完再问"}
	}
	talk := protocol.TodoTalk{Question: q}
	var answer func(context.Context) (string, error)
	free := func() {}
	for _, who := range []string{t.TaskID, addedBy(t)} {
		if who == "" {
			continue
		}
		ans, release, from, err := m.answerer(ctx, who, m.plainly(t, before, q))
		if err != nil {
			continue // gone, busy, or not able to look back
		}
		answer, free, talk.From = ans, release, &from
		break
	}
	if answer == nil {
		if answer, err = m.askNew(ctx, t, m.plainly(t, before, q)); err != nil {
			return none, err
		}
	}
	if talk, err = m.opt.Store.AddTalk(ctx, id, talk); err != nil {
		free()
		return none, err
	}
	m.pumps.Go(func() {
		defer free()
		ctx, cancel := context.WithTimeout(m.cloneCtx, m.opt.SideTimeout)
		defer cancel()
		said, err := answer(ctx)
		if m.closing.Load() {
			return
		}
		if talk.Answer = strings.TrimSpace(said); err != nil || talk.Answer == "" {
			log.Printf("answer about %s: %v", id, err)
			talk.Failed, talk.Answer = true, "没能回答，可以换个问法再问一次"
		}
		if err := m.opt.Store.SetTalk(context.Background(), talk); err != nil {
			log.Printf("keep an answer about %s: %v", id, err)
		}
		m.broadcast(Notice{Todos: true})
	})
	return talk, nil
}

func addedBy(t protocol.Todo) string {
	if t.AddedBy == nil {
		return ""
	}
	return t.AddedBy.TaskID
}

// plainly puts a question the way it is to be answered: to somebody who does not read code, about this one thing.
func (m *Manager) plainly(t protocol.Todo, before []protocol.TodoTalk, q string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "用户在任务板上问起一件事：「%s」\n", t.Title)
	for _, l := range []struct{ name, text string }{{"说明", t.Text}, {"为什么要做", t.Why}, {"算重大的，因为", t.Major}, {"怎么测", t.Ready}} {
		if l.text != "" {
			fmt.Fprintf(&b, "%s：%s\n", l.name, l.text)
		}
	}
	for _, x := range before[max(0, len(before)-4):] {
		if !x.Failed {
			fmt.Fprintf(&b, "之前问过：%s\n你答：%s\n", clipped(x.Question, 300), clipped(x.Answer, 800))
		}
	}
	b.WriteString("\n回答给不看代码的人：说人话，说结果和影响，不写文件名、命令和缩写，除非他问起。不确定的写明是推测。\n\n问题：" + q)
	return b.String()
}

// answerer is how task id answers q: beside its work when its agent runs, else through a copy of its conversation.
func (m *Manager) answerer(ctx context.Context, id, q string) (answer func(context.Context) (string, error), release func(), from protocol.MessageFrom, err error) {
	o, err := m.lock(id)
	if err != nil {
		return nil, nil, from, err
	}
	defer o.mu.Unlock()
	if o.sideBusy.Load() {
		return nil, nil, from, &UserError{"它正在回答别的问题，稍后再问"}
	}
	if o.sess != nil {
		asker, ok := o.sess.(agent.SideAsker)
		if !ok {
			return nil, nil, from, &UserError{"这个任务的 Agent 不能直接回答，用 read_task 看它做了什么"}
		}
		answer = func(ctx context.Context) (string, error) { return asker.SideQuestion(ctx, q, nil) }
	} else if answer, err = m.askCopy(ctx, o, q); err != nil {
		return nil, nil, from, err
	}
	o.sideBusy.Store(true)
	return answer, func() { o.sideBusy.Store(false) }, protocol.MessageFrom{TaskID: o.t.ID, Title: o.t.Title, Kind: protocol.MessageAnswer}, nil
}

// askNew has a new conversation in t's project answer q; it may look at the project and is dropped afterwards. It runs
// on what the user last chose for a task there.
func (m *Manager) askNew(ctx context.Context, t protocol.Todo, q string) (func(context.Context) (string, error), error) {
	if t.Project == "" {
		return nil, &UserError{"这件事不属于哪个项目，没有 Agent 能回答。先给它选一个项目"}
	}
	all, err := m.opt.Store.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	like := protocol.Task{Agent: protocol.AgentClaudeCode}
	last := ""
	for _, x := range all {
		if k := kinOf(x); k.owner && x.Agent == protocol.AgentClaudeCode && x.AgentDeviceID == "" && !k.bossy() && m.projectOf(k.place) == t.Project && x.CreatedAt > last {
			like, last = x, x.CreatedAt
		}
	}
	tmp := &task{pending: map[string]pendingReq{}, t: protocol.Task{ID: "t_" + randHex(12), Workdir: t.Project, Agent: like.Agent, PermissionMode: protocol.PermissionAsk,
		Model: like.Model, ProviderID: like.ProviderID, Effort: like.Effort, AgentSessionID: newUUID()}}
	tmp.kin = kinOf(tmp.t)
	ad, err := m.adapterOf(ctx, tmp.t.Agent, "", "")
	if err != nil {
		return nil, err
	}
	spec, release, err := m.spec(ctx, tmp, false)
	if err != nil {
		return nil, err
	}
	spec.SessionID, spec.Resume, spec.Plan, spec.DisallowedTools = tmp.t.AgentSessionID, false, false, bossNever
	return m.askOnce(ad, spec, release, tmp, "（只回答下面的问题，可以看项目里的文件，不要改任何东西。）\n\n"+q), nil
}
