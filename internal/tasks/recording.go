package tasks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
)

// A boss puts down what is to be done on the device it lives on, also when only others have the project (decision 0279):
// then nobody has to be there for it, and it can wait in line like the rest. Which project it is goes by the same rules as
// everywhere (decision 0272), whose it is by what the user said of the project last.

// placeElsewhere is the project a boss calls want, which only other devices have. on says where that is.
func (m *Manager) placeElsewhere(me kin, want string) (place *protocol.TodoPlace, on string, err error) {
	far, _ := m.farSpots(me)
	key := ""
	var names []string
	for _, p := range far {
		if p.Hold == protocol.HoldNone || !p.called(want) {
			continue
		}
		k := orElse(farKey(p), p.device+"\n"+p.Path)
		if place != nil && k != key {
			return nil, "", &UserError{"有几个项目都叫 " + want + "，用 list_devices 看它们的路径，写完整的路径"}
		}
		if place == nil {
			key, place = k, &protocol.TodoPlace{Name: p.Name, Repo: p.Repo, RepoDir: p.RepoDir, DeviceID: p.device, Path: p.Path, Group: p.Group}
		}
		name := "「" + p.name + "」"
		if p.old != "" {
			name += "（" + p.old + "）"
		}
		names = append(names, name)
	}
	return place, strings.Join(names, "、"), nil
}

// ofPlace is whether a project another device has is one the boss of category looks after; noted is whether that boss put
// something down for it, which counts while the user has said nothing of the project.
func (m *Manager) ofPlace(category string, p protocol.TodoPlace, noted bool) bool {
	if category == "" || m.opt.Bosses == nil {
		return false
	}
	at := spot{BossProject: protocol.BossProject{Path: p.Path, Name: p.Name, Repo: p.Repo, RepoDir: p.RepoDir, Group: p.Group}, device: p.DeviceID}
	if hold, _, said := m.saidOf(category, at); said {
		return hold != protocol.HoldNone
	}
	if by := m.opt.Bosses.OfRepo(p.Repo); by != "" {
		return by == category
	}
	return noted
}

// hubPlace is p for the device that is to do something there. A folder in no repository is that one place.
func hubPlace(p protocol.TodoPlace) (place protocol.HubPlace, only string) {
	if p.Repo != "" && p.Group.Mode != protocol.GroupAlone {
		return protocol.HubPlace{Repo: p.Repo, RepoDir: p.RepoDir, Name: p.Name}, ""
	}
	return protocol.HubPlace{Repo: p.Repo, RepoDir: p.RepoDir, Name: p.Name, Path: p.Path}, p.DeviceID
}

// whereNow is p with the devices that have it.
func (m *Manager) whereNow(p protocol.TodoPlace) *protocol.TodoPlace {
	p.On, p.Away = nil, true
	if m.opt.Peers == nil {
		return &p
	}
	key := farKey(spot{BossProject: protocol.BossProject{Path: p.Path, Repo: p.Repo, RepoDir: p.RepoDir, Group: p.Group}, device: p.DeviceID})
	has := map[string]bool{p.DeviceID: true}
	m.toldMu.Lock()
	for _, by := range m.told {
		for device, said := range by {
			if slices.ContainsFunc(said.Projects, func(x protocol.BossProject) bool {
				return key != "" && farKey(spot{BossProject: x, device: device}) == key
			}) {
				has[device] = true
			}
		}
	}
	m.toldMu.Unlock()
	for _, d := range m.opt.Peers.List() {
		if has[d.Info.DeviceID] {
			p.On = append(p.On, d.Info.Name)
			p.Away = p.Away && !d.Online
		}
	}
	return &p
}

// onBoard are the things a device tells of when it lists its board, as every release since 0.1.6 writes them.
type onBoard struct {
	id, title string
	// refused is that the user does not want it done.
	refused bool
	// over is that it has ended in any way.
	over bool
}

var anyLine = regexp.MustCompile(`^- (todo_[0-9a-f]+)「(.*?)」(?:；(.*))?$`)

func listed(text string) (out []onBoard) {
	over := false
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		if name, ok := strings.CutPrefix(l, "## "); ok {
			over = name == "最近结束的"
			continue
		}
		if x := anyLine.FindStringSubmatch(l); x != nil {
			out = append(out, onBoard{x[1], x[2], over && slices.Contains(strings.Split(x[3], "；"), userDropped), over})
		}
	}
	return out
}

// putDownElsewhere refuses what the board of another device has already; unchecked says to the boss which could not be
// looked at. They hold nothing up.
func (m *Manager) putDownElsewhere(ctx context.Context, from protocol.Task, me kin, title string) (unchecked string, err error) {
	if m.opt.Peers == nil || !me.bossy() {
		return "", nil
	}
	category := m.categoryOf(me)
	open, closed := m.reachable(category)
	all := m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(from, me, category, ""), Request: protocol.AgentHubRequest{Action: protocol.HubTodos}})
	for _, r := range all {
		if r.err != nil {
			continue
		}
		on := "「" + r.from.Info.Name + "」"
		for _, x := range listed(r.Text) {
			switch {
			case !alike(x.title, title):
			case x.refused:
				return "", &UserError{fmt.Sprintf("用户说过不做「%s」，记在%s的任务板上。要重新提就直接问用户", x.title, on)}
			case !x.over:
				return "", &UserError{fmt.Sprintf("%s的任务板上已经有差不多的一件：%s「%s」。同一件事就用 change_todo 补充它，不同的事把标题写清楚些", on, x.id, x.title)}
			}
		}
	}
	var left []string
	for _, s := range unseen(all, closed) {
		if !strings.HasSuffix(s, m.notFor(category)) {
			left = append(left, s)
		}
	}
	if len(left) == 0 {
		return "", nil
	}
	return "没能核对别的设备的任务板上有没有同一件：" + strings.Join(left, "；") + "。", nil
}

// startElsewhere begins, because the user says so, something whose project other devices have: the boss that lives here
// gives it away, in what stands on the board unless it wrote more.
func (m *Manager) startElsewhere(ctx context.Context, t protocol.Todo) (protocol.Todo, error) {
	var c protocol.Category
	for _, x := range m.opt.Bosses.List() {
		if m.ofPlace(x.ID, *t.Place, t.CategoryID == x.ID) && (c.ID == "" || x.ID == t.CategoryID) {
			c = x
		}
	}
	id, me, ok := m.bossHere(c)
	if c.ID == "" || !ok {
		return protocol.Todo{}, &UserError{"「" + t.Place.Name + "」不在这台设备上，它的总管也不在这里。用“自己选设备和模型再开始”"}
	}
	from, err := m.Task(ctx, id)
	if err != nil {
		return protocol.Todo{}, err
	}
	start := protocol.KeptStart{Caller: m.callerOf(from, me, c.ID, ""), Request: protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: t.ID,
		Text: strings.TrimSpace(t.Title+"\n\n"+t.Text) + "\n\n动手前先看一遍：说得不够清楚，就先问用户，不要猜。"}}
	start.Caller.Mode = c.Ways.WorkerMode
	now, err := m.opt.Store.ChangeTodo(ctx, t.ID, t.Version, func(t *protocol.Todo) error {
		free := *t
		if err := takeable(&free, true); err != nil {
			return err
		}
		t.Ask = &protocol.TodoAsk{TaskID: id, Start: &start}
		return nil
	})
	if err != nil {
		return protocol.Todo{}, todoErr(err)
	}
	return m.startAsAsked(ctx, now)
}

// standIn finds, here or on another device, the thing that is done instead of another. The device it is on is only named
// when it is not here.
func (m *Manager) standIn(ctx context.Context, from protocol.Task, me kin, id string) (protocol.TodoRef, error) {
	notOne := &UserError{"取代它的要是任务板上另一件还算数的事"}
	var no *UserError
	t, err := m.visibleTodo(ctx, me, id)
	switch {
	case err == nil && t.State == protocol.TodoDropped:
		return protocol.TodoRef{}, notOne
	case err == nil:
		return protocol.TodoRef{ID: t.ID, Title: m.calledHere(ctx, t)}, nil
	case !errors.As(err, &no):
		return protocol.TodoRef{}, err
	case m.opt.Peers == nil:
		return protocol.TodoRef{}, err
	}
	d, title, err := m.far(ctx, from, me, id)
	if err != nil {
		return protocol.TodoRef{}, err
	}
	if d.Info.RefersTodos {
		cctx, cancel := context.WithTimeout(ctx, lookWait)
		defer cancel()
		ans, err := m.opt.Peers.Call(cctx, d.Info.DeviceID, protocol.HubCall{Caller: m.callerOf(from, me, m.categoryOf(me), ""),
			Handover: &protocol.TodoHandover{Ask: protocol.HandoverLook, TodoID: id}})
		if err != nil {
			return protocol.TodoRef{}, m.unreached(d, err)
		}
		if ans.Handover == nil || ans.Handover.Todo == nil || ans.Handover.Todo.State == protocol.TodoDropped {
			return protocol.TodoRef{}, notOne
		}
		title = ans.Handover.Todo.Title
	}
	return protocol.TodoRef{ID: id, Title: title, DeviceID: d.Info.DeviceID}, nil
}

// calledHere is what t is called: work that was given away without a title goes by its task's.
func (m *Manager) calledHere(ctx context.Context, t protocol.Todo) string {
	if t.Title == "" {
		if x, err := m.Task(ctx, t.TaskID); err == nil {
			return x.Title
		}
	}
	return t.Title
}

// replaceAnywhere marks, wherever each of the two is, that by is done instead of the thing with id.
func (m *Manager) replaceAnywhere(ctx context.Context, from protocol.Task, me kin, said string, req protocol.AgentHubRequest) (string, error) {
	if !me.bossy() {
		return "", &UserError{"一件事被别的取代，要由总管来标"}
	}
	if err := written(*req.Todo); err != nil {
		return "", err
	}
	id, by := req.TodoID, strings.TrimSpace(*req.Todo.ReplacedBy)
	if id == by {
		return "", &UserError{"取代它的要是任务板上另一件还算数的事"}
	}
	ref, err := m.standIn(ctx, from, me, by)
	if err != nil {
		return "", err
	}
	was, err := m.opt.Store.Todo(ctx, id)
	if err == nil || !errors.Is(err, store.ErrNoTodo) || m.opt.Peers == nil {
		if err == nil {
			was, err = m.visibleTodo(ctx, me, id)
		}
		if err != nil {
			return "", todoErr(err)
		}
		return m.replaceHere(ctx, from, me, was, ref, req.Todo.Note)
	}
	d, _, err := m.far(ctx, from, me, id)
	if err != nil {
		return "", err
	}
	c := protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, m.categoryOf(me), said), Request: req}
	if ref.DeviceID != d.Info.DeviceID {
		if !d.Info.RefersTodos {
			return "", &UserError{"「" + d.Info.Name + "」上的 Rift 是旧版，还不能标由别的设备上的事接着做，两件都留着。更新那台设备上的 Rift 以后再标"}
		}
		if ref.DeviceID == "" {
			ref.DeviceID = m.self()
		}
		c.Ref = &ref
	}
	cctx, cancel := context.WithTimeout(ctx, doWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(cctx, d.Info.DeviceID, c)
	if err != nil {
		return "", m.unreached(d, err)
	}
	return ans.Text, nil
}

// replaceFor is replaceHere for a boss on another device, which found what is done instead.
func (m *Manager) replaceFor(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest, by protocol.TodoRef) (string, error) {
	if req.Todo == nil || !me.bossy() || !todoID.MatchString(by.ID) || by.ID == req.TodoID || by.DeviceID == "" || by.DeviceID == m.self() {
		return "", &UserError{"请求格式不对"}
	}
	by.Title = clipped(m.hide(by.Title), todoTitle)
	if err := written(*req.Todo); err != nil {
		return "", err
	}
	was, err := m.visibleTodo(ctx, me, req.TodoID)
	if err != nil {
		return "", err
	}
	return m.replaceHere(ctx, from, me, was, by, req.Todo.Note)
}

func samePlace(p *protocol.TodoPlace, q protocol.TodoPlace) bool {
	if p == nil {
		return false
	}
	key := func(p protocol.TodoPlace) string {
		return orElse(farKey(spot{BossProject: protocol.BossProject{Path: p.Path, Repo: p.Repo, RepoDir: p.RepoDir, Group: p.Group}, device: p.DeviceID}), p.DeviceID+"\n"+p.Path)
	}
	return key(*p) == key(q)
}

// bossOfPlace is the category a project of another device belongs to, as far as that is known here.
func (m *Manager) bossOfPlace(p protocol.TodoPlace) string {
	if m.opt.Bosses == nil {
		return ""
	}
	for _, c := range m.opt.Bosses.List() {
		if m.ofPlace(c.ID, p, false) {
			return c.ID
		}
	}
	return ""
}
