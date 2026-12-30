package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/agent"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// Nothing in this file or in handover.go knows an agent by name: what differs between them is on their cards. A test
// keeps it that way.

// takeover is what the agent that goes on with a conversation has not been told of it yet.
type takeover struct {
	// since is the last event it knows of; 0 when it knows of none.
	since int64
	// resumes means that it goes on with a conversation of its own.
	resumes bool
	// told is set once it was given a handover it said nothing after.
	told bool
}

// spoke is whether ev shows that the agent got what it was sent.
func spoke(ev protocol.Event) bool {
	switch ev.Type {
	case protocol.EventAssistantText, protocol.EventTextDelta, protocol.EventThinking, protocol.EventThinkingDelta, protocol.EventToolCall:
		return true
	}
	return false
}

// lastSwitch is the notice from where on the agent of t goes on with the conversation; nil when none ever did. One a fork
// has from its source is about the source's agents.
func lastSwitch(t protocol.Task, evs []protocol.Event) *protocol.Event {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Switched != nil && evs[i].Seq > t.ForkedFromSeq {
			return &evs[i]
		}
	}
	return nil
}

// takeoverOf is what the agent of t has to be told; nil when it knows all there is.
func takeoverOf(t protocol.Task, evs []protocol.Event) *takeover {
	last := lastSwitch(t, evs)
	if last == nil {
		return nil
	}
	o := &takeover{resumes: last.Switched.To.Resumable, since: last.Switched.To.Knows}
	for _, ev := range evs {
		switch {
		case ev.Seq <= last.Seq:
		case spoke(ev):
			return nil
		case len(ev.Handover) > 0:
			o.told = true
		}
	}
	return o
}

// afresh has the agent begin a conversation of its own, which has to be told everything.
func (o *takeover) afresh() { o.resumes, o.since = false, 0 }

// takingOver finds out once what the agent of t has to be told; after a restart of riftd only the events say. Caller
// holds t.mu.
func (m *Manager) takingOver(ctx context.Context, t *task) error {
	if t.overKnown {
		return nil
	}
	evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	if err != nil {
		return err
	}
	t.over, t.overKnown = takeoverOf(t.t, evs), true
	return nil
}

// recordOf is the conversation target kept of its own part of t, when it can go on with it.
func recordOf(t protocol.Task, evs []protocol.Event, target protocol.AgentRecord, card protocol.AgentCard) (protocol.AgentRecord, bool) {
	if !card.Resumes {
		return protocol.AgentRecord{}, false
	}
	for i := len(evs) - 1; i >= 0; i-- {
		s := evs[i].Switched
		if s == nil || evs[i].Seq <= t.ForkedFromSeq || s.From.Agent != target.Agent {
			continue
		}
		if s.From.ProviderID != target.ProviderID && !card.AcrossSources {
			continue
		}
		return s.From, s.From.Resumable && s.From.SessionID != ""
	}
	return protocol.AgentRecord{}, false
}

// switchable says why no other agent can go on with t now. Caller holds t.mu.
func switchable(t *task) error {
	switch {
	case t.t.CreatedBy != "":
		return &UserError{"分享来的任务不能中途换 Agent"}
	case t.kin.bossy():
		return &UserError{"总管不能中途换 Agent"}
	case t.t.AgentDeviceID != "":
		return &UserError{"这个任务用的是另一台设备上的 Agent，不能中途换"}
	case chatArchived(t):
		return ErrChatArchived
	case t.t.Status == protocol.TaskRunning || t.interrupting:
		return &ConflictError{Msg: "正在回答，等它答完或先让它停下，再换"}
	case t.t.Status == protocol.TaskWaiting:
		return &ConflictError{Msg: "有一件事在等你批准，先处理完再换"}
	case t.backgroundRunning():
		return &ConflictError{Msg: "后台还有命令在跑，先停掉它再换", Code: protocol.ErrorBackgroundRunning}
	case t.sideBusy.Load():
		return ErrSideBusy
	}
	return initBlocked(t)
}

// mayUse says why the agent of t may not use a model of the login or provider it is set to. It is the one place that is
// asked before a conversation goes to a company it has not been to: when another agent is chosen, and again before that
// is told anything.
func (m *Manager) mayUse(ctx context.Context, t *task, kind protocol.AgentKind, providerID string) error {
	// Not stays: a task whose own model is outside the limit now has to be able to leave it.
	if err := m.beyond(t.kin, t.t.AgentDeviceID, ""); err != nil {
		return err
	}
	if err := m.beyondLimit(t.kin, kind, providerID); err != nil {
		return err
	}
	if providerID == "" {
		return nil
	}
	return m.providerUsable(ctx, Creator{UserID: t.t.CreatedBy}, kind, providerID, m.categoryOf(t.kin))
}

// SwitchAgent has another agent go on with task id from here. Nothing is sent to anyone yet: that comes with the next
// message. What the user allowed the last agent for this task is not allowed the next (decision 0267).
func (m *Manager) SwitchAgent(ctx context.Context, id string, req protocol.SetTaskAgentRequest) (protocol.Task, error) {
	req.ProviderID, req.Model = strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.Model)
	next, ok := m.adapters[req.Agent]
	card := protocol.AgentCard{}
	if ok {
		card = agent.CardOf(next)
	}
	switch {
	case !ok || !card.TakesOver():
		return protocol.Task{}, &UserError{"不能换成这个 Agent"}
	case !req.Effort.Valid():
		return protocol.Task{}, &UserError{"不认识的推理强度"}
	case len(req.Model) > 200:
		return protocol.Task{}, &UserError{"请选择一个模型"}
	}
	if !card.Efforts {
		req.Effort = ""
	}
	info := next.Detect(ctx)
	switch {
	case !info.Installed:
		return protocol.Task{}, &UserError{"这台设备上没有安装 " + card.Name}
	case req.ProviderID == "" && !info.LoggedIn:
		return protocol.Task{}, &UserError{"这台设备上还没登录 " + card.Name}
	}
	t, err := m.lockSettled(ctx, id)
	if err != nil {
		return protocol.Task{}, err
	}
	var old agent.Session
	defer func() {
		t.mu.Unlock()
		// Close waits for the process, whose pump needs t.mu.
		if old != nil {
			go old.Close()
		}
	}()
	if err := m.restoreInit(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	if err := switchable(t); err != nil {
		return protocol.Task{}, err
	}
	if req.Agent == t.t.Agent {
		return protocol.Task{}, &UserError{"已经在用 " + card.Name + " 了"}
	}
	if !card.AsksEnough(t.t.PermissionMode) {
		return protocol.Task{}, &UserError{card.Name + " 做事前不会先问你，只有“完全放行”的任务能换成它"}
	}
	if err := m.mayUse(ctx, t, req.Agent, req.ProviderID); err != nil {
		return protocol.Task{}, err
	}
	evs, err := m.opt.Store.Events(ctx, id, 0, 0)
	if err != nil {
		return protocol.Task{}, err
	}
	from, err := m.leaving(ctx, t, evs)
	if err != nil {
		return protocol.Task{}, err
	}
	to := protocol.AgentRecord{Agent: req.Agent, Name: card.Name, ProviderID: req.ProviderID, Model: req.Model, Effort: req.Effort, SessionID: newUUID()}
	if own, ok := recordOf(t.t, evs, to, card); ok {
		to.SessionID, to.Resumable, to.Knows = own.SessionID, true, own.Knows
	}
	row := t.t
	row.Agent, row.ProviderID, row.Model, row.Effort, row.AgentSessionID = to.Agent, to.ProviderID, to.Model, to.Effort, to.SessionID
	saved, ev, err := m.opt.Store.SwitchAgent(ctx, row, protocol.Event{Type: protocol.EventNotice, Text: "从这里起由 " + card.Name + " 接着做",
		Switched: &protocol.AgentSwitch{From: from, To: to}})
	if err != nil {
		return protocol.Task{}, err
	}
	m.broadcast(Notice{Event: &ev})
	m.stored(t, saved)
	t.over, t.overKnown = &takeover{since: to.Knows, resumes: to.Resumable}, true
	t.started, t.forking, t.stale = to.Resumable, false, false
	t.always, t.envOK, t.hubOK, t.envSaveOK, t.apiOK = nil, nil, nil, nil, false
	old = m.detach(t)
	return t.t, nil
}

// leaving is the record of the agent that has gone on with t until now. Caller holds t.mu.
func (m *Manager) leaving(ctx context.Context, t *task, evs []protocol.Event) (protocol.AgentRecord, error) {
	card := agent.CardOf(m.adapters[t.t.Agent])
	r := protocol.AgentRecord{Agent: t.t.Agent, Name: card.Name, ProviderID: t.t.ProviderID, Model: t.t.Model, Effort: t.t.Effort, SessionID: t.t.AgentSessionID}
	if r.Name == "" {
		r.Name = agentNames[t.t.Agent]
	}
	pending, _, err := m.opt.Store.PendingFork(ctx, t.t.ID)
	if err != nil {
		return r, err
	}
	if o := takeoverOf(t.t, evs); o != nil {
		// It leaves without having heard anything: it is where it was.
		r.Resumable, r.Knows = o.resumes && !o.told, o.since
		return r, nil
	}
	// What a fork or a rewind left it to begin from is not a conversation of its own yet.
	r.Resumable = card.Resumes && pending == "" && slices.ContainsFunc(evs, spoke)
	if len(evs) > 0 {
		r.Knows = evs[len(evs)-1].Seq
	}
	return r, nil
}

// launch is start for the agent that is there to go on with the conversation; one whose own conversation is gone begins a
// new one. Caller holds t.mu.
func (m *Manager) launch(ctx context.Context, t *task) (agent.Session, func(), error) {
	if err := m.takingOver(ctx, t); err != nil {
		return nil, nil, err
	}
	o := t.over
	if o == nil {
		return m.start(ctx, t, t.started)
	}
	if err := m.mayUse(ctx, t, t.t.Agent, t.t.ProviderID); err != nil {
		return nil, nil, err
	}
	if o.told {
		// Its process ended without a word: whatever it was to go on with is not there, or begun halfway.
		o.afresh()
		t.t.AgentSessionID = newUUID()
	}
	sess, release, err := m.start(ctx, t, o.resumes)
	if err == nil || !o.resumes || errors.Is(err, agent.ErrNotInstalled) || ctx.Err() != nil {
		return sess, release, err
	}
	log.Printf("task %s: its agent cannot go on with its own conversation and begins a new one: %v", t.t.ID, err)
	o.afresh()
	t.t.AgentSessionID = newUUID()
	return m.start(ctx, t, false)
}

// ErrHandover means that a message was not sent for want of what was said before.
var ErrHandover = &UserError{"没能整理好前面的对话，消息没有发出去，请再试一次"}

// tellBefore writes down what the agent of t has to be told of the conversation so far; nothing when it knows. Caller
// holds t.mu.
func (m *Manager) tellBefore(ctx context.Context, t *task) (text string, files []protocol.AttachmentRef, err error) {
	if err := m.takingOver(ctx, t); err != nil {
		return "", nil, err
	}
	o := t.over
	// Said into the turn it was told in, a message needs nothing before it.
	if o == nil || o.told && active(t) {
		return "", nil, nil
	}
	if err := m.mayUse(ctx, t, t.t.Agent, t.t.ProviderID); err != nil {
		return "", nil, err
	}
	evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	if err != nil {
		return "", nil, err
	}
	h := handover{task: t.t, card: agent.CardOf(m.adapters[t.t.Agent]), back: o.resumes, since: o.since, paths: map[string]string{}, rules: m.ruleFiles(t)}
	h.read(evs)
	if len(h.said) == 0 {
		return "", nil, nil
	}
	fail := func(err error) (string, []protocol.AttachmentRef, error) {
		log.Printf("task %s: hand the conversation over: %v", t.t.ID, err)
		return "", nil, ErrHandover
	}
	for _, s := range h.said {
		atts, err := m.agentAttachments(ctx, t.t.ID, s.files)
		if err != nil {
			// A file that is gone is named all the same.
			continue
		}
		for _, a := range atts {
			h.paths[a.ID] = a.Path
		}
	}
	whole, err := m.saveHandover(ctx, t, "完整原文.md", h.whole())
	if err != nil {
		return fail(err)
	}
	files = append(files, whole)
	at := ""
	if h.card.OpensFiles {
		atts, err := m.agentAttachments(ctx, t.t.ID, files)
		if err != nil {
			return fail(err)
		}
		at = atts[0].Path
	}
	text = m.hide(h.brief(at))
	brief, err := m.saveHandover(ctx, t, "交接内容.md", text)
	if err != nil {
		return fail(err)
	}
	return text + "\n\n【前面的事到这里。下面是这次的消息】\n\n", []protocol.AttachmentRef{brief, whole}, nil
}

// handoverID begins the id of a file riftd wrote for the agent that goes on.
const handoverID = "h_"

func (m *Manager) saveHandover(ctx context.Context, t *task, name, text string) (protocol.AttachmentRef, error) {
	return m.saveAttachmentAs(ctx, handoverID+randHex(8), t.t.ID, Creator{UserID: t.t.CreatedBy}, name, "text/markdown", strings.NewReader(m.hide(text)))
}

// readsHandover is whether a tool only reads what riftd itself wrote down for t's agent, which nobody has to be asked
// about. Caller holds t.mu.
func (m *Manager) readsHandover(t *task, tool string, input map[string]any) bool {
	p, ok := policy.ToolPath(tool, input)
	return ok && policy.ReadOnly(tool) && strings.HasPrefix(filepath.Base(p), handoverID) && m.allowedTaskAttachment(t.t.ID, p, t.t.Workdir)
}

// ruleFiles are the files with rules at the top of t's folder that its agent does not read by itself, when it reads none
// of those there are.
func (m *Manager) ruleFiles(t *task) []string {
	own := agent.CardOf(m.adapters[t.t.Agent]).RuleFiles
	var others []string
	for _, a := range m.adapters {
		for _, f := range agent.CardOf(a).RuleFiles {
			if missing(filepath.Join(t.t.Workdir, f)) {
				continue
			}
			if slices.Contains(own, f) {
				return nil
			}
			if !slices.Contains(others, f) {
				others = append(others, f)
			}
		}
	}
	slices.Sort(others)
	return others
}

// sessionIn is the conversation of its agent the turn ending at seq of t is in, by what t's events say.
func sessionIn(t protocol.Task, evs []protocol.Event, seq int64) string {
	for _, ev := range evs {
		if ev.Switched != nil && ev.Seq > seq && ev.Seq > t.ForkedFromSeq {
			return ev.Switched.From.SessionID
		}
	}
	return t.AgentSessionID
}

// beforeSwitch says why a turn cannot be gone back to or forked from: another agent has gone on since.
func beforeSwitch(evs []protocol.Event, seq int64) error {
	for _, ev := range evs {
		if ev.Switched != nil && ev.Seq > seq {
			return &UserError{fmt.Sprintf("这一轮在换成 %s 以前，不能回到这里", ev.Switched.To.Name)}
		}
	}
	return nil
}

// firstSinceSwitch is whether the message at seq is the first since another agent has gone on.
func firstSinceSwitch(evs []protocol.Event, seq int64) bool {
	after := false
	for _, ev := range visibleEvents(evs) {
		switch {
		case ev.Seq >= seq:
			return after
		case ev.Switched != nil:
			after = true
		case ev.Type == protocol.EventUserMessage:
			after = false
		}
	}
	return false
}
