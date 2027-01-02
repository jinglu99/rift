package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/boss"
	"rift/internal/protocol"
	"rift/internal/store"
)

// Peers are the account's other computers and servers (hub.Peers in production).
type Peers interface {
	List() []protocol.Device
	// Unlisted is whether there may be others than List says: rift-server has not been reached yet.
	Unlisted() bool
	// Call has a device do something; a *UserError is what it said no with, anything else means it was not reached.
	Call(ctx context.Context, device string, c protocol.HubCall) (protocol.HubAnswer, error)
	Report(ctx context.Context, device string, r protocol.HubReport) error
	// Image reads an image of a task there; ErrImageGone when it has none by that id.
	Image(ctx context.Context, device, task, id string) (name string, data []byte, err error)
}

const (
	// lookWait is how long devices that are only asked something may take.
	lookWait  = 5 * time.Second
	doWait    = 30 * time.Second
	startWait = 90 * time.Second
	// reportsKept is how long word for a device that does not come back is kept.
	reportsKept = 7 * 24 * time.Hour
	// callsKept is how long a call may be repeated without being done twice.
	callsKept = 10 * time.Minute
)

// reachable are the other devices work of a category may be on, and what to say of those that cannot be asked now.
func (m *Manager) reachable(category string) (open []protocol.Device, closed []string) {
	if m.opt.Peers == nil {
		return nil, nil
	}
	if m.opt.Peers.Unlisted() {
		return nil, []string{unlisted}
	}
	for _, d := range m.opt.Peers.List() {
		if why := m.shut(category, d); why != "" {
			closed = append(closed, "「"+d.Info.Name+"」"+why)
		} else {
			open = append(open, d)
		}
	}
	return open, closed
}

// unlisted is said in place of what the other devices have while it is not known which there are.
const unlisted = "还没连上服务端，不知道其他设备的情况。不要当成只有这一台设备，也不要因为没看到就再派一次"

// shut is why another device cannot be asked now about work of a category; empty when it can.
func (m *Manager) shut(category string, d protocol.Device) string {
	in := m.devicesOf(category)
	switch {
	case len(in) > 0 && !slices.Contains(in, d.Info.DeviceID):
		return m.notFor(category)
	case !d.Online:
		return "离线，看不到"
	case !d.Info.Hub:
		return "需要更新 Rift"
	case !d.Info.ModelLimits && m.limited(category):
		return "上的 Rift 太旧，不认识" + m.bossName(category) + "的模型名单，更新后才能用"
	}
	return ""
}

func (m *Manager) bossName(category string) string {
	c, _ := m.opt.Bosses.Get(category)
	return c.Ways.Name
}

func (m *Manager) notFor(category string) string {
	if m.opt.Bosses == nil {
		return "不能做这类事"
	}
	c, _ := m.opt.Bosses.Get(category)
	return "不能做「" + c.Ways.Name + "」的事"
}

func (m *Manager) callerOf(from protocol.Task, me kin, category, said string) protocol.HubCaller {
	return protocol.HubCaller{TaskID: from.ID, Title: from.Title, Role: me.role, CategoryID: category, Agent: from.Agent, Model: from.Model,
		ProviderID: from.ProviderID, Effort: from.Effort, Mode: from.PermissionMode, Said: said, Users: m.begunByUser(me), Merges: true}
}

type reply struct {
	from protocol.Device
	protocol.HubAnswer
	err error
}

// askAll asks all of devs at once and returns what each said, in their order.
func (m *Manager) askAll(ctx context.Context, devs []protocol.Device, c protocol.HubCall) []reply {
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	out := make([]reply, len(devs))
	var wg sync.WaitGroup
	for i, d := range devs {
		wg.Go(func() {
			out[i].from = d
			out[i].HubAnswer, out[i].err = m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
		})
	}
	wg.Wait()
	return out
}

// oldNoProject is how releases up to 0.1.8 begin to say that they have no such project; they go on to tell a boss that
// none is its own, which goes for that device only.
const (
	oldNoProject = "没有这个项目，或者它不归你管："
	noProject    = "那里没有这个项目，或者没把它归给同一个总管"
)

// noneThere is what a device said, without what an older one makes of having no such project.
func noneThere(msg string) string {
	if strings.HasPrefix(msg, oldNoProject) {
		return noProject
	}
	return msg
}

// elsewhere adds to what is here what the other devices answer to the same question.
func (m *Manager) elsewhere(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest, here string) string {
	category := m.categoryOf(me)
	open, closed := m.reachable(category)
	if len(open)+len(closed) == 0 {
		return here
	}
	c := protocol.HubCall{Caller: m.callerOf(from, me, category, "")}
	if req.Project != "" {
		// On other devices it may go by another name; one with an older Rift knows it only by that.
		place := m.placeCalled(me, req.Project)
		c.Place, req.Project = &place, place.Name
	}
	c.Request = req
	var b strings.Builder
	b.WriteString("# 这台设备\n" + strings.TrimSpace(here) + "\n")
	for _, r := range m.askAll(ctx, open, c) {
		fmt.Fprintf(&b, "\n# 「%s」\n", r.from.Info.Name)
		var no *UserError
		switch {
		case r.err == nil:
			b.WriteString(strings.TrimSpace(shorterFrom(r.from, req, r.HubAnswer)) + "\n")
			if r.Tools != nil && me.bossy() && me.device == "" && m.opt.Bosses != nil {
				m.hearTools(category, r.from.Info, r.Tools.Tools)
			}
		case errors.As(r.err, &no):
			b.WriteString(noneThere(no.Msg) + "\n")
		default:
			b.WriteString("没有回应，看不到\n")
		}
	}
	if len(closed) > 0 {
		b.WriteString("\n" + strings.Join(closed, "\n") + "\n")
	}
	return b.String()
}

// far is where a task or a thing on the board that is not here is, and what it is called.
func (m *Manager) far(ctx context.Context, from protocol.Task, me kin, id string) (device protocol.Device, title string, err error) {
	category, known := m.categoryOf(me), ""
	if a, ok, err := m.opt.Store.AwayTask(ctx, id); err == nil && ok {
		known, title = a.DeviceID, a.Title
	} else if id == me.parent {
		known = me.parentDevice
	}
	if known != "" {
		at := "它在「" + m.deviceName(known) + "」上，"
		for _, d := range m.opt.Peers.List() {
			if d.Info.DeviceID != known {
				continue
			}
			if why := m.shut(category, d); why != "" {
				return device, title, &UserError{at + "那台设备" + why}
			}
			return d, title, nil
		}
		if m.opt.Peers.Unlisted() {
			return device, title, &UserError{at + unlisted}
		}
		return device, title, &UserError{at + "那台设备已经不在账号里"}
	}
	open, closed := m.reachable(category)
	all := m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(from, me, category, ""), Find: id})
	for _, r := range all {
		if r.err == nil && r.Found {
			return r.from, r.Title, nil
		}
	}
	why := "没有找到 " + id + "，用 list_tasks 或 list_todos 看看有哪些"
	if left := unseen(all, closed); len(left) > 0 {
		why += "。有设备没问到，不等于没有：" + strings.Join(left, "；")
	}
	return device, "", &UserError{why}
}

// unreached words an error of a call for the agent.
func (m *Manager) unreached(d protocol.Device, err error) error {
	var no *UserError
	if errors.As(err, &no) {
		return &UserError{"「" + d.Info.Name + "」：" + no.Msg}
	}
	log.Printf("call %s: %v", d.Info.DeviceID, err)
	return &UserError{"「" + d.Info.Name + "」没有回应，稍后再试"}
}

// farDo has the device of a task or a thing on the board that is not here do what was asked.
func (m *Manager) farDo(ctx context.Context, from protocol.Task, me kin, said, id string, req protocol.AgentHubRequest) (string, error) {
	d, title, err := m.far(ctx, from, me, id)
	if err != nil {
		return "", err
	}
	// Until 0.1.9 only a boss could take back what it wrote.
	deaf := req.Action == protocol.HubMessage && !d.Info.Merges && (!me.bossy() || !d.Info.Steers)
	if deaf && onlyTakesBack(req) {
		return "", &UserError{"没有撤回：「" + d.Info.Name + "」上的 Rift 是旧版，不能替你撤回。请用户在那个任务里撤回排着的那条，或者更新那台设备上的 Rift"}
	}
	c := protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, m.categoryOf(me), said), Request: req}
	c.Request.Withdraw = req.Withdraw && !deaf
	if req.Action == protocol.HubAsk {
		who := protocol.MessageFrom{TaskID: id, Title: orElse(title, id), Kind: protocol.MessageAnswer, DeviceID: d.Info.DeviceID}
		m.pumps.Go(func() {
			ctx, cancel := context.WithTimeout(m.cloneCtx, m.opt.SideTimeout)
			defer cancel()
			ans, err := m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
			if !m.closing.Load() {
				m.answered(from.ID, who, strings.TrimSpace(req.Text), ans.Text, err)
			}
		})
		return "已转给「" + who.Title + "」（在「" + d.Info.Name + "」上），它的回答会直接显示给用户，不用你转述。现在可以结束这一轮。", nil
	}
	wait := doWait
	if req.Action == protocol.HubMessage {
		// Longer than it takes to give up a connection that broke (decision 0244): the second try goes over a new one.
		wait = startWait
	}
	call := func() (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		return m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	}
	ans, err := call()
	var no *UserError
	if err != nil && !errors.As(err, &no) && req.Action == protocol.HubMessage {
		// It may have arrived all the same; the same call again is not done twice.
		if ans, err = call(); err != nil && !errors.As(err, &no) {
			log.Printf("write to a task on %s: %v", d.Info.DeviceID, err)
			return "", &UserError{"「" + d.Info.Name + "」没有回应，不确定送到了没有，先不要重发。等它连上后用 read_task 看：最近说的是这条，或者写着还有消息排着，就是送到了；都没有再发一次"}
		}
	}
	if err != nil {
		return "", m.unreached(d, err)
	}
	if req.Action == protocol.HubMessage && ans.Text == oldQueued {
		ans.Text += "不过「" + d.Info.Name + "」上的 Rift 是旧版，分不清它是在做还是已经停下：停下的话它不会自己接着做。先用 read_task 看看；停着就请用户在那个任务里说一句“继续”，或者更新那台设备上的 Rift。"
	}
	if deaf && req.Steer && me.bossy() {
		ans.Text += "「" + d.Info.Name + "」上的 Rift 是旧版，不能立即插话，这条是按排队发的。"
	}
	if deaf && req.Withdraw {
		ans.Text += "「" + d.Info.Name + "」上的 Rift 是旧版，没有撤回：你更早发的要是还排着，它会先看到那些。"
	}
	if req.Withdraw && !deaf && !d.Info.Merges && !onlyTakesBack(req) && strings.Contains(ans.Text, "已撤回") {
		ans.Text += "「" + d.Info.Name + "」上的 Rift 是旧版，撤回的那几条里用户的原话和图没有自动带过去：还有用的，再发一条补上。"
	}
	if req.Action == protocol.HubMessage && !d.Info.TellsAskers && !onlyTakesBack(req) {
		if a, ok, err := m.opt.Store.AwayTask(ctx, id); err == nil && ok && a.ParentID != from.ID {
			ans.Text += "「" + d.Info.Name + "」上的 Rift 是旧版，结果会回到最早派出它的那段对话，不回这里：告诉用户去那里看，或者更新那台设备上的 Rift。"
		}
	}
	if req.Action == protocol.HubMessage && !ans.Held && !onlyTakesBack(req) {
		if err := m.busyAway(ctx, id); err != nil {
			return "", err
		}
	}
	if req.Action == protocol.HubRead {
		text, missed := m.bring(ctx, from.ID, protocol.MessageFrom{TaskID: id, DeviceID: d.Info.DeviceID}, shorterFrom(d, req, ans))
		if missed != nil {
			text += "\n\n里面有图没取到，不是没有图：" + missed.Error() + "。之后再读一次"
		}
		return text, nil
	}
	return ans.Text + leftBehind(d, len(req.Images), ans.Images), nil
}

// deviceCalled finds a device by what an agent calls it; here is whether it is this one.
func (m *Manager) deviceCalled(name string) (id string, here bool, err error) {
	name = strings.Trim(strings.TrimSpace(name), "「」")
	if self := m.self(); name == "这台设备" || name == "这台" || self != "" && (name == self || strings.EqualFold(name, m.deviceName(self))) {
		return self, true, nil
	}
	var found, names []string
	if m.opt.Peers != nil {
		for _, d := range m.opt.Peers.List() {
			names = append(names, d.Info.Name)
			if d.Info.DeviceID == name || strings.EqualFold(d.Info.Name, name) {
				found = append(found, d.Info.DeviceID)
			}
		}
	}
	switch len(found) {
	case 1:
		return found[0], false, nil
	case 0:
		if m.opt.Peers != nil && m.opt.Peers.Unlisted() {
			return "", false, &UserError{"还没连上服务端，找不到「" + name + "」。先不要派到别处，等连上再试"}
		}
		return "", false, &UserError{"没有这台设备：" + name + "。其他设备有：" + orElse(strings.Join(names, "、"), "没有")}
	}
	return "", false, &UserError{"有几台设备都叫这个名字，请写编号：" + strings.Join(found, "、")}
}

// sendAway gives work to the device among the others that can do it and has the least to do; only is the one it has to
// be, if any, and here says what keeps this one from it. Caller holds m.handMu.
func (m *Manager) sendAway(ctx context.Context, from protocol.Task, me kin, said string, place protocol.HubPlace, mode protocol.PermissionMode, only, here string, req protocol.AgentHubRequest) (string, error) {
	category := m.categoryOf(me)
	open, closed := m.reachable(category)
	var whys []string
	if here != "" {
		whys = append(whys, "这台设备："+here)
	}
	if only != "" {
		open = slices.DeleteFunc(open, func(d protocol.Device) bool { return d.Info.DeviceID != only })
		if len(open) == 0 {
			closed = slices.DeleteFunc(closed, func(s string) bool { return !strings.HasPrefix(s, "「"+m.deviceName(only)+"」") })
		} else {
			closed = nil
		}
	}
	// How a boss has its work done goes for all devices; what the user allowed one task is for this one only.
	if !me.bossy() {
		mode = boss.Stricter(mode, protocol.PermissionAuto)
	}
	from.PermissionMode = mode
	req.Device, req.Project = "", ""
	// What is on the board here is looked after where it is done; what is on that of the other device stays there.
	todo, moved := req.TodoID, false
	if todo != "" {
		var no *UserError
		t, err := m.visibleTodo(ctx, me, todo)
		if err != nil && !errors.As(err, &no) {
			return "", err
		}
		if moved = err == nil; moved {
			req.TodoID, req.Title, req.OffBoard = "", t.Title, false
			if goesWhole(t) {
				var old []string
				open, old = takers(open)
				whys = append(whys, old...)
			}
		}
	}
	c := protocol.HubCall{Caller: m.callerOf(from, me, category, said), Check: true, Place: &place, Request: req}
	var best *reply
	all := m.askAll(ctx, open, c)
	for i, r := range all {
		var no *UserError
		switch {
		case errors.As(r.err, &no):
			whys = append(whys, "「"+r.from.Info.Name+"」"+no.Msg)
		case r.err != nil:
			whys = append(whys, "「"+r.from.Info.Name+"」没有回应")
		case r.Why != "":
			whys = append(whys, "「"+r.from.Info.Name+"」"+noneThere(r.Why))
		case best == nil || r.Busy < best.Busy:
			best = &all[i]
		}
	}
	if best == nil {
		text := "没有设备能做这件事，没有派出：\n- " + strings.Join(append(whys, closed...), "\n- ")
		if len(req.Needs) > 0 {
			text += "\n缺技能或 MCP 时，可以用 copy_extension 从有它的设备复制过去（会先问用户）；缺别的，告诉用户。"
		}
		return "", &UserError{text}
	}
	d := best.from
	if moved && d.Info.MovesTodos {
		return m.moveAway(ctx, from, d, c, todo)
	}
	placed := func(string) {}
	if moved {
		t, done, err := m.holdTodo(ctx, todo, false)
		if err != nil {
			return "", err
		}
		placed = done
		req.Text += "\n\n## 任务板上的这件事\n" + todoText1(t) + m.settledTalk(ctx, todo)
		req.Title = t.Title
	} else if !me.bossy() {
		req.Title = ""
	}
	c.ID, c.Check, c.Request = "call_"+randHex(12), false, req
	start := func() (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, startWait)
		defer cancel()
		return m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	}
	if req.NewID != "" {
		if err := m.asksThere(ctx, req.NewID, d.Info.DeviceID); err != nil {
			placed("")
			return "", err
		}
	}
	ans, err := start()
	var no *UserError
	if err != nil && !errors.As(err, &no) {
		// It may have been done all the same; the same call again is not done twice.
		ans, err = start()
	}
	if err != nil {
		placed("")
		if !errors.As(err, &no) {
			log.Printf("start a task on %s: %v", d.Info.DeviceID, err)
			if req.NewID != "" {
				return "", &unsureError{&UserError{"「" + d.Info.Name + "」没有回应，还不知道开始了没有"}}
			}
			return "", &UserError{"「" + d.Info.Name + "」没有回应，不确定派成了没有。先用 list_tasks 看看，没有再派一次"}
		}
		return "", m.unreached(d, err)
	}
	if err := m.opt.Store.PutAway(ctx, store.Away{TaskID: ans.TaskID, ParentID: from.ID, DeviceID: d.Info.DeviceID, Title: ans.Title}); err != nil {
		return "", err
	}
	m.waitsAway(d.Info.DeviceID, -1, []string{ans.TaskID}, ans.AtWait)
	if moved {
		if err := m.DeleteTodo(ctx, todo); err != nil {
			log.Printf("drop %s, which is on another device now: %v", todo, err)
		}
		ans.Text += "「" + d.Info.Name + "」上的 Rift 是旧版，任务板上只带过去了标题，说明和原因写在给它的要求里。"
	}
	return ans.Text + leftBehind(d, len(req.Images), ans.Images), nil
}

// HubCall does for a task on another of the account's devices what its agent asked for. What that device says of the
// task is checked against the rules here: it may know them differently.
func (m *Manager) HubCall(ctx context.Context, device string, c protocol.HubCall) (ans protocol.HubAnswer, err error) {
	defer func() {
		keys := m.hidden()
		for _, s := range []*string{&ans.Text, &ans.Title, &ans.Why, &ans.Taken} {
			out, _, _ := keys.Replace([]byte(*s), true, stars)
			*s = string(out)
		}
		for i, p := range ans.Projects {
			for _, s := range []*string{&p.Path, &p.Name} {
				out, _, _ := keys.Replace([]byte(*s), true, stars)
				*s = string(out)
			}
			ans.Projects[i] = p
		}
		for i, x := range ans.Memories {
			for _, s := range []*string{&x.Title, &x.Summary, &x.Body} {
				out, _, _ := keys.Replace([]byte(*s), true, stars)
				*s = string(out)
			}
			ans.Memories[i] = x
		}
	}()
	var none protocol.HubAnswer
	w := c.Caller
	if device == "" || w.TaskID == "" || !w.Mode.Valid() {
		return none, &UserError{"请求格式不对"}
	}
	if len(c.AtWork) > 0 {
		// Before the rules of a boss: which of these are at work tells nothing else, and must not depend on them.
		at, waits, err := m.atWorkOf(ctx, c.AtWork)
		return protocol.HubAnswer{AtWork: at, AtWait: waits}, err
	}
	if c.Cleaned != nil {
		return none, m.sayJob(ctx, *c.Cleaned, device)
	}
	// The device that asks hides only the keys it has itself.
	c.Request = m.hideRequest(c.Request)
	from := protocol.Task{ID: w.TaskID, Title: w.Title, Role: w.Role, Agent: w.Agent, Model: w.Model, ProviderID: w.ProviderID, Effort: w.Effort, PermissionMode: w.Mode}
	me := kin{owner: true, role: w.Role, category: w.CategoryID, device: device, users: w.Users && !w.Role.Bossy(), merges: w.Merges}
	if w.CategoryID != "" {
		var cat protocol.Category
		ok := false
		if m.opt.Bosses != nil {
			cat, ok = m.opt.Bosses.Get(w.CategoryID)
		}
		switch {
		case !ok:
			return none, &UserError{"两台设备的总管设置还没有核对好，稍后再试"}
		case len(cat.Devices) > 0 && !slices.Contains(cat.Devices, device):
			return none, &UserError{"那台设备不能接触「" + cat.Ways.Name + "」的事"}
		}
		if err := m.outside(w.CategoryID, "", ""); err != nil {
			return none, err
		}
		if cat.Models != nil && cat.Models.On && !me.users && !m.keepsLimits(device) {
			return none, &UserError{"那台设备上的 Rift 太旧，不认识「" + cat.Ways.Name + "」的模型名单，更新后再试"}
		}
	}
	if h := c.Handover; h != nil && h.Ask != protocol.HandoverMove {
		return m.handover(ctx, me, c.Caller.Said, *h)
	}
	if c.Find != "" {
		return m.hasHere(ctx, me, c.Find), nil
	}
	if len(c.Read) > 0 {
		heard, err := m.heardFor(ctx, device, w.CategoryID, c.Read)
		return protocol.HubAnswer{Read: heard}, err
	}
	if c.Projects {
		if !me.bossy() || w.CategoryID == "" {
			return none, &UserError{"只有总管能查这台设备上归它管的项目"}
		}
		return protocol.HubAnswer{Projects: m.projectsHere(w.CategoryID, true)}, nil
	}
	if c.Request.Action == protocol.HubMakeProject && (!me.bossy() || w.CategoryID == "") {
		return none, &UserError{"只有总管能新建项目"}
	}
	if c.Check && c.Request.Action == protocol.HubMakeProject {
		want, err := cleanNewProject(c.Request.NewProject)
		if err != nil {
			return none, err
		}
		if ans.Taken = m.nameTaken(w.CategoryID, want); ans.Taken != "" {
			return ans, nil
		}
		plan, err := m.planHere(w.CategoryID, want)
		if err != nil {
			ans.Why = reason(err, "没能查清能不能新建")
			return ans, nil
		}
		ans.Project = &plan
		return ans, nil
	}
	if c.Check && c.Request.Action == protocol.HubMakeWork && c.Request.Work != nil {
		return m.makeWorkFor(ctx, me, *c.Request.Work, true)
	}
	if c.Check {
		ans := none
		var err error
		if ans.Busy, err = m.atWork(ctx); err != nil {
			return none, err
		}
		if _, err := m.placeFor(ctx, me, c); err != nil {
			ans.Why = err.Error()
		} else {
			ans.Why = m.refusesFar(ctx, from, me, c.Request)
		}
		return ans, nil
	}
	switch c.Request.Action {
	case protocol.HubStart, protocol.HubStartInWork, protocol.HubMakeWork, protocol.HubMessage, protocol.HubCopy, protocol.HubMakeProject:
		if c.ID == "" {
			return none, &UserError{"请求格式不对"}
		}
		return m.onceOnly(device+" "+c.ID, func() (protocol.HubAnswer, error) {
			// The device that asked may be cut off; it asks again for what came of it.
			return m.farCalled(context.WithoutCancel(ctx), from, me, c)
		})
	}
	return m.farCalled(seenThrough(ctx, c.Request.Action), from, me, c)
}

func (m *Manager) farCalled(ctx context.Context, from protocol.Task, me kin, c protocol.HubCall) (ans protocol.HubAnswer, err error) {
	req := c.Request
	// Only these answer in short: the one that asks does it by itself for all others.
	ans.Brief = req.Brief && (req.Action == protocol.HubList || req.Action == protocol.HubTodos || req.Action == protocol.HubRead)
	if req.Project != "" && c.Place != nil && (req.Action == protocol.HubList || req.Action == protocol.HubTodos) {
		if dir, err := m.placeHere(me, *c.Place); err == nil {
			req.Project = dir
		} else if len(matching(req.Project, m.reach(me))) == 0 {
			return ans, err
		}
	}
	switch req.Action {
	case protocol.HubList:
		// The project is one of the other device's; what is not here has no tasks here.
		if ans.Text, err = m.hubListHere(ctx, from, me, req); err == nil {
			ans.Text += m.worksOf(ctx, me)
		}
	case protocol.HubMakeWork:
		if req.Work == nil {
			return ans, &UserError{"请求格式不对"}
		}
		return m.makeWorkFor(ctx, me, *req.Work, false)
	case protocol.HubChangeWork:
		if ans.Text, err = m.hubChangeWork(ctx, from, me, false, nil, req); err != nil {
			return ans, err
		}
		w, werr := m.Work(ctx, req.Work.ID)
		ans.Work, err = &w, werr
	case protocol.HubRead:
		if workID.MatchString(req.TaskID) {
			ans.Text, err = m.readWork(ctx, from, me, req.TaskID)
			return ans, err
		}
		ans.Text, err = m.hubRead(ctx, me, req)
	case protocol.HubMessage:
		ans.Text, ans.Held, err = m.hubWrite(ctx, from, me, c.Caller.Said, req)
		ans.Images = m.taken(ctx, req.TaskID, req.Images)
	case protocol.HubStop:
		ans.Text, err = m.hubStop(ctx, from, me, req.TaskID)
	case protocol.HubTodos:
		ans.Text, err = m.hubTodosHere(ctx, me, req)
	case protocol.HubTodoChange:
		if c.Words != nil {
			ans.Title, err = m.settleHere(ctx, from, me, req.TodoID, req.Todo, *c.Words)
			return ans, err
		}
		if c.Ref != nil {
			ans.Text, err = m.replaceFor(ctx, from, me, req, *c.Ref)
			return ans, err
		}
		ans.Text, err = m.hubTodoChange(ctx, from, me, req.TodoID, req.Todo, c.WorksLined)
	case protocol.HubDevices:
		tools := m.tools(ctx)
		ans.Tools, ans.Text = &tools, m.describeHere(ctx, me, req.Query)
	case protocol.HubClean:
		ans.Text, err = m.hubCleanHere(ctx, me, req)
	case protocol.HubMemory:
		ans, err = m.memoryAsked(ctx, me.device, me, c)
	case protocol.HubMakeProject:
		want, werr := cleanNewProject(req.NewProject)
		if werr != nil {
			return ans, werr
		}
		plan, merr := m.makeHere(ctx, me.category, want)
		if merr != nil {
			return ans, merr
		}
		ans.Project = &plan
	case protocol.HubCopy:
		ans.Text, err = m.copyHere(ctx, c.FromDeviceID, c.ExtensionID)
	case protocol.HubAsk:
		if _, err = m.ownersTask(ctx, me, req.TaskID); err != nil {
			return ans, err
		}
		if err = m.mayAskOf(ctx, me, req); err != nil {
			return ans, err
		}
		answer, free, _, aerr := m.answerer(ctx, req.TaskID, strings.TrimSpace(req.Text))
		if aerr != nil {
			return ans, aerr
		}
		defer free()
		ans.Text, err = answer(ctx)
	case protocol.HubStart, protocol.HubStartInWork:
		dir, perr := m.placeFor(ctx, me, c)
		if perr != nil {
			return ans, perr
		}
		if todo, terr := m.visibleTodo(ctx, me, req.TodoID); terr == nil && me.bossy() {
			if err := m.mayTakeUp(ctx, todo, c.Caller.Said); err != nil {
				return ans, err
			}
		}
		if why := m.refusesFar(ctx, from, me, req); why != "" {
			return ans, &UserError{why}
		}
		from.PermissionMode = m.farMode(c.Caller, me)
		var child protocol.Task
		var serr error
		if c.Handover != nil {
			child, serr = m.startMoved(ctx, from, me, dir, c)
		} else {
			child, serr = m.startHere(ctx, from, me, dir, from.PermissionMode, c.Caller.Said, req)
		}
		if serr != nil {
			return ans, serr
		}
		if ans.Images, err = m.opt.Store.AttachmentCount(ctx, child.ID); err != nil {
			return ans, err
		}
		if m.opt.Works.WaitOf(child.ID) != nil {
			ans.AtWait = []string{child.ID}
		}
		ans.TaskID, ans.Title, ans.Text = child.ID, child.Title, handedText(child, m.deviceName(m.self()))+m.waitNote(ctx, child.ID)
		if child.PermissionMode != c.Caller.Mode {
			ans.Text += "它的权限是「" + modeNames[child.PermissionMode] + "」，比这里设的严：那台设备上存的设置更严，或者还没核对到你是这里的总管。要批准的会照常问用户。"
		}
	default:
		return ans, &UserError{"这件事不能跨设备做"}
	}
	return ans, err
}

// refusesFar is refuses for work from another device, which may not have looked at the board here.
func (m *Manager) refusesFar(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) string {
	if me.bossy() && req.TodoID == "" {
		if err := m.notAround(ctx, me, req); err != nil {
			return err.Error()
		}
	}
	return m.refuses(ctx, from, me, req)
}

var modeNames = map[protocol.PermissionMode]string{protocol.PermissionAsk: "每次询问", protocol.PermissionAuto: "自动"}

// farMode is what work from another device may do here without asking: what its boss was set to, unless the setting is
// stricter here. Anyone but the boss this device knows to be over there gets no more than auto (decision 0219).
func (m *Manager) farMode(w protocol.HubCaller, me kin) protocol.PermissionMode {
	if me.bossy() && m.opt.Bosses != nil {
		c, ok := m.opt.Bosses.Get(w.CategoryID)
		if ok && slices.ContainsFunc(c.Bosses, func(b protocol.BossAt) bool {
			return b.DeviceID == me.device && (w.Role == protocol.RoleBossChat || b.TaskID == w.TaskID)
		}) {
			return boss.Stricter(w.Mode, c.Ways.WorkerMode)
		}
	}
	return boss.Stricter(w.Mode, protocol.PermissionAuto)
}

// placeFor is the project here that a start from another device is for: that of the thing on the board, or the one it
// names.
func (m *Manager) placeFor(ctx context.Context, me kin, c protocol.HubCall) (string, error) {
	if id, _ := trapped(c.Request); id != "" || c.Request.Action == protocol.HubStartInWork {
		req := c.Request
		at, err := m.spotOf(ctx, me, &req)
		if err == nil && (at == nil || at.device != "") {
			err = &UserError{"这台设备上没有这个工作"}
		}
		if err != nil {
			return "", err
		}
		return at.place.Project, nil
	}
	if c.Request.TodoID != "" {
		if t, err := m.visibleTodo(ctx, me, c.Request.TodoID); err == nil && t.Project != "" {
			return t.Project, nil
		}
	}
	if c.Place == nil {
		return "", &UserError{"请求格式不对"}
	}
	return m.placeHere(me, *c.Place)
}

func (m *Manager) hasHere(ctx context.Context, me kin, id string) protocol.HubAnswer {
	if t, err := m.ownersTask(ctx, me, id); err == nil {
		return protocol.HubAnswer{Found: true, Title: t.Title}
	}
	if w, err := m.opt.Works.Get(id); err == nil && m.seesWork(me, w) == nil {
		shown, err := m.Work(ctx, id)
		return protocol.HubAnswer{Found: err == nil, Title: w.Title, Work: &shown}
	}
	if t, err := m.visibleTodo(ctx, me, id); err == nil {
		return protocol.HubAnswer{Found: true, Title: m.thingOf(ctx, t).title, TaskID: t.TaskID, ReplaceAsk: t.ReplaceAsk}
	}
	return protocol.HubAnswer{}
}

// called is a call of another device, being done or done.
type called struct {
	done chan struct{}
	at   time.Time
	ans  protocol.HubAnswer
	err  error
}

func (m *Manager) onceOnly(key string, do func() (protocol.HubAnswer, error)) (protocol.HubAnswer, error) {
	m.callMu.Lock()
	for k, c := range m.calls {
		if m.now().Sub(c.at) > callsKept {
			delete(m.calls, k)
		}
	}
	if c := m.calls[key]; c != nil {
		m.callMu.Unlock()
		<-c.done
		return c.ans, c.err
	}
	c := &called{done: make(chan struct{}), at: m.now()}
	m.calls[key] = c
	m.callMu.Unlock()
	defer close(c.done)
	c.ans, c.err = do()
	return c.ans, c.err
}

// hubDevices tells the agent what each device has.
func (m *Manager) hubDevices(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) string {
	var wg sync.WaitGroup
	if me.bossy() {
		wg.Go(func() { m.askProjects(ctx, me.category, 0) })
	}
	text := m.elsewhere(ctx, from, me, req, m.describeHere(ctx, me, req.Query))
	wg.Wait()
	if !me.bossy() || me.device != "" || m.opt.Bosses == nil || m.opt.Peers == nil {
		return text
	}
	for _, d := range m.opt.Peers.List() {
		text += m.describeAway(me, d, req.Query)
	}
	return text
}

// describeAway is describeHere for a device that cannot say so itself now, as far as it said so to this boss before.
func (m *Manager) describeAway(me kin, d protocol.Device, query string) string {
	if in := m.devicesOf(me.category); len(in) > 0 && !slices.Contains(in, d.Info.DeviceID) {
		return ""
	}
	mine, free, stale := []string{}, []string{}, !d.Online
	far, _ := m.farSpots(me)
	for _, p := range far {
		if p.device != d.Info.DeviceID || p.old == "" {
			continue
		}
		if stale = true; p.Hold == protocol.HoldNone {
			free = append(free, p.Name)
		} else {
			mine = append(mine, p.Name)
		}
	}
	if !stale {
		return ""
	}
	m.toldMu.Lock()
	last := m.told[me.category][d.Info.DeviceID]
	m.toldMu.Unlock()
	at := last.At
	if at.IsZero() {
		at = last.ToolsAt
	}
	if at.IsZero() {
		// Since riftd began it was there, but could not tell this much.
		if at, _ = time.Parse(time.RFC3339, d.LastSeen); at.IsZero() {
			return ""
		}
	}
	const when = "2006-01-02 15:04"
	var b strings.Builder
	fmt.Fprintf(&b, "\n# 「%s」上次的情况\n这是 %s 知道的，可能不是最新，要用之前等它连上再查一次\n", d.Info.Name, at.Local().Format(when))
	fmt.Fprintf(&b, "Rift %s，系统 %s\n", orElse(orElse(d.Info.RiftdVersion, last.Rift), "版本不清楚"), orElse(d.Info.Platform, "不清楚"))
	if !last.At.IsZero() {
		fmt.Fprintf(&b, "归你管的项目：%s\n", orElse(strings.Join(mine, "、"), "没有"))
		if len(free) > 0 {
			fmt.Fprintf(&b, "没有总管的项目：%s\n", strings.Join(free, "、"))
		}
	}
	if last.ToolsAt.IsZero() {
		b.WriteString("不知道它有哪些技能、MCP 和命令\n")
		return b.String()
	}
	if at.Sub(last.ToolsAt).Abs() > time.Hour {
		fmt.Fprintf(&b, "下面这些是 %s 知道的\n", last.ToolsAt.Local().Format(when))
	}
	b.WriteString(m.describeTools(last.Tools, me.category, query))
	return b.String()
}

// hubCopy gives a device a skill or an MCP server that another has, which the user has just approved.
func (m *Manager) hubCopy(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	kind, name, _ := strings.Cut(strings.TrimSpace(req.Extension), ":")
	if kind != string(protocol.ToolSkill) && kind != string(protocol.ToolMCP) || name == "" {
		return "", &UserError{"extension 要写成 skill:名字 或 mcp:名字"}
	}
	category := m.categoryOf(me)
	to, here, err := m.deviceCalled(req.Device)
	if err != nil {
		return "", err
	}
	open, closed := m.reachable(category)
	find := func(list []protocol.DeviceTool) string {
		for _, t := range list {
			if string(t.Kind) == kind && strings.EqualFold(t.Name, name) && t.ID != "" && !m.others(t, category) {
				name = t.Name
				return t.ID
			}
		}
		return ""
	}
	source, id := "", ""
	if !here {
		if id = find(m.tools(ctx).Tools); id != "" {
			source = m.self()
		}
	}
	var all []reply
	if id == "" {
		all = m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(from, me, category, ""), Request: protocol.AgentHubRequest{Action: protocol.HubDevices}})
		for _, r := range all {
			if r.err == nil && r.Tools != nil && r.from.Info.DeviceID != to {
				if id = find(r.Tools.Tools); id != "" {
					source = r.from.Info.DeviceID
					break
				}
			}
		}
	}
	if id == "" {
		why := "没有哪台连得上的设备能给出 " + req.Extension + "。只有 Rift 库里的能复制，Agent 自己装的不能"
		if left := unseen(all, closed); len(left) > 0 {
			why += "。有设备没问到，不等于没有：" + strings.Join(left, "；")
		}
		return "", &UserError{why}
	}
	if err := m.MayCopy(protocol.ExtensionKind(kind), name, to); err != nil {
		return "", err
	}
	if here {
		return m.copyHere(ctx, source, id)
	}
	i := slices.IndexFunc(open, func(d protocol.Device) bool { return d.Info.DeviceID == to })
	if i < 0 {
		return "", &UserError{"现在连不上「" + m.deviceName(to) + "」，或者它不能做你这个总管的事"}
	}
	ctx, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(ctx, to, protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, category, ""), FromDeviceID: source, ExtensionID: id,
		Request: protocol.AgentHubRequest{Action: protocol.HubCopy}})
	if err != nil {
		return "", m.unreached(open[i], err)
	}
	return ans.Text, nil
}

func (m *Manager) copyHere(ctx context.Context, source, id string) (string, error) {
	if m.opt.CopyExtension == nil {
		return "", &UserError{"这台设备不能接收技能和 MCP"}
	}
	name, err := m.opt.CopyExtension(ctx, source, id)
	if err != nil {
		return "", &UserError{"没有复制成：" + err.Error()}
	}
	return "已把 " + name + " 复制到「" + m.deviceName(m.self()) + "」，之后开始的任务能用。它可能还需要登录或安装别的程序，不能用时把原因告诉用户。", nil
}

// TakeReport takes word from another device on work that a task here gave to it.
func (m *Manager) TakeReport(ctx context.Context, device string, r protocol.HubReport) error {
	if r.From.Answer == nil {
		// The device it comes from hides only the keys it has itself. An answer is the user's own.
		r.Text = m.hide(r.Text)
	}
	if device != "" && r.ID != "" && bossWord(r.From.Kind) {
		r.From.DeviceID = orElse(r.From.DeviceID, device)
		return m.takeBossWord(ctx, r)
	}
	if r.From.Answer != nil {
		return m.takeAnswer(ctx, device, r)
	}
	if device == "" || r.ID == "" || r.From.TaskID == "" || kindWords[r.From.Kind] == "" {
		return &UserError{"请求格式不对"}
	}
	// A boss that handed over passes on word of work on yet another device.
	r.From.DeviceID = orElse(r.From.DeviceID, device)
	to, giver, err := m.takenBy(ctx, device, r)
	if err != nil {
		return err
	}
	if giver != r.ParentTaskID && r.From.AskedBy == "" && m.isTalk(r.ParentTaskID) {
		r.From.AskedBy = r.ParentTaskID
	}
	if to == "" && m.hasReport(ctx, giver, r.From) {
		return nil
	}
	if to != "" {
		if err := m.opt.Store.PassOn(ctx, r.ID, to, giver, r.From, clipped(r.Text, reportLen)); err != nil {
			return err
		}
		m.pumps.Go(func() { m.sendOut(context.Background()) })
		return nil
	}
	defer m.fillSoon()
	m.mayHaveBegun(device)
	// Before its place is free: see cameToRest.
	m.endedAway(ctx, giver, r)
	if r.From.Kind == protocol.MessageCut {
		parent, err := m.opt.Store.TakeCut(ctx, r.ID, giver, r.From)
		if err == nil && parent != "" {
			m.noteCut(ctx, parent, r.From)
		}
		return err
	}
	parent, err := m.opt.Store.Take(ctx, r.ID, giver, r.From, clipped(r.Text, reportLen))
	if err != nil {
		return err
	}
	if parent != "" {
		m.aside(ctx, parent, r.From)
		m.rested(parent)
	}
	return nil
}

// Seen runs whenever this device saw the others anew: it sends what waits for them, and tells whoever gave work to one
// that has left the account.
func (m *Manager) Seen(ctx context.Context) {
	m.FollowProjects()
	m.survey()
	m.sendOut(ctx)
	m.awaySoon()
	if m.opt.Peers == nil || m.self() == "" {
		return
	}
	m.sawOthers()
	away, err := m.opt.Store.AwayAtWork(ctx)
	if err != nil {
		log.Printf("work on other devices: %v", err)
		return
	}
	var there []string
	for _, d := range m.opt.Peers.List() {
		there = append(there, d.Info.DeviceID)
	}
	for _, a := range away {
		if slices.Contains(there, a.DeviceID) {
			continue
		}
		r := protocol.HubReport{ID: "gone_" + a.TaskID, ParentTaskID: a.ParentID, From: protocol.MessageFrom{TaskID: a.TaskID, Title: a.Title, Kind: protocol.MessageGone},
			Text: "它所在的设备已经不在账号里，看不到结果了。"}
		if err := m.TakeReport(ctx, a.DeviceID, r); err != nil {
			log.Printf("task %s: tell it that its work is gone: %v", a.ParentID, err)
		}
	}
}

// sendOut sends the reports that wait for other devices, each until it was taken. Whoever is at it already looks once
// more: it may have missed the one this is called for.
func (m *Manager) sendOut(ctx context.Context) {
	if m.opt.Peers == nil {
		return
	}
	m.outAgain.Store(true)
	for m.outAgain.Load() && m.outMu.TryLock() {
		for m.outAgain.Swap(false) {
			m.sendWaiting(ctx)
		}
		m.outMu.Unlock()
	}
}

func (m *Manager) sendWaiting(ctx context.Context) {
	if err := m.giveUpAsks(ctx); err != nil && ctx.Err() == nil {
		log.Printf("requests nobody answered: %v", err)
	}
	out, err := m.opt.Store.Out(ctx, reportsKept)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("reports for other devices: %v", err)
		return
	}
	online := map[string]protocol.Info{}
	if len(out) > 0 {
		for _, d := range m.opt.Peers.List() {
			if d.Online {
				online[d.Info.DeviceID] = d.Info
			}
		}
	}
	for _, o := range out {
		// One that came from yet another device is passed on as it is.
		ownCut := o.From.Kind == protocol.MessageCut && o.From.DeviceID == ""
		if ownCut && !m.stillCut(ctx, o) {
			// It went on or was deleted; being cut off once more has an id of its own.
			if err := m.opt.Store.Sent(ctx, o.ID); err != nil {
				log.Print(err)
				return
			}
			continue
		}
		if o.From.Kind == protocol.MessageAsked {
			device, here, err := m.whereAsked(ctx, o)
			if err != nil {
				log.Print(err)
				return
			}
			if here {
				continue
			}
			o.DeviceID = device
		}
		if k, ok := m.kinship(o.From.TaskID); ok && k.parentRole.Bossy() {
			// It may have moved while this waited.
			device, task := m.bossNow(m.categoryOf(k), o.DeviceID, o.ParentTaskID)
			if device == "" && o.From.Kind == protocol.MessageCut {
				if err := m.opt.Store.Sent(ctx, o.ID); err != nil {
					log.Print(err)
					return
				}
				m.noteCut(ctx, task, o.From)
				continue
			}
			if device == "" {
				if err := m.opt.Store.Home(ctx, o.ID, task); err != nil {
					log.Print(err)
					return
				}
				m.rested(task)
				continue
			}
			o.DeviceID, o.ParentTaskID = device, task
		}
		to, ok := online[o.DeviceID]
		if !ok {
			continue
		}
		if isAgain(o.ID) && o.From.DeviceID == "" && !to.TellsAskers {
			// A Rift from before would tell the same conversation twice.
			if err := m.opt.Store.Sent(ctx, o.ID); err != nil {
				log.Print(err)
				return
			}
			continue
		}
		// Who took over from a boss is known here; of a talk beside it that is gone only its own device knows.
		if k, ok := m.kinship(o.From.TaskID); ok && o.From.DeviceID == "" && (o.ParentTaskID != k.parent || k.parentRole != protocol.RoleBoss) {
			o.CategoryID = m.categoryOf(k)
		}
		if o.From.Answer != nil && !to.TodoAsks || o.From.Kind == protocol.MessageCut && !to.CutNotes {
			// A Rift from before turns it down. Of a cut its boss is told once that device is updated, if it still is so;
			// otherwise it sees how things are when it looks at the board or the task.
			if ownCut {
				continue
			}
			if err := m.opt.Store.Sent(ctx, o.ID); err != nil {
				log.Print(err)
				return
			}
			continue
		}
		if o.From.Kind == protocol.MessageDone && o.From.DeviceID == "" {
			o.From.Next = m.nextTurn(ctx, o.From.TaskID)
		}
		rctx, cancel := context.WithTimeout(ctx, doWait)
		err := m.opt.Peers.Report(rctx, o.DeviceID, o.HubReport)
		cancel()
		if err != nil {
			log.Printf("task %s: its result did not reach %s: %v", o.From.TaskID, o.DeviceID, err)
			// Turned down, it was reached: what comes after may be taken.
			var no *UserError
			if !errors.As(err, &no) {
				delete(online, o.DeviceID)
			}
			continue
		}
		if err := m.opt.Store.Sent(ctx, o.ID); err != nil {
			log.Print(err)
			return
		}
	}
}

// handedText is what the agent that gave work away reads of it; device is where it went, empty for here.
func handedText(child protocol.Task, device string) string {
	out := fmt.Sprintf("已派出：%s「%s」", child.ID, child.Title)
	if device != "" {
		out += "，在「" + device + "」上"
	}
	if child.Branch != "" {
		out += "，分支 " + child.Branch
	}
	return out + "。它做完、出错或被停下时 Rift 会叫你，现在可以结束这一轮。"
}

// nameOf is a project as an agent wrote it, for a device where its path is another one.
func nameOf(project string) string {
	if project == "" {
		return ""
	}
	return filepath.Base(strings.TrimRight(project, "/"))
}
