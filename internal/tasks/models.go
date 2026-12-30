package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// Which models the work of a boss may use (decision 0268). beyondLimit is the one place that says so: everything that is about
// to send something to a model asks it.

// OffLimitsError says that a model is outside the limit of Category.
type OffLimitsError struct {
	Category string
	msg      string
}

func (e *OffLimitsError) Error() string { return e.msg }

// Unwrap makes it something the user is told as it is.
func (e *OffLimitsError) Unwrap() error { return &UserError{e.msg} }

// offLimits is the boss whose limit err is about; empty when it is about something else.
func offLimits(err error) string {
	var off *OffLimitsError
	if errors.As(err, &off) {
		return off.Category
	}
	return ""
}

// begunByUser is whether the user began a task of kin k, or the one it helps: no limit of a boss holds for it. One whose
// origin is not known counts as a boss's.
func (m *Manager) begunByUser(k kin) bool {
	for range maxDepth {
		switch {
		case k.bossy() || k.parentRole.Bossy() || k.parentRole == protocol.GivenByBoard:
			return false
		case k.device != "":
			return k.users
		case k.parentRole == protocol.GivenByUser || k.parent == "":
			return true
		case k.parentDevice != "":
			return false
		}
		p, ok := m.kinship(k.parent)
		if !ok {
			return false
		}
		k = p
	}
	return false
}

// keptBy are the bosses whose limit holds for a task of kin k, if they have one: the one it works for, and the one its
// project belongs to.
func (m *Manager) keptBy(k kin) (out []string) {
	if m.opt.Bosses == nil || m.begunByUser(k) {
		return nil
	}
	ids := []string{m.categoryOf(k)}
	if !k.bossy() && k.device == "" {
		ids = append(ids, m.categoryOfProject(m.projectOf(k.place)))
	}
	for _, id := range ids {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// limitsOn are those of keptBy that have one.
func (m *Manager) limitsOn(k kin) []protocol.Category {
	var out []protocol.Category
	for _, id := range m.keptBy(k) {
		if c, ok := m.opt.Bosses.Get(id); ok && c.Models != nil && c.Models.On {
			out = append(out, c)
		}
	}
	return out
}

// beyondLimit says why a task of kin k may not use the models of an agent's own login on this device, or of a provider;
// nil when it may.
func (m *Manager) beyondLimit(k kin, agent protocol.AgentKind, providerID string) error {
	return m.beyondLimitOn(k, agent, providerID, "")
}

// beyondLimitOn is beyondLimit with the agent on another device, whose login it then uses.
func (m *Manager) beyondLimitOn(k kin, agent protocol.AgentKind, providerID, device string) error {
	limits := m.limitsOn(k)
	if len(limits) == 0 {
		return nil
	}
	s := protocol.SourceOf(agent, providerID)
	return m.outOf(limits, s, m.loginHost(s, device))
}

// beyondOwn is it for what a task uses now.
func (m *Manager) beyondOwn(k kin, t protocol.Task) error {
	return m.beyondLimitOn(k, t.Agent, t.ProviderID, t.AgentDeviceID)
}

// detectWait is how long an agent may take to say what it is: cut short, it would seem to be logged out.
const detectWait = 15 * time.Second

// loginHost is who gets what is said to a login on a device, empty for this one; a provider's own check says where it is.
func (m *Manager) loginHost(s protocol.ModelSource, device string) string {
	kind := s.Login()
	if kind == "" {
		return ""
	}
	if device == "" || device == m.self() {
		ad, ok := m.adapters[kind]
		if !ok {
			return protocol.UnknownHost
		}
		ctx, cancel := context.WithTimeout(context.Background(), detectWait)
		defer cancel()
		info := ad.Detect(ctx)
		info.Kind = kind
		return protocol.LoginHost(info)
	}
	if m.opt.Peers != nil {
		for _, d := range m.opt.Peers.List() {
			if i := slices.IndexFunc(d.Info.Agents, func(a protocol.AgentInfo) bool { return a.Kind == kind }); d.Info.DeviceID == device && i >= 0 {
				return protocol.LoginHost(d.Info.Agents[i])
			}
		}
	}
	return protocol.UnknownHost
}

// renewLogin has the next answer of loginHost be of now, for a process of t that is about to start with a login.
func (m *Manager) renewLogin(t *task) {
	if t.t.ProviderID != "" || len(m.limitsOn(t.kin)) == 0 {
		return
	}
	if ad, ok := m.adapters[t.t.Agent].(agent.DetectRenewer); ok {
		ctx, cancel := context.WithTimeout(context.Background(), detectWait)
		defer cancel()
		ad.RenewDetect(ctx)
	}
}

// beyondLimitAt is beyondLimit with the server the source has now, where that is known.
func (m *Manager) beyondLimitAt(k kin, s protocol.ModelSource, host string) error {
	return m.outOf(m.limitsOn(k), s, host)
}

func (m *Manager) outOf(limits []protocol.Category, s protocol.ModelSource, host string) error {
	for _, c := range limits {
		if c.Models.Allows(s, host) {
			continue
		}
		msg := m.calledAt(s, host) + "不在" + c.Ways.Name + "的名单里"
		if s.Login() == "" && c.Models.Names(s) {
			msg = m.sourceName(s) + "换了服务地址，要在" + c.Ways.Name + "的名单里重新打开"
		}
		return &OffLimitsError{Category: c.ID, msg: msg}
	}
	return nil
}

// unnamed is outOf before it is settled on which device: a login passes if it may be used for anyone.
func (m *Manager) unnamed(limits []protocol.Category, s protocol.ModelSource) error {
	for _, c := range limits {
		if !c.Models.Names(s) {
			return &OffLimitsError{Category: c.ID, msg: m.sourceName(s) + "不在" + c.Ways.Name + "的名单里"}
		}
	}
	return nil
}

// calledAt is sourceName with who gets it, where that is not the one its name says.
func (m *Manager) calledAt(s protocol.ModelSource, host string) string {
	switch {
	case s.Login() == "" || host == "":
		return m.sourceName(s)
	case host == protocol.UnknownHost:
		return m.sourceName(s) + "（不知道内容会发给谁）"
	}
	if passedOn(host) {
		return m.sourceName(s) + "（内容交给同一台设备上的转发程序，最后发给谁 Rift 不知道，" + host + "）"
	}
	return m.sourceName(s) + "（内容发给 " + host + "）"
}

// passedOn is whether host is on the device itself: a program there passes on what it gets, and to whom only that program
// knows.
func passedOn(host string) bool {
	name, _, err := net.SplitHostPort(host)
	if err != nil {
		name = strings.Trim(host, "[]")
	}
	ip := net.ParseIP(name)
	return name == "localhost" || ip != nil && ip.IsLoopback()
}

// sourceName is what the user calls a source.
func (m *Manager) sourceName(s protocol.ModelSource) string {
	if kind := s.Login(); kind != "" {
		return agentNames[kind] + " 登录的账号"
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookWait)
	defer cancel()
	for _, p := range m.providersHere(ctx) {
		if p.ID == s.Provider() {
			return p.Name
		}
	}
	return "这个模型供应商"
}

func (m *Manager) providersHere(ctx context.Context) []protocol.ProviderConfig {
	if m.opt.Providers == nil {
		return nil
	}
	list, err := m.opt.Providers(ctx)
	if err != nil {
		log.Printf("list model providers: %v", err)
	}
	return list
}

// limited is whether the boss of a category is held to some models.
func (m *Manager) limited(category string) bool {
	if m.opt.Bosses == nil || category == "" {
		return false
	}
	c, ok := m.opt.Bosses.Get(category)
	return ok && c.Models != nil && c.Models.On
}

// keepsLimits is whether another device's Rift knows of such limits.
func (m *Manager) keepsLimits(device string) bool {
	return m.opt.Peers != nil && slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool { return d.Info.DeviceID == device && d.Info.ModelLimits })
}

// MayAsk says why a model request of a task may not go to a provider at host now; the limit may have changed since its
// process started.
func (m *Manager) MayAsk(taskID, providerID, host string) error {
	k, ok := m.kinship(taskID)
	if !ok {
		return nil
	}
	return m.beyondLimitAt(k, protocol.SourceOf("", providerID), host)
}

// AgentMay says why a command of a task's agent may not have riftd send something to a model for it: however the user
// answered the card, that is no way around the limit. target is the task it is for, if there is one yet; agent and
// provider are what it is to use from now on.
func (m *Manager) AgentMay(ctx context.Context, id, target string, agent protocol.AgentKind, providerID string) error {
	k, ok := m.kinship(id)
	if !ok || len(m.limitsOn(k)) == 0 {
		return nil
	}
	if target != "" {
		t, err := m.opt.Store.Task(ctx, target)
		if err != nil {
			return &UserError{"看不到那个任务用的是什么模型，不能这样发。用 message_task，会先给用户看"}
		}
		agent = protocol.AgentKind(orElse(string(agent), string(t.Agent)))
		providerID = orElse(providerID, t.ProviderID)
	}
	return m.beyondLimit(k, protocol.AgentKind(orElse(string(agent), string(protocol.AgentClaudeCode))), providerID)
}

// carries is whether what a call says would reach a model outside the limit its sender is held to, in a task that is not:
// the user then sees the very words first, however the sender is set. Caller holds the lock of the sender only.
func (m *Manager) carries(ctx context.Context, id string, me kin, req protocol.AgentHubRequest) error {
	if req.Action != protocol.HubMessage && req.Action != protocol.HubAsk || onlyTakesBack(req) {
		return nil
	}
	limits := m.limitsOn(me)
	if len(limits) == 0 {
		return nil
	}
	if _, here := m.kinship(req.TaskID); here {
		t, err := m.opt.Store.Task(ctx, req.TaskID)
		if err != nil {
			return nil
		}
		s := protocol.SourceOf(t.Agent, t.ProviderID)
		return m.outOf(limits, s, m.loginHost(s, t.AgentDeviceID))
	}
	if a, away, err := m.opt.Store.AwayTask(ctx, req.TaskID); me.parent == req.TaskID || err == nil && away && m.gaveAway(id, me, a.ParentID) {
		return nil
	}
	return &OffLimitsError{Category: limits[0].ID, msg: "那个任务在另一台设备上，这里看不到它用的是什么模型，可能不在" + limits[0].Ways.Name + "的名单里"}
}

// carryKey is what one yes is for: these words, to this task.
func carryKey(req protocol.AgentHubRequest) string {
	return "carry\n" + string(req.Action) + "\n" + req.TaskID + "\n" + strings.TrimSpace(req.Text)
}

// carryNote tells the user what their yes to such a call means.
func (m *Manager) carryNote(ctx context.Context, err error, id string) string {
	const also = "你这次说的话和发的图也会一起带上。"
	t, terr := m.opt.Store.Task(ctx, id)
	if _, here := m.kinship(id); !here || terr != nil {
		return err.Error() + "。同意后，这段话会发过去，" + also
	}
	// What is not in the limit is said by its name: that is where the words go.
	s := protocol.SourceOf(t.Agent, t.ProviderID)
	name := m.calledAt(s, m.loginHost(s, t.AgentDeviceID))
	return "「" + t.Title + "」用的是" + name + "，" + strings.TrimPrefix(err.Error(), name) + "。同意后，这段话会发给" + name + "，" + also
}

// aModel is one that Claude Code takes without having it on its list: a full name, or one of its own short ones.
var aModel = regexp.MustCompile(`^(claude-[a-z0-9.-]+|opus|sonnet|haiku|fable|opusplan)(\[1m\])?$`)

// offer is one model that work can be given to.
type offer struct {
	protocol.ModelChoice
	label  string
	source string
	// host is the server of a provider.
	host string
}

func (o offer) name() string { return o.label + "（" + o.source + "）" }

// offers are the models a task of kin k may be given, as far as this device knows; loginsOf are the agents whose list of
// their own models is not known.
func (m *Manager) offers(ctx context.Context, limits []protocol.Category) (out []offer, unlisted []protocol.AgentKind) {
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	for _, kind := range []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity} {
		ad, ok := m.adapters[kind]
		if !ok || m.unnamed(limits, protocol.SourceOf(kind, "")) != nil {
			continue
		}
		wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), detectWait)
		info := ad.Detect(wait)
		cancel()
		if len(info.Models) == 0 {
			unlisted = append(unlisted, kind)
		}
		for _, x := range info.Models {
			out = append(out, offer{protocol.ModelChoice{Agent: kind, Model: x.ID}, orElse(x.Name, x.ID), agentNames[kind] + " 登录的账号", ""})
		}
	}
	for _, p := range m.providersHere(ctx) {
		if m.outOf(limits, protocol.SourceOf("", p.ID), protocol.HostOf(p.BaseURL)) != nil || !protocol.Speaks(p.Protocols, protocol.ProtocolAnthropic) {
			continue
		}
		for _, x := range p.Models {
			out = append(out, offer{protocol.ModelChoice{Agent: protocol.AgentClaudeCode, ProviderID: p.ID, Model: x.ID}, orElse(x.Name, x.ID), p.Name, protocol.HostOf(p.BaseURL)})
		}
	}
	return out, unlisted
}

const offersNamed = 40

func namesOf(list []offer) string {
	var names []string
	for i, o := range list {
		if i == offersNamed {
			names = append(names, fmt.Sprintf("等 %d 个", len(list)))
			break
		}
		names = append(names, o.name())
	}
	return orElse(strings.Join(names, "、"), "没有")
}

// matches is the offers a name written by an agent may mean: by ID or name, with or without where it is from.
func matches(list []offer, want string) []offer {
	want = strings.TrimSpace(want)
	return slices.DeleteFunc(slices.Clone(list), func(o offer) bool {
		for _, n := range []string{o.Model, o.label} {
			for _, w := range []string{n, o.source + " " + n, n + " " + o.source, o.source + "/" + n, n + " · " + o.source, n + "（" + o.source + "）"} {
				if strings.EqualFold(w, want) {
					return false
				}
			}
		}
		return true
	})
}

// workModel settles which agent and model the work giver gives away goes to: what was asked for, else what the user set for
// the boss's work, else what the giver uses itself. A name nobody knows, or one outside the limit, is told at once, before
// anything is begun.
func (m *Manager) workModel(ctx context.Context, giver protocol.Task, me kin, req protocol.AgentHubRequest) (protocol.ModelChoice, error) {
	own := protocol.ModelChoice{Agent: giver.Agent, ProviderID: giver.ProviderID, Model: giver.Model, Effort: giver.Effort}
	usual := own
	if c, ok := m.bossOf(me); ok && me.device == "" {
		usual = workerModel(c, own)
	}
	limits := m.limitsOn(me)
	pick := usual
	if req.Agent != "" && req.Agent != usual.Agent {
		pick = protocol.ModelChoice{Agent: req.Agent}
		if req.Agent == own.Agent {
			pick = own
		}
	}
	want := strings.TrimSpace(req.Model)
	if want == "" || want == pick.Model {
		return pick, m.unnamed(limits, protocol.SourceOf(pick.Agent, pick.ProviderID))
	}
	ofAgent := func(o offer) bool { return req.Agent != "" && o.Agent != req.Agent }
	all, unlisted := m.offers(ctx, limits)
	all = slices.DeleteFunc(all, ofAgent)
	found := matches(all, want)
	from := func(x protocol.ModelChoice) int {
		return slices.IndexFunc(found, func(o offer) bool { return o.Agent == x.Agent && o.ProviderID == x.ProviderID })
	}
	near := from(pick)
	if near < 0 {
		near = from(own)
	}
	if near >= 0 {
		found = found[near : near+1]
	}
	if near < 0 && pick.Agent == protocol.AgentClaudeCode && pick.ProviderID == "" && aModel.MatchString(want) {
		// Its login takes that name, too: a provider that happens to have one of the same name is not what is meant.
		pick.Model = want
		return pick, m.unnamed(limits, protocol.SourceOf(pick.Agent, ""))
	}
	switch {
	case len(found) == 1:
		got := found[0].ModelChoice
		if got.Agent == pick.Agent {
			got.Effort = pick.Effort
		}
		return got, nil
	case len(found) > 1:
		return pick, &UserError{"有几家都有这个模型：" + namesOf(found) + "。model 照括号外加括号里的写全，例如 " + found[0].name()}
	}
	login := func(kind protocol.AgentKind) bool {
		_, ok := m.adapters[kind]
		return ok && (req.Agent == "" || req.Agent == kind) && m.unnamed(limits, protocol.SourceOf(kind, "")) == nil
	}
	if login(protocol.AgentClaudeCode) && aModel.MatchString(want) {
		return protocol.ModelChoice{Agent: protocol.AgentClaudeCode, Model: want, Effort: pick.Effort}, nil
	}
	if pick.ProviderID == "" && login(pick.Agent) && slices.Contains(unlisted, pick.Agent) {
		// Its own list cannot be read now: it says itself whether it knows the model.
		pick.Model = want
		return pick, nil
	}
	if len(limits) > 0 {
		beyond, _ := m.offers(ctx, nil)
		if off := matches(slices.DeleteFunc(beyond, ofAgent), want); len(off) > 0 {
			return pick, m.outOf(limits, protocol.SourceOf(off[0].Agent, off[0].ProviderID), off[0].host)
		}
		if aModel.MatchString(want) && (req.Agent == "" || req.Agent == protocol.AgentClaudeCode) {
			return pick, m.unnamed(limits, protocol.SourceOf(protocol.AgentClaudeCode, ""))
		}
	}
	return pick, &UserError{"没有「" + want + "」这个模型，没有派出。能用的有：" + namesOf(all) + "。用户没点名要哪个，就不要写 model"}
}

// workerModel is what the work of c's boss is given to when nobody said which; own is what the boss uses itself.
func workerModel(c protocol.Category, own protocol.ModelChoice) protocol.ModelChoice {
	switch {
	case c.WorkerModel != nil && c.WorkerModel.Agent != "":
		return *c.WorkerModel
	case c.Ways.Worker != "" && c.Ways.Worker != own.Agent:
		return protocol.ModelChoice{Agent: c.Ways.Worker}
	}
	return own
}

// boardModel is what work begun from the board in the way of c goes to: what was used in the project last, unless the user
// set something or the limit leaves that out.
func (m *Manager) boardModel(ctx context.Context, c protocol.Category, project string) protocol.ModelChoice {
	if c.WorkerModel != nil && c.WorkerModel.Agent != "" {
		return *c.WorkerModel
	}
	allowed := func(x protocol.ModelChoice) bool {
		s := protocol.SourceOf(x.Agent, x.ProviderID)
		return c.Models == nil || !c.Models.On || c.Models.Allows(s, m.loginHost(s, ""))
	}
	last := protocol.ModelChoice{Agent: c.Ways.Worker}
	if like, err := m.lastLike(ctx, project, c.Ways.Worker); err == nil {
		last = protocol.ModelChoice{Agent: like.Agent, ProviderID: like.ProviderID, Model: like.Model, Effort: like.Effort}
	}
	if allowed(last) {
		return last
	}
	if b, err := m.opt.Store.Task(ctx, c.BossTaskID); err == nil {
		if own := (protocol.ModelChoice{Agent: b.Agent, ProviderID: b.ProviderID, Model: b.Model, Effort: b.Effort}); allowed(own) {
			return own
		}
	}
	return protocol.ModelChoice{Agent: c.Ways.Worker}
}

// notGiven tells the agent what to make of it when a model outside its limit was asked for.
func notGiven(err error) error {
	if offLimits(err) == "" {
		return err
	}
	return &OffLimitsError{Category: offLimits(err), msg: err.Error() + "，没有派出，什么都没发给它。你改不了名单：可以换一个你能用的模型派，或者告诉用户：可以在“设置 → 总管”里打开它，也可以自己新开一个任务用它"}
}

// noteOffLimits shows the user in the conversation of a boss that its limit kept something from being given away.
func (m *Manager) noteOffLimits(ctx context.Context, id string, why error) {
	category := offLimits(why)
	if category == "" {
		return
	}
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "没派出去：" + why.Error() + "，什么都没发给它", LimitOf: category}); err != nil {
		log.Printf("task %s: note what was not given away: %v", id, err)
	}
}

// offSomewhere is the limit that a device named among the reasons why work of t's was not taken; nil when none did.
func (m *Manager) offSomewhere(me kin, t protocol.Task, why error) error {
	devices := []string{""}
	if m.opt.Peers != nil {
		for _, d := range m.opt.Peers.List() {
			devices = append(devices, d.Info.DeviceID)
		}
	}
	for _, d := range devices {
		if off := m.beyondLimitOn(me, t.Agent, t.ProviderID, d); off != nil && strings.Contains(why.Error(), off.Error()) {
			return off
		}
	}
	return nil
}

// keepToLimits ends every process that goes on with a model its task may not use any more: what is not through riftd's
// own entry cannot be held up in another way.
func (m *Manager) keepToLimits(ctx context.Context) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.tasks))
	for id := range m.tasks {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		t, err := m.lock(id)
		if err != nil {
			continue
		}
		if kept := m.keptBy(t.kin); !t.t.Archived && !slices.Equal(kept, t.kept) {
			// Clients say which models a task can go on with by whose limits hold for it.
			t.kept = kept
			snap := t.t
			m.broadcast(Notice{Task: &snap})
		}
		err = m.beyondOwn(t.kin, t.t)
		if err == nil || t.sess == nil {
			t.mu.Unlock()
			continue
		}
		if active(t) {
			t.mu.Unlock()
			if err := m.RelayFailed(ctx, id, err.Error()+"，已经停下，没有再发给它"); err != nil && !errors.Is(err, ErrNotRunning) {
				log.Printf("task %s: end what its boss may not use any more: %v", id, err)
			}
			continue
		}
		old := m.detach(t)
		t.mu.Unlock()
		go old.Close()
	}
}

// limitFits says why the user cannot have the limit or the devices ch gives a boss: some device would not keep to the
// limit, or the boss would be left without the model it uses itself.
func (m *Manager) limitFits(ctx context.Context, id string, ch protocol.CategoryChange) error {
	now, ok := m.opt.Bosses.Get(id)
	if !ok || ch.Models == nil && ch.Devices == nil {
		return nil
	}
	limit, devices := now.Models, now.Devices
	if ch.Models != nil {
		limit = ch.Models
	}
	if ch.Devices != nil {
		devices = *ch.Devices
	}
	if limit == nil || !limit.On {
		return nil
	}
	if ch.Models != nil && now.BossTaskID != "" {
		if t, err := m.opt.Store.Task(ctx, now.BossTaskID); err == nil {
			s := protocol.SourceOf(t.Agent, t.ProviderID)
			if host := m.loginHost(s, t.AgentDeviceID); !limit.Allows(s, host) {
				return &UserError{now.Ways.Name + "自己正在用" + m.calledAt(s, host) + "，不在这份名单里。先给" + now.Ways.Name + "换一个，再改名单"}
			}
		}
	}
	if m.opt.Peers == nil {
		return nil
	}
	var old []string
	for _, d := range m.opt.Peers.List() {
		if !d.Info.ModelLimits && (len(devices) == 0 || slices.Contains(devices, d.Info.DeviceID)) {
			old = append(old, "「"+d.Info.Name+"」")
		}
	}
	if len(old) > 0 {
		return &UserError{strings.Join(old, "、") + "上的 Rift 太旧，不认识模型名单。先把它从" + now.Ways.Name + "能用的设备里去掉，更新后再打开"}
	}
	return nil
}

// withHosts notes for which server the user allowed each source that is new to the limit.
func (m *Manager) withHosts(ctx context.Context, l protocol.ModelLimit) protocol.ModelLimit {
	list := m.providersHere(ctx)
	out := protocol.ModelLimit{On: l.On, Sources: []protocol.AllowedSource{}}
	for _, a := range l.Sources {
		if i := slices.IndexFunc(list, func(p protocol.ProviderConfig) bool { return p.ID == a.Source.Provider() }); a.Host == "" && i >= 0 {
			a.Host = protocol.HostOf(list[i].BaseURL)
		}
		out.Sources = append(out.Sources, a)
	}
	return out
}

// modelsText tells a boss which models its work can be given to.
func (m *Manager) modelsText(c protocol.Category) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	limits := m.limitsOn(kin{role: protocol.RoleBoss, category: c.ID, owner: true})
	list, _ := m.offers(ctx, limits)
	var b strings.Builder
	b.WriteString("\n\n## 能用的模型\n")
	if len(limits) > 0 {
		b.WriteString("用户给你设了名单：你和你派出去的任务只能用这些，名单外的 Rift 会拦下，内容不会发过去。你改不了名单，也不要想办法绕过；用户要用名单外的，就请他到“设置 → 总管”里打开，或者自己新开一个任务。\n")
	}
	for _, kind := range []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity} {
		s := protocol.SourceOf(kind, "")
		if _, ok := m.adapters[kind]; ok && len(limits) > 0 && m.unnamed(limits, s) == nil {
			if err := m.outOf(limits, s, m.loginHost(s, "")); err != nil {
				b.WriteString("- 这台设备上，" + err.Error() + "，不能用；别的设备上的由那台设备自己核对\n")
			}
		}
	}
	if c.WorkerModel != nil && c.WorkerModel.Agent != "" {
		name := orElse(c.WorkerModel.Model, "默认模型")
		if got := matches(list, name); len(got) > 0 {
			name = got[0].name()
		}
		b.WriteString("- 派出去默认用：" + name + "。这是用户在设置里定的，用户没点名要别的就不写 model\n")
	}
	b.WriteString("- 用户点名要某个模型时，model 照这里写：" + namesOf(list) + "\n")
	return b.String()
}
