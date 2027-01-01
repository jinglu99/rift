package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/memory"
	"rift/internal/protocol"
	reg "rift/internal/works"
)

// How a boss makes works and gives work away in them (decision 0296). The device the projects are on keeps the work; the
// boss may be on another one.

// starts is whether an action gives work to a new task.
func starts(a protocol.HubAction) bool {
	return a == protocol.HubStart || a == protocol.HubStartInWork
}

// trap is what the device of a start that waits in line is called, when that is for a work. A Rift from before knows no
// works: it would take it for ordinary work and have it done right in the project. This is the name of no device, so that
// it never begins there, and a Rift of today reads from it what it is for.
var trap = regexp.MustCompile(`^工作「.*」\((w_[0-9a-f]{12})(?: (.+))?\)$`)

func trapFor(title string, a protocol.WorkAsk) string {
	at := a.ID
	if a.Change != "" {
		at += " " + a.Change
	}
	return "工作「" + title + "」(" + at + ")"
}

// trapped is the work a start is for and the place it is to change; both are empty for an ordinary one.
func trapped(req protocol.AgentHubRequest) (work, change string) {
	if req.Work != nil && req.Work.ID != "" {
		return req.Work.ID, req.Work.Change
	}
	if got := trap.FindStringSubmatch(req.Device); got != nil {
		return got[1], got[2]
	}
	return "", ""
}

// workSpot is where in which work a new task is to work.
type workSpot struct {
	// device keeps the work when it is not this one; of the rest only id, title and talk are known then.
	device, id, title string
	talk              protocol.Asker
	work              reg.Work
	place             reg.Place
	changes           bool
}

// spotOf finds where a start is for, and has the request say so the same way whoever wrote it.
func (m *Manager) spotOf(ctx context.Context, me kin, req *protocol.AgentHubRequest) (*workSpot, error) {
	id, change := trapped(*req)
	look := ""
	if req.Work != nil {
		look = req.Work.Look
	}
	if id == "" {
		return nil, nil
	}
	if !me.bossy() {
		return nil, &UserError{"只有总管能往工作里派任务"}
	}
	req.Action, req.Device, req.Project, req.Branch, req.Base = protocol.HubStartInWork, "", "", "", ""
	req.Work = &protocol.WorkAsk{ID: id, Change: change, Look: look}
	w, err := m.opt.Works.Get(id)
	if err != nil {
		if why := m.opt.Works.Broken(); why != "" {
			return nil, &UserError{why}
		}
		l, err := m.workElsewhere(ctx, me, id)
		if err != nil {
			return nil, err
		}
		return &workSpot{device: l.DeviceID, id: id, title: l.Title, talk: protocol.Asker{TaskID: l.TaskID}}, nil
	}
	if err := m.seesWork(me, w); err != nil {
		return nil, err
	}
	if !w.Open() || w.Closing != nil {
		return nil, &UserError{"「" + w.Title + "」已经归档了，不能再往里派"}
	}
	s := &workSpot{id: id, title: w.Title, talk: w.Talk, work: w}
	if change != "" {
		p, ok := w.Called(change)
		switch {
		case !ok:
			return nil, &UserError{"这个工作里没有这个项目：" + change + "。里面有：" + placesIn(w)}
		case !p.Changed():
			return nil, &UserError{"「" + p.Name + "」在这个工作里只看不改"}
		}
		req.Work.Change, req.Work.Look = p.ID, ""
		s.place, s.changes = p, true
		return s, nil
	}
	if look != "" {
		p, ok := w.Called(look)
		if !ok {
			return nil, &UserError{"这个工作里没有这个项目：" + look + "。里面有：" + placesIn(w)}
		}
		s.place = p
		return s, nil
	}
	s.place = w.Places[0]
	if i := slices.IndexFunc(w.Places, func(p reg.Place) bool { return p.How == protocol.WorkCopy }); i >= 0 {
		s.place = w.Places[i]
	}
	return s, nil
}

func placesIn(w reg.Work) string {
	var out []string
	for _, p := range w.Places {
		out = append(out, p.Name)
	}
	return strings.Join(out, "、")
}

// seesWork refuses the work of another boss.
func (m *Manager) seesWork(me kin, w reg.Work) error {
	if w.Making || !me.bossy() || m.categoryOf(me) != w.CategoryID {
		return &UserError{"没有这个工作，或者它不归你管"}
	}
	return nil
}

// workElsewhere is the work id on another device: as noted here, or as the others say.
func (m *Manager) workElsewhere(ctx context.Context, me kin, id string) (reg.Link, error) {
	if l, ok := m.opt.Works.Linked(id); ok {
		return l, nil
	}
	if m.opt.Peers == nil || !workID.MatchString(id) || me.device != "" {
		return reg.Link{}, &UserError{"没有这个工作，或者它不归你管"}
	}
	open, closed := m.reachable(m.categoryOf(me))
	for _, r := range m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(protocol.Task{ID: "t_look", PermissionMode: protocol.PermissionAsk}, me, m.categoryOf(me), ""), Find: id}) {
		if r.err == nil && r.Found && r.Work != nil {
			l := linkTo(*r.Work, r.from.Info.DeviceID)
			if r.Work.Talk.DeviceID == m.self() {
				if err := m.opt.Works.SetLink(l); err != nil {
					log.Printf("work %s: note where it is: %v", id, err)
				}
			}
			return l, nil
		}
	}
	return reg.Link{}, &UserError{"没有这个工作，或者它不归你管。" + strings.Join(closed, "；")}
}

func linkTo(w protocol.Work, device string) reg.Link {
	return reg.Link{TaskID: w.Talk.TaskID, WorkID: w.ID, Title: w.Title, DeviceID: device, Over: w.ArchivedAt != ""}
}

// followWorks keeps the conversations here up with the works other devices keep: what those are called, and that they are
// archived. The user may have done either right there.
func (m *Manager) followWorks(ctx context.Context) {
	if m.opt.Peers == nil {
		return
	}
	for _, l := range m.opt.Works.Links() {
		k, ok := m.kinship(l.TaskID)
		if !ok || ctx.Err() != nil || m.onKeeper(l.DeviceID) != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, lookWait)
		ans, err := m.opt.Peers.Call(cctx, l.DeviceID, protocol.HubCall{Caller: m.callerOf(protocol.Task{ID: l.TaskID, Title: l.Title, PermissionMode: protocol.PermissionAsk}, k, k.category, ""), Find: l.WorkID})
		cancel()
		if err != nil || ans.Work == nil {
			continue
		}
		now := linkTo(*ans.Work, l.DeviceID)
		now.TaskID = l.TaskID
		if now == l {
			continue
		}
		if now.Title != l.Title {
			if _, err := m.SetTitle(ctx, l.TaskID, now.Title); err != nil {
				log.Printf("work %s: rename its conversation: %v", l.WorkID, err)
			}
		}
		if now.Over {
			m.putTalkAway(ctx, l.TaskID, protocol.WorkNote{ID: l.WorkID, Title: now.Title, Did: protocol.WorkArchived, DeviceID: l.DeviceID, TalkID: l.TaskID})
		}
		if err := m.opt.Works.SetLink(now); err != nil {
			log.Printf("work %s: note how it is: %v", l.WorkID, err)
		}
	}
}

// onKeeper checks that the device that keeps a work can still do with it what is asked.
func (m *Manager) onKeeper(device string) error {
	i := -1
	var list []protocol.Device
	if m.opt.Peers != nil {
		list = m.opt.Peers.List()
		i = slices.IndexFunc(list, func(d protocol.Device) bool { return d.Info.DeviceID == device })
	}
	switch {
	case i < 0 || !list[i].Online:
		return &UserError{"「" + m.deviceName(device) + "」离线了，这个工作在那台上，上线后再派"}
	case !list[i].Info.KeepsWorks:
		return &UserError{"「" + list[i].Info.Name + "」上的 Rift 是旧版，不认识工作。更新那台设备上的 Rift 再派"}
	}
	return nil
}

// enter makes a place for the task with id in the work, before the task is there: from then on it is known what it may
// change.
func (m *Manager) enter(s *workSpot, id, title string) error {
	_, err := m.opt.Works.Change(s.id, 0, func(w *reg.Work) (bool, error) {
		if !w.Open() || w.Closing != nil {
			return false, &UserError{"「" + w.Title + "」已经归档了，不能再往里派"}
		}
		t := protocol.WorkTask{TaskID: id, Title: title, Changes: []string{}}
		if s.changes {
			t.Changes = []string{s.place.ID}
		}
		w.Tasks = append(w.Tasks, t)
		w.ActiveAt = m.now().UTC().Format(stampForm)
		return false, nil
	})
	return workErr(err)
}

// leaveWork takes back enter for a task that was not made after all.
func (m *Manager) leaveWork(s *workSpot, id string) {
	if _, err := m.opt.Works.Change(s.id, 0, func(w *reg.Work) (bool, error) {
		w.Tasks = slices.DeleteFunc(w.Tasks, func(t protocol.WorkTask) bool { return t.TaskID == id })
		return false, nil
	}); err != nil {
		log.Printf("work %s: take out task %s: %v", s.id, id, err)
	}
}

// giver is who a task in s works for: the conversation of the work, whichever of the boss's gave it away, so that what
// comes of it is told there.
func (m *Manager) giver(s *workSpot, from protocol.Task, me kin) protocol.Task {
	if s.talk.TaskID == "" || s.talk.DeviceID != me.device {
		return from
	}
	if me.device == "" {
		if k, ok := m.kinship(s.talk.TaskID); !ok || k.archived {
			return from
		}
	}
	from.ID, from.Title = s.talk.TaskID, s.title
	return from
}

// toldOfWork is what a task that begins in a work is told of it.
func toldOfWork(s *workSpot) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n## 这件事在工作「%s」里\n", s.title)
	b.WriteString(recordText(s.work, ""))
	if s.changes {
		p := s.place
		fmt.Fprintf(&b, "- 你改的是 %s，就在你现在的文件夹里", p.Name)
		if p.How == protocol.WorkCopy {
			fmt.Fprintf(&b, "，分支 %s。前面的任务可能已经在这份里改过，接着它们的改；不要另开分支或 worktree。做完把改动提交到这个分支，不要合并进项目，合并由总管安排", p.Branch)
		} else {
			b.WriteString("。这是原来的文件夹，改了马上生效")
		}
		b.WriteString("\n- 同一份同时只有一个任务在改。自己不要定时醒来接着做，要等就放后台命令\n")
	} else {
		b.WriteString("- 你只看不改：写文件会被拒绝，也不要用命令去改。结论写在回答里\n")
	}
	var others []string
	for _, p := range s.work.Places {
		if !s.changes || p.ID != s.place.ID {
			others = append(others, fmt.Sprintf("%s（%s）", p.Name, p.Dir))
		}
	}
	if len(others) > 0 {
		b.WriteString("- 这个工作里的其他项目，可以看，不能改：" + strings.Join(others, "、") + "\n")
	}
	return b.String()
}

// recordText is what is settled about w, in lines that begin with indent.
func recordText(w reg.Work, indent string) string {
	var b strings.Builder
	if w.Record.Goal != "" {
		b.WriteString(indent + "- 要做成：" + w.Record.Goal + "\n")
	}
	for _, d := range w.Record.Decided {
		b.WriteString(indent + "- 用户定过：" + d.Text)
		if d.Said != "" && d.Said != d.Text {
			b.WriteString("（原话：" + clipped(d.Said, 200) + "）")
		}
		b.WriteString("\n")
	}
	var order []string
	for _, id := range w.Record.Order {
		if p, ok := w.Place(id); ok {
			order = append(order, p.Name)
		}
	}
	if len(order) > 1 {
		b.WriteString(indent + "- 合并的先后：" + strings.Join(order, " → ") + "\n")
	}
	return b.String()
}

// hubMakeWork makes a work of what the user asked for.
func (m *Manager) hubMakeWork(ctx context.Context, from protocol.Task, me kin, byOthers bool, words []protocol.AskedWords, req protocol.AgentHubRequest) (string, error) {
	a := req.Work
	switch {
	case !me.bossy():
		return "", &UserError{"只有总管能建工作"}
	case byOthers:
		return "", &UserError{"这一轮不是用户说的话引起的，不能直接建工作。觉得该建，先问用户"}
	case a == nil:
		return "", &UserError{"请写工作的名字和要放进哪些项目"}
	}
	if err := checkWork(*a); err != nil {
		return "", err
	}
	if m.opt.Works == nil {
		return "", errNoWorks
	}
	here, device, err := m.workGoes(ctx, from, me, req)
	if err != nil {
		return "", err
	}
	p := workPlan{id: "w_" + randHex(6), title: strings.TrimSpace(a.Title), goal: strings.TrimSpace(a.Goal), category: m.categoryOf(me), places: here,
		talk: protocol.Asker{TaskID: from.ID}}
	if _, has := m.opt.Works.TalkOf(from.ID); me.role == protocol.RoleBoss || has {
		// The boss's own conversation is about everything; what comes of this one goes to one of its own.
		p.talk.TaskID, p.makeTalk = "t_"+randHex(12), true
	}
	var w protocol.Work
	if device == "" {
		if why := m.short(ctx, p); why != "" && !a.Anyway {
			return "", &UserError{why + shortAsk}
		}
		made, err := m.makeWork(ctx, p)
		if err != nil {
			return "", err
		}
		if w, err = m.Work(ctx, made.ID); err != nil {
			return "", err
		}
	} else if w, err = m.makeWorkThere(ctx, from, me, device, p, req); err != nil {
		return "", err
	}
	if p.makeTalk {
		m.tellWorkMade(ctx, from.ID, w, device)
	}
	m.tellWorkMade(ctx, p.talk.TaskID, w, device)
	out := fmt.Sprintf("已建好：%s「%s」\n%s", w.ID, w.Title, placesText(w.Places))
	return out + "接着用 start_in_work 往里派，work 写 " + w.ID + "。用户已经看到建好的卡片，你用一句话说清分成哪几件就行。任务的结果会回到这个工作自己的对话，不用在这里等。", nil
}

func checkWork(a protocol.WorkAsk) error {
	title, goal := strings.TrimSpace(a.Title), strings.TrimSpace(a.Goal)
	switch {
	case title == "":
		return &UserError{"请在 title 里写这个工作叫什么，用户看得懂的一句话"}
	case utf8.RuneCountInString(title) > MaxTitleLen:
		return &UserError{fmt.Sprintf("title 最长 %d 个字", MaxTitleLen)}
	case utf8.RuneCountInString(goal) > todoText:
		return &UserError{fmt.Sprintf("goal 最长 %d 个字", todoText)}
	case len(a.Places) == 0:
		return &UserError{"请在 projects 里写要放进哪些项目，每个写明怎么放：copy 单独改，look 只看，direct 直接改原文件夹"}
	case memory.Secret(title+"\n"+goal, nil) != "":
		return &UserError{"内容里像是有密码或密钥，没有保存。请去掉再写"}
	}
	return nil
}

// workGoes is where a new work goes: to this device when all its projects are here, else to another that has them all.
func (m *Manager) workGoes(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (here []placePlan, device string, err error) {
	only, isHere := "", false
	if req.Device != "" {
		if only, isHere, err = m.deviceCalled(req.Device); err != nil {
			return nil, "", err
		}
	}
	var lost []string
	if only == "" || isHere {
		for _, x := range req.Work.Places {
			dir, err := m.findProject(x.Project, m.reach(me))
			if err != nil {
				lost = append(lost, x.Project)
				continue
			}
			here = append(here, placePlan{dir: dir, how: x.How, base: x.Base})
		}
		if len(lost) == 0 && m.keepsWorks() {
			return here, "", nil
		}
		if isHere || m.opt.Peers == nil {
			if len(lost) == 0 {
				return nil, "", errNoWorks
			}
			return nil, "", &UserError{"这台设备上没有这些项目，或者它们不归你管：" + strings.Join(lost, "、") + "。一个工作里的项目要在同一台设备上"}
		}
	}
	asked := req
	asked.Device = ""
	ask := *req.Work
	ask.Places = slices.Clone(ask.Places)
	for i, x := range ask.Places {
		p := m.placeCalled(me, x.Project)
		ask.Places[i].Place = &p
	}
	asked.Work = &ask
	open, closed := m.reachable(m.categoryOf(me))
	whys := []string{}
	if len(lost) > 0 {
		whys = append(whys, "这台设备：没有 "+strings.Join(lost, "、"))
	}
	var can []protocol.Device
	for _, d := range open {
		switch {
		case only != "" && d.Info.DeviceID != only:
		case !d.Info.KeepsWorks:
			whys = append(whys, "「"+d.Info.Name+"」：上面的 Rift 是旧版，不认识工作，更新后才能建")
		default:
			can = append(can, d)
		}
	}
	for _, r := range m.askAll(ctx, can, protocol.HubCall{Caller: m.callerOf(from, me, m.categoryOf(me), ""), Check: true, Request: asked}) {
		switch {
		case r.err != nil:
			whys = append(whys, "「"+r.from.Info.Name+"」："+reason(r.err, "没有回应"))
		case r.Why != "":
			whys = append(whys, "「"+r.from.Info.Name+"」："+r.Why)
		default:
			return nil, r.from.Info.DeviceID, nil
		}
	}
	return nil, "", &UserError{"没有一台设备能建这个工作，没有建。一个工作里的项目要在同一台设备上：\n- " + strings.Join(append(whys, closed...), "\n- ")}
}

// makeWorkThere has another device make the work. Its conversation is here, and first: what comes of its tasks has to have
// somewhere to go.
func (m *Manager) makeWorkThere(ctx context.Context, from protocol.Task, me kin, device string, p workPlan, req protocol.AgentHubRequest) (w protocol.Work, err error) {
	if p.makeTalk {
		if _, err := m.startBossChat(ctx, p.category, p.talk.TaskID, p.title); err != nil {
			return w, err
		}
	}
	ask := *req.Work
	ask.ID, ask.Title, ask.Goal, ask.Talk = p.id, p.title, p.goal, p.talk.TaskID
	ask.Places = slices.Clone(ask.Places)
	for i, x := range ask.Places {
		at := m.placeCalled(me, x.Project)
		ask.Places[i].Place = &at
	}
	c := protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, p.category, ""), Request: protocol.AgentHubRequest{Action: protocol.HubMakeWork, Work: &ask}}
	call := func() (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, startWait)
		defer cancel()
		return m.opt.Peers.Call(ctx, device, c)
	}
	ans, err := call()
	var no *UserError
	if err != nil && !errors.As(err, &no) {
		// The same call is not done twice.
		ans, err = call()
	}
	if err == nil && ans.Work == nil {
		err = &UserError{"「" + m.deviceName(device) + "」没有建成"}
	}
	if err != nil {
		if !errors.As(err, &no) {
			return w, &UserError{"「" + m.deviceName(device) + "」没有回应，不确定建成了没有。先用 list_tasks 看看，没有再建一次"}
		}
		if p.makeTalk {
			if _, err := m.Delete(context.WithoutCancel(ctx), p.talk.TaskID, DeleteOptions{}); err != nil {
				log.Printf("task %s: delete the conversation of a work that was not made: %v", p.talk.TaskID, err)
			}
		}
		return w, m.unreached(protocol.Device{Info: protocol.Info{DeviceID: device, Name: m.deviceName(device)}}, err)
	}
	return *ans.Work, workErr(m.opt.Works.SetLink(linkTo(*ans.Work, device)))
}

// makeWorkFor makes a work for the boss on another device.
func (m *Manager) makeWorkFor(ctx context.Context, me kin, a protocol.WorkAsk, check bool) (ans protocol.HubAnswer, err error) {
	if !me.bossy() || me.category == "" {
		return ans, &UserError{"只有总管能建工作"}
	}
	if err := checkWork(a); err != nil {
		return ans, err
	}
	p := workPlan{id: a.ID, title: strings.TrimSpace(a.Title), goal: strings.TrimSpace(a.Goal), category: me.category, talk: protocol.Asker{TaskID: a.Talk, DeviceID: me.device}}
	for _, x := range a.Places {
		at := protocol.HubPlace{Name: nameOf(x.Project)}
		if x.Place != nil {
			at = *x.Place
		}
		dir, err := m.placeHere(me, at)
		if err != nil {
			if check {
				ans.Why = x.Project + "：" + noneThere(err.Error())
				return ans, nil
			}
			return ans, err
		}
		p.places = append(p.places, placePlan{dir: dir, how: x.How, base: x.Base})
	}
	if check {
		if !m.keepsWorks() {
			ans.Why = errNoWorks.Msg
		} else if why := m.opt.Works.Broken(); why != "" {
			ans.Why = why
		} else if _, _, err := m.planWork(ctx, p); err != nil {
			ans.Why = reason(err, "没能查清能不能建")
		} else if why := m.short(ctx, p); why != "" && !a.Anyway {
			ans.Why = why + shortAsk
		}
		return ans, nil
	}
	if !workID.MatchString(a.ID) || !newTaskID.MatchString(a.Talk) {
		return ans, &UserError{"请求格式不对"}
	}
	if _, err := m.opt.Works.Get(a.ID); err != nil {
		if _, err := m.makeWork(ctx, p); err != nil {
			return ans, err
		}
	}
	w, err := m.Work(ctx, a.ID)
	ans.Work = &w
	return ans, err
}

// tellWorkMade puts the card of a new work in a conversation of its boss.
func (m *Manager) tellWorkMade(ctx context.Context, conv string, w protocol.Work, device string) {
	t, err := m.lock(conv)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventWork, Work: &protocol.WorkNote{ID: w.ID, Title: w.Title, Did: protocol.WorkMade, DeviceID: device, TalkID: w.Talk.TaskID}}); err != nil {
		log.Printf("task %s: note that a work was made: %v", conv, err)
	}
	m.sayAgain(t)
}

var hows = map[protocol.WorkHow]string{protocol.WorkCopy: "单独改", protocol.WorkLook: "只看", protocol.WorkDirect: "直接改原文件夹"}

func placesText(list []protocol.WorkPlace) string {
	var b strings.Builder
	for _, p := range list {
		fmt.Fprintf(&b, "- %s：%s", p.Name, hows[p.How])
		if p.Branch != "" {
			b.WriteString("，分支 " + p.Branch)
		}
		if p.MergedAt != "" {
			b.WriteString("，都合进项目了")
		}
		if p.Why != "" {
			b.WriteString("，现在用不了：" + p.Why)
		}
		fmt.Fprintf(&b, "，文件夹 %s\n", p.Dir)
	}
	return b.String()
}

// hubChangeWork changes what is written of a work.
func (m *Manager) hubChangeWork(ctx context.Context, from protocol.Task, me kin, byOthers bool, words []protocol.AskedWords, req protocol.AgentHubRequest) (string, error) {
	a := req.Work
	if a == nil || a.ID == "" {
		return "", &UserError{"请在 work 里写是哪个工作"}
	}
	if len(a.Decided) > 0 && byOthers && me.device == "" {
		return "", &UserError{"这一轮不是用户说的话引起的，不能记成用户定过的"}
	}
	w, err := m.opt.Works.Get(a.ID)
	if err != nil && me.device == "" {
		l, err := m.workElsewhere(ctx, me, a.ID)
		if err != nil {
			return "", err
		}
		if err := m.onKeeper(l.DeviceID); err != nil {
			return "", err
		}
		asked := *a
		asked.Said = words
		ans, err := m.opt.Peers.Call(ctx, l.DeviceID, protocol.HubCall{Caller: m.callerOf(from, me, m.categoryOf(me), ""), Request: protocol.AgentHubRequest{Action: protocol.HubChangeWork, Work: &asked}})
		if err != nil {
			return "", m.unreached(protocol.Device{Info: protocol.Info{DeviceID: l.DeviceID, Name: m.deviceName(l.DeviceID)}}, err)
		}
		if ans.Work != nil && ans.Work.Title != l.Title {
			if err := m.opt.Works.SetLink(linkTo(*ans.Work, l.DeviceID)); err != nil {
				log.Printf("work %s: note its new name: %v", a.ID, err)
			}
			if _, err := m.SetTitle(ctx, l.TaskID, ans.Work.Title); err != nil {
				log.Printf("work %s: rename its conversation: %v", a.ID, err)
			}
		}
		return ans.Text, nil
	} else if err != nil {
		return "", workErr(err)
	}
	if err := m.seesWork(me, w); err != nil {
		return "", err
	}
	if me.device != "" {
		words = a.Said
	}
	return m.changeRecord(ctx, w, *a, words)
}

const (
	// maxDecided is how much of what the user settled is kept, and decidedLen how long each of it may be.
	maxDecided = 50
	decidedLen = 200
)

func (m *Manager) changeRecord(ctx context.Context, w reg.Work, a protocol.WorkAsk, words []protocol.AskedWords) (string, error) {
	var order []string
	for _, name := range a.Order {
		p, ok := w.Called(name)
		if !ok {
			return "", &UserError{"这个工作里没有这个项目：" + name + "。里面有：" + placesIn(w)}
		}
		if p.How == protocol.WorkCopy && !slices.Contains(order, p.ID) {
			order = append(order, p.ID)
		}
	}
	for _, d := range a.Decided {
		d = strings.TrimSpace(d)
		switch {
		case d == "" || utf8.RuneCountInString(d) > decidedLen:
			return "", &UserError{fmt.Sprintf("decided 每条写一句话，最多 %d 字", decidedLen)}
		case memory.Secret(d, nil) != "":
			return "", &UserError{"内容里像是有密码或密钥，没有保存。请去掉再写"}
		}
	}
	if len(w.Record.Decided)+len(a.Decided) > maxDecided {
		return "", &UserError{fmt.Sprintf("记下的已经有 %d 条，最多 %d 条", len(w.Record.Decided), maxDecided)}
	}
	if strings.TrimSpace(a.Title) != "" {
		if _, err := m.renameWork(ctx, w.ID, 0, a.Title); err != nil {
			return "", err
		}
	}
	if len(a.Decided) == 0 && len(order) == 0 && strings.TrimSpace(a.Goal) == "" {
		if strings.TrimSpace(a.Title) == "" {
			return "", &UserError{"请写要改什么"}
		}
		return "已改好。", nil
	}
	if _, err := m.opt.Works.Change(w.ID, 0, func(w *reg.Work) (bool, error) {
		for _, d := range a.Decided {
			x := protocol.WorkDecided{Text: strings.TrimSpace(d), At: m.now().UTC().Format(stampForm)}
			if len(words) > 0 {
				last := words[len(words)-1]
				x.Said, x.TaskID, x.Seq = clipped(last.Text, reportLen), last.ChatID, last.Seq
			}
			if !slices.ContainsFunc(w.Record.Decided, func(o protocol.WorkDecided) bool { return o.Text == x.Text }) {
				w.Record.Decided = append(w.Record.Decided, x)
			}
		}
		if len(order) > 0 {
			w.Record.Order = order
		}
		if goal := strings.TrimSpace(a.Goal); goal != "" {
			w.Record.Goal = goal
		}
		return true, nil
	}); err != nil {
		return "", workErr(err)
	}
	m.worksChanged()
	return "记下了。之后派进去的任务开工时会看到；已经在做的，要改方向就用 message_task 告诉它。", nil
}

// readWork tells a boss of one of its works.
func (m *Manager) readWork(ctx context.Context, from protocol.Task, me kin, id string) (string, error) {
	kept, err := m.opt.Works.Get(id)
	if err != nil {
		if me.device != "" {
			return "", workErr(err)
		}
		l, err := m.workElsewhere(ctx, me, id)
		if err != nil {
			return "", err
		}
		if err := m.onKeeper(l.DeviceID); err != nil {
			return "", err
		}
		ans, err := m.opt.Peers.Call(ctx, l.DeviceID, protocol.HubCall{Caller: m.callerOf(from, me, m.categoryOf(me), ""), Request: protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: id}})
		if err != nil {
			return "", m.unreached(protocol.Device{Info: protocol.Info{DeviceID: l.DeviceID, Name: m.deviceName(l.DeviceID)}}, err)
		}
		return "它在「" + m.deviceName(l.DeviceID) + "」上。\n" + ans.Text, nil
	}
	if err := m.seesWork(me, kept); err != nil {
		return "", err
	}
	w, err := m.Work(ctx, id)
	if err != nil {
		return "", err
	}
	b, err := m.worksBoard(ctx)
	if err != nil {
		return "", err
	}
	_, parts, _ := m.partsOf(ctx, kept, b)
	var out strings.Builder
	fmt.Fprintf(&out, "工作「%s」%s\n", w.Title, standText(w))
	out.WriteString(recordText(kept, "") + "\n## 项目\n" + placesText(w.Places))
	if len(w.Tasks) > 0 {
		out.WriteString("\n## 任务\n")
	}
	for i, t := range w.Tasks {
		fmt.Fprintf(&out, "- %s「%s」%s", orElse(t.TaskID, t.TodoID), t.Title, partText(parts[i], b.tasks[t.TaskID]))
		var names []string
		for _, c := range t.Changes {
			if p, ok := kept.Place(c); ok {
				names = append(names, p.Name)
			}
		}
		out.WriteString("；" + orElse(strings.Join(names, "、"), "不改项目") + "\n")
	}
	return out.String() + "\n" + notOrders, nil
}

func partText(p reg.Part, t protocol.Task) string {
	switch {
	case p.Dropped:
		return "不做了"
	case t.WaitsFor != nil:
		return (&heldError{*t.WaitsFor}).Error()
	case p.Column == protocol.ColumnNext:
		return "还没开始"
	case p.Column == protocol.ColumnNow:
		return "正在做"
	case p.Column == protocol.ColumnYou && p.Wait == protocol.WaitStopped:
		return "停在半路"
	case p.Column == protocol.ColumnYou && p.Wait == protocol.WaitTest:
		return "做好了，等用户试"
	case p.Column == protocol.ColumnYou:
		return "在等用户处理"
	case p.Column == protocol.ColumnFinished:
		return "做完了，等你检查"
	case p.Column == protocol.ColumnLater:
		return "暂时不做"
	}
	return "结束了"
}

func standText(w protocol.Work) string {
	if w.ArchivedAt != "" {
		return "已经归档"
	}
	switch w.Stand.Column {
	case protocol.WorkEnded:
		return "用户说没问题了"
	case protocol.WorkChecking:
		return "任务都做完了，等你检查；能试了，就在其中一件上写 ready，只写一次"
	case protocol.WorkEmpty:
		return "还没有任务"
	case protocol.WorkYou:
		if w.Stand.Wait == protocol.WaitTest {
			return "在等用户试"
		}
		return "有任务在等用户"
	}
	return fmt.Sprintf("%d 件在做，%d 件没开始，%d 件做完", w.Stand.Doing, w.Stand.Waiting, w.Stand.Done)
}

// worksOf lists the open works of a boss on this device, for a list of its tasks.
func (m *Manager) worksOf(ctx context.Context, me kin) string {
	if !me.bossy() || m.opt.Works == nil {
		return ""
	}
	list, err := m.Works(ctx, false)
	if err != nil {
		log.Printf("list the works for %s: %v", me.category, err)
		return ""
	}
	var b strings.Builder
	for _, w := range list.Works {
		if w.CategoryID != m.categoryOf(me) {
			continue
		}
		var names []string
		for _, p := range w.Places {
			names = append(names, p.Name)
		}
		fmt.Fprintf(&b, "- %s「%s」%s；项目 %s\n", w.ID, w.Title, standText(w), strings.Join(names, "、"))
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n工作（用 read_task 看里面的任务和文件夹）：\n" + b.String()
}

// worksLined are the works for which something waits in line here.
func (m *Manager) worksLined(ctx context.Context) []string {
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range todos {
		if id := linedWork(t); id != "" && t.State == protocol.TodoNext && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// workBrief is what the conversation of a work is told of it as it begins.
func (m *Manager) workBrief(t *task) string {
	l, ok := m.opt.Works.TalkOf(t.t.ID)
	if !ok {
		return ""
	}
	out := "# 这段对话只管工作「" + l.Title + "」（" + l.WorkID + "）\n" +
		"- 往里派任务用 start_in_work；任务的结果都回到这里。用户定了什么，用 change_work 记下。现在怎样，用 read_task 查 " + l.WorkID + "。\n" +
		"- 全好了，只在其中一件上写 ready，写清整个工作怎么试，用户只试一次；没全好时写不上。\n"
	if w, err := m.opt.Works.Get(l.WorkID); err == nil {
		out += recordText(w, "")
		for _, p := range w.Places {
			out += fmt.Sprintf("- 项目 %s：%s，%s\n", p.Name, hows[p.How], filepath.Clean(p.Dir))
		}
	}
	return out
}
