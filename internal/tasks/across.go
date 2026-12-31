package tasks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/protocol"
)

const (
	// toldFor is how long what a device said of its projects is not asked for again.
	toldFor = 30 * time.Second
	// toldOld is when a device that is there, but has not answered since, is said to be out of sight.
	toldOld = 10 * time.Minute
	// toolsFor is how long what a device said it has is not asked for again, and toldKept how old the time may be that is
	// stored of what stays the same.
	toolsFor = 10 * time.Minute
	toldKept = 10 * time.Minute
	maxTools = 500
	maxTold  = 500
	maxPath  = 4096
	toldFile = "projects-elsewhere.json"
)

// saidThere is what a device last said to one boss: of its projects, unless At is zero, and of what it has.
type saidThere struct {
	At       time.Time              `json:"at"`
	Projects []protocol.BossProject `json:"projects"`
	// Rift is its version by then.
	Rift    string                `json:"rift,omitempty"`
	Tools   []protocol.DeviceTool `json:"tools,omitempty"`
	ToolsAt time.Time             `json:"tools_at,omitzero"`
}

// spot is a project on one device, as far as a boss may know of it.
type spot struct {
	protocol.BossProject
	// device is its ID; name is empty for this one.
	device, name string
	// old says why the device cannot tell now whether this is still so.
	old string
}

func loadTold(dataDir string) map[string]map[string]saidThere {
	out := map[string]map[string]saidThere{}
	if dataDir == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(dataDir, toldFile))
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// It is asked for again.
		log.Printf("projects of other devices: %v", err)
		return map[string]map[string]saidThere{}
	}
	return out
}

// saveTold keeps what others said for when they are off. Caller holds m.toldMu.
func (m *Manager) saveTold() {
	if m.opt.DataDir == "" {
		return
	}
	p := filepath.Join(m.opt.DataDir, toldFile)
	m.toldAt = m.now()
	b, err := json.Marshal(m.told)
	if err == nil {
		err = os.WriteFile(p+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(p+".tmp", p)
	}
	if err != nil {
		log.Printf("keep the projects of other devices: %v", err)
	}
}

func (m *Manager) forgetTold() {
	m.toldMu.Lock()
	defer m.toldMu.Unlock()
	m.told = map[string]map[string]saidThere{}
	if m.opt.DataDir != "" {
		_ = os.Remove(filepath.Join(m.opt.DataDir, toldFile))
	}
}

// projectsHere are the projects of this device the boss of category may know of. far is whether another device asks: it
// hears of one the boss looks after as well only while that boss may get to it.
func (m *Manager) projectsHere(category string, far bool) []protocol.BossProject {
	var out []protocol.BossProject
	for _, p := range m.opt.Workdirs.Projects() {
		x := protocol.BossProject{Path: p.Path, Name: p.Name, Group: p.Group}
		switch main := m.categoryOfProject(p.Path); {
		case main == category:
			x.Hold, x.ByAddress = protocol.HoldMain, m.opt.Bosses.Of(p.Path) == ""
		case slices.Contains(m.opt.Bosses.AlsoOf(p.Path), category):
			if far && !m.looksAfter(category, p.Path) {
				continue
			}
			x.Hold = protocol.HoldAlso
		case main == "":
			x.Hold = protocol.HoldNone
		default:
			continue
		}
		r := m.repoAt(p.Path)
		x.Repo, x.RepoDir = r.remote, r.dir
		out = append(out, x)
	}
	return out
}

// survey has the other devices asked for the projects of every boss here, and waits for none of them.
func (m *Manager) survey() {
	if m.opt.Peers != nil && m.opt.Bosses != nil && !m.closing.Load() {
		m.pumps.Go(m.surveyProjects)
	}
}

func (m *Manager) surveyProjects() {
	if !m.surveying.TryLock() {
		return
	}
	defer m.surveying.Unlock()
	var seen []string
	for _, id := range m.bossesHere() {
		if k, ok := m.kinship(id); ok && !slices.Contains(seen, k.category) {
			seen = append(seen, k.category)
			m.askProjects(m.cloneCtx, k.category, toldFor)
			m.askTools(m.cloneCtx, k.category)
		}
	}
}

// askProjects asks the devices that are there for the projects the boss of category may know of, but for those that said
// so within young. One that does not answer keeps what it said last. Caller holds no lock of a task: it may take a while.
func (m *Manager) askProjects(ctx context.Context, category string, young time.Duration) {
	if m.opt.Peers == nil || m.opt.Bosses == nil {
		return
	}
	open, _ := m.reachable(category)
	m.toldMu.Lock()
	open = slices.DeleteFunc(open, func(d protocol.Device) bool {
		last, ok := m.told[category][d.Info.DeviceID]
		return !d.Info.TellsProjects || ok && m.now().Sub(last.At) < young
	})
	m.toldMu.Unlock()
	if len(open) == 0 {
		return
	}
	for _, r := range m.askAll(ctx, open, protocol.HubCall{Caller: m.surveyor(category), Projects: true}) {
		if r.err == nil {
			m.hearProjects(category, r.from.Info, r.Projects)
		}
	}
}

// surveyor is who asks other devices for the boss of category.
func (m *Manager) surveyor(category string) protocol.HubCaller {
	c, _ := m.opt.Bosses.Get(category)
	return protocol.HubCaller{TaskID: orElse(c.BossTaskID, category), Title: c.Ways.Name, Role: protocol.RoleBoss, CategoryID: category, Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAsk}
}

// askTools asks the devices that are there what they have, for when they are off.
func (m *Manager) askTools(ctx context.Context, category string) {
	if m.opt.Peers == nil || m.opt.Bosses == nil {
		return
	}
	open, _ := m.reachable(category)
	m.toldMu.Lock()
	open = slices.DeleteFunc(open, func(d protocol.Device) bool {
		return !d.Info.TellsProjects || m.now().Sub(m.told[category][d.Info.DeviceID].ToolsAt) < toolsFor
	})
	m.toldMu.Unlock()
	if len(open) == 0 {
		return
	}
	for _, r := range m.askAll(ctx, open, protocol.HubCall{Caller: m.surveyor(category), Request: protocol.AgentHubRequest{Action: protocol.HubDevices}}) {
		if r.err == nil && r.Tools != nil {
			m.hearTools(category, r.from.Info, r.Tools.Tools)
		}
	}
}

// hearTools keeps what a device has, but for what is only for other bosses.
func (m *Manager) hearTools(category string, from protocol.Info, said []protocol.DeviceTool) {
	list := []protocol.DeviceTool{}
	for _, t := range said {
		if len(list) < maxTools && t.Name != "" && !m.others(t, category) {
			t.Name, t.Note, t.ID = oneLine(t.Name, 200), oneLine(t.Note, 200), ""
			list = append(list, t)
		}
	}
	m.toldMu.Lock()
	defer m.toldMu.Unlock()
	if m.told[category] == nil {
		m.told[category] = map[string]saidThere{}
	}
	x := m.told[category][from.DeviceID]
	x.Tools, x.ToolsAt, x.Rift = list, m.now(), from.RiftdVersion
	m.told[category][from.DeviceID] = x
	m.saveTold()
}

func (m *Manager) hearProjects(category string, from protocol.Info, said []protocol.BossProject) {
	device := from.DeviceID
	list := []protocol.BossProject{}
	for _, p := range said {
		// Its name goes into what the agent is told: one line, whatever a folder is called.
		p.Name = clipped(strings.Join(strings.Fields(p.Name), " "), 200)
		if len(list) < maxTold && p.Name != "" && p.Path != "" && len(p.Path) <= maxPath && !strings.ContainsFunc(p.Path, func(r rune) bool { return r < ' ' }) {
			list = append(list, p)
		}
	}
	m.toldMu.Lock()
	defer m.toldMu.Unlock()
	if m.told[category] == nil {
		m.told[category] = map[string]saidThere{}
	}
	was, ok := m.told[category][device]
	now := was
	now.At, now.Projects, now.Rift = m.now(), list, from.RiftdVersion
	m.told[category][device] = now
	if ok && slices.Equal(was.Projects, list) && was.Rift == now.Rift && m.now().Sub(m.toldAt) < toldKept {
		return
	}
	there := m.opt.Peers.List()
	for _, devs := range m.told {
		for id := range devs {
			if !slices.ContainsFunc(there, func(d protocol.Device) bool { return d.Info.DeviceID == id }) {
				delete(devs, id)
			}
		}
	}
	m.saveTold()
}

// spots are the projects on all devices the boss of category may know of, this device's first, and what to say of the
// devices that cannot be seen in full. It asks nobody: a device that is away holds nothing up.
func (m *Manager) spots(category string) (out []spot, unseen []string) {
	for _, p := range m.projectsHere(category, false) {
		out = append(out, spot{BossProject: p, device: m.self()})
	}
	if m.opt.Peers == nil {
		return out, nil
	}
	if m.opt.Peers.Unlisted() {
		return out, []string{unlisted}
	}
	in := m.devicesOf(category)
	devs := slices.Clone(m.opt.Peers.List())
	slices.SortStableFunc(devs, func(a, b protocol.Device) int {
		return cmp.Or(strings.Compare(a.Info.Name, b.Info.Name), strings.Compare(a.Info.DeviceID, b.Info.DeviceID))
	})
	m.toldMu.Lock()
	defer m.toldMu.Unlock()
	for _, d := range devs {
		name := "「" + d.Info.Name + "」"
		if len(in) > 0 && !slices.Contains(in, d.Info.DeviceID) {
			c, _ := m.opt.Bosses.Get(category)
			unseen = append(unseen, name+"不能做「"+c.Ways.Name+"」的事，那里的项目没有列出")
			continue
		}
		last := m.told[category][d.Info.DeviceID]
		ok, old := !last.At.IsZero(), ""
		switch {
		case !ok && !d.Online:
			unseen = append(unseen, name+"离线，还不知道那里有哪些项目")
		case !d.Online:
			old = "离线，可能不是最新"
			unseen = append(unseen, name+"离线，那里的项目是上次看到的，可能不是最新")
		case !d.Info.Hub:
			unseen = append(unseen, name+"上的 Rift 是旧版，看不到那里的项目，更新后才能看到")
			continue
		case !d.Info.TellsProjects:
			unseen = append(unseen, name+"上的 Rift 是旧版，那里的项目没有列在这里，用 list_devices 查")
			continue
		case !ok:
			unseen = append(unseen, name+"还没问到，不知道那里有哪些项目，用 list_devices 查")
		case m.now().Sub(last.At) > toldOld:
			old = "有一阵没问到，可能不是最新"
			unseen = append(unseen, name+"有一阵没问到，那里的项目是上次看到的，可能不是最新")
		}
		for _, p := range last.Projects {
			// Each device goes by its own rules, and may not have heard of a change yet that this one has.
			by := ""
			if p.Hold == protocol.HoldNone || p.ByAddress {
				by = m.opt.Bosses.OfRepo(p.Repo)
			}
			if p.Hold == protocol.HoldNone && by != "" || p.ByAddress && by != category {
				continue
			}
			s := spot{BossProject: p, device: d.Info.DeviceID, name: d.Info.Name, old: old}
			if old != "" && d.Info.SharesProjects {
				// The user may have put it elsewhere since that device was last heard of.
				if hold, theirs, said := m.saidOf(category, s); theirs {
					continue
				} else if said {
					s.Hold, s.ByAddress = hold, false
				}
			}
			out = append(out, s)
		}
	}
	return out, unseen
}

// sameProjects gives those that are the same project one key, as the clients do (decision 0130, shared/sameproject.ts):
// the one the user put it with, else its repository, else its name.
func sameProjects(list []spot) []string {
	id := func(i int) string { return list[i].device + "\n" + list[i].Path }
	at := map[string]int{}
	for i := range list {
		at[id(i)] = i
	}
	// Of those put with one another in a circle, one is taken as put with nobody.
	free := map[int]bool{}
	with := func(i int) (int, bool) {
		g := list[i].Group
		j, ok := at[g.DeviceID+"\n"+g.Path]
		return j, ok && g.Mode == protocol.GroupWith && !free[i] && j != i
	}
	for i := range list {
		path := []int{i}
		for next, ok := with(i); ok; next, ok = with(next) {
			if back := slices.Index(path, next); back >= 0 {
				free[slices.MinFunc(path[back:], func(a, b int) int { return strings.Compare(id(a), id(b)) })] = true
				break
			}
			path = append(path, next)
		}
	}
	repo := func(i int) string {
		if list[i].Repo == "" {
			return ""
		}
		return "repo:" + list[i].Repo + "#" + list[i].RepoDir
	}
	named := map[string][]string{}
	for i, p := range list {
		if _, put := with(i); repo(i) == "" || put || p.Group.Mode == protocol.GroupAlone {
			continue
		}
		if n := strings.ToLower(p.Name); !slices.Contains(named[n], repo(i)) {
			named[n] = append(named[n], repo(i))
		}
	}
	out := make([]string, len(list))
	for i := range list {
		j := i
		for next, ok := with(j); ok; next, ok = with(j) {
			j = next
		}
		n := strings.ToLower(list[j].Name)
		switch {
		case list[j].Group.Mode == protocol.GroupAlone:
			out[i] = "dir:" + id(j)
		case repo(j) != "":
			out[i] = repo(j)
		case len(named[n]) == 1:
			out[i] = named[n][0]
		default:
			out[i] = "name:" + n
		}
	}
	return out
}

// projectsKnown is what the boss of category is told of projects.
func (m *Manager) projectsKnown(category string) boss.Projects {
	list, unseen := m.spots(category)
	out := boss.Projects{Several: m.opt.Peers != nil && (len(m.opt.Peers.List()) > 0 || m.opt.Peers.Unlisted()), Unseen: unseen}
	keys := sameProjects(list)
	at := map[string]int{}
	for i, p := range list {
		to, key := &out.Mine, keys[i]
		if p.Hold == protocol.HoldNone {
			to, key = &out.Free, "free "+key
		}
		j, ok := at[key]
		if !ok {
			j = len(*to)
			at[key] = j
			*to = append(*to, boss.Project{Name: p.Name})
		}
		(*to)[j].Places = append((*to)[j].Places, boss.Place{Device: p.name, Path: p.Path, Also: p.Hold == protocol.HoldAlso, Old: p.old})
	}
	for _, l := range [][]boss.Project{out.Mine, out.Free} {
		slices.SortStableFunc(l, func(a, b boss.Project) int { return strings.Compare(a.Name, b.Name) })
	}
	return out
}

// projectsKey tells one list of projects from another. That a device went off or came back is no other list: its tools
// say so when it matters, and starting anew each time would cost more than it helps.
func (m *Manager) projectsKey(k kin) string {
	if !k.bossy() || m.opt.Bosses == nil {
		return ""
	}
	ps := m.projectsKnown(k.category)
	ps.Unseen = nil
	for _, l := range [][]boss.Project{ps.Mine, ps.Free} {
		for _, p := range l {
			for i := range p.Places {
				p.Places[i].Old = ""
			}
		}
	}
	return fmt.Sprintf("%+v", ps)
}

// called is whether an agent that writes want means p.
func (p spot) called(want string) bool {
	return p.Path == want || strings.EqualFold(p.Name, want) || strings.EqualFold(filepath.Base(p.Path), want)
}

// farSpots are those on other devices, for a boss here, and which of them cannot be seen in full.
func (m *Manager) farSpots(me kin) (out []spot, unseen []string) {
	if !me.bossy() || me.device != "" || m.opt.Bosses == nil || m.opt.Peers == nil {
		return nil, nil
	}
	all, unseen := m.spots(me.category)
	return slices.DeleteFunc(all, func(p spot) bool { return p.name == "" }), unseen
}

// whereabouts says on which other devices the project that me calls want is, or, where it is on none that can be seen,
// what is; empty when there is nothing to say.
func (m *Manager) whereabouts(me kin, want string) (text string, found bool) {
	far, unseen := m.farSpots(me)
	var at, free, rest []string
	for _, p := range far {
		on := "「" + p.name + "」"
		if p.old != "" {
			on += "（" + p.old + "）"
		}
		switch hit := p.called(want); {
		case hit && p.Hold == protocol.HoldNone:
			free = append(free, on)
		case hit:
			at = append(at, on)
		case p.Hold != protocol.HoldNone:
			rest = append(rest, p.Name+"（"+on+"）")
		}
	}
	switch {
	case len(at) > 0:
		return "「" + want + "」不在这台设备上。它归你管，在" + strings.Join(at, "、") + "上。", true
	case len(free) > 0:
		return "「" + want + "」不在这台设备上，在" + strings.Join(free, "、") + "上，还没有总管。用户说归你管时，用 change_my_ways 的 add_project 加，用户点了确认就行。", true
	}
	if len(rest) > 0 {
		text = "别的设备上归你管的：" + strings.Join(rest, "、") + "。"
	}
	if len(unseen) > 0 {
		text += "看不全的设备：" + strings.Join(unseen, "；") + "。看不到不等于不归你管。"
	}
	return text, false
}

// findMine is findProject among those me may give work away in; what it says of one that is not here goes for all
// devices.
func (m *Manager) findMine(me kin, want string) (string, error) {
	mine := m.reach(me)
	p, err := m.findProject(want, mine)
	if err == nil || len(matching(want, mine)) > 0 {
		return p, err
	}
	text, found := m.whereabouts(me, want)
	if found {
		return "", &UserError{text}
	}
	return "", &UserError{err.Error() + "。" + text}
}

// placeCalled is how other devices can tell the project me calls want: by its repository where that is known, from here
// or from what they said themselves, else by its name.
func (m *Manager) placeCalled(me kin, want string) protocol.HubPlace {
	place := protocol.HubPlace{Name: nameOf(want)}
	if dir, err := m.findProject(want, m.reach(me)); err == nil {
		if p := m.placeOf(dir); p.Repo != "" {
			place.Repo, place.RepoDir = p.Repo, p.RepoDir
		}
		return place
	}
	far, _ := m.farSpots(me)
	for _, p := range far {
		if p.Hold == protocol.HoldNone || !p.called(want) {
			continue
		}
		if place.Repo != "" && (place.Repo != p.Repo || place.RepoDir != p.RepoDir) || p.Repo == "" {
			// More than one goes by that name, or only its name tells it.
			return protocol.HubPlace{Name: nameOf(want)}
		}
		place.Repo, place.RepoDir = p.Repo, p.RepoDir
	}
	return place
}

// onAnother names the device that a path in a project of the boss is on, when it is not here.
func (m *Manager) onAnother(k kin, path string) string {
	far, _ := m.farSpots(k)
	for _, p := range far {
		if p.Hold != protocol.HoldNone && filepath.IsAbs(path) && inByName(path, "/", []string{p.Path}) {
			return p.name
		}
	}
	return ""
}

// memoriesElsewhere adds to have the projects of the boss that only other devices have: what is remembered of one goes
// by its repository, wherever that is. One that is another boss's here stays so, whatever another device says.
func (m *Manager) memoriesElsewhere(k kin, have []memory.Named) []memory.Named {
	away, _ := m.memoriesAway(k)
	for _, a := range away {
		var on []string
		for _, d := range a.devices {
			on = append(on, "「"+m.deviceName(d)+"」")
		}
		have = append(have, memory.Named{Name: a.name, Scope: memory.RepoScope(a.place.Repo, a.place.RepoDir), Away: strings.Join(on, "、")})
	}
	return have
}

// othersHere is whether a repository is, by what this device knows, only for other bosses than that of category.
func (m *Manager) othersHere(category, repo string) bool {
	if by := m.opt.Bosses.OfRepo(repo); by != "" && by != category {
		return true
	}
	here := false
	for _, p := range m.opt.Workdirs.Projects() {
		if slices.Contains(m.reposOf(p.Path), repo) {
			if m.looksAfter(category, p.Path) {
				return false
			}
			here = here || m.categoryOfProject(p.Path) != ""
		}
	}
	return here
}
