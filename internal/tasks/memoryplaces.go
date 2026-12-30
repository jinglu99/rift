package tasks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"rift/internal/memory"
	"rift/internal/projectmarks"
	"rift/internal/protocol"
)

// MemoryStand is how this device stands to the memories of a scope: whether the project is here, whose it is and which
// devices that allows (decision 0277).
func (m *Manager) MemoryStand(scope string) protocol.MemoryStand {
	st := protocol.MemoryStand{Has: true, Sure: true}
	if id, ok := memory.CategoryOf(scope); ok {
		if m.opt.Bosses != nil {
			st.Limit, st.Sure = m.limitOf([]string{id})
		}
		return st
	}
	repo, dir, ok := memory.RepoOf(scope)
	if !ok {
		return st
	}
	st.Has = false
	for _, p := range m.placed() {
		if p.remote == repo && p.dir == dir {
			if st.Has = true; st.Name == "" {
				st.Name = p.name
			}
		}
	}
	if m.opt.Bosses != nil {
		owners, known := m.ownersOf(repo, dir)
		st.Limit, st.Sure = m.limitOf(owners)
		st.Sure = st.Sure && known
	}
	return st
}

// MemoriesHere are the scopes of the projects on this device, as far as their repositories are known.
func (m *Manager) MemoriesHere() []string {
	var out []string
	for _, p := range m.placed() {
		if p.remote != "" {
			out = append(out, memory.RepoScope(p.remote, p.dir))
		}
	}
	return out
}

// placed is a project here with the repository it is in, and all those in its folder.
type placed struct {
	path, name, remote, dir string
	repos                   []string
}

// placedFor is how long that is not looked at again: it is asked for once for every scope.
const placedFor = time.Second

func (m *Manager) placed() []placed {
	projects := m.opt.Workdirs.Projects()
	m.placedMu.Lock()
	defer m.placedMu.Unlock()
	if time.Since(m.placedAt) < placedFor && slices.EqualFunc(m.placedAll, projects, func(a placed, b protocol.Project) bool { return a.path == b.Path }) {
		return m.placedAll
	}
	// Waited for, so that none is noted as without a repository after that has been forgotten below.
	m.addRepos(projects)
	m.placedAll = nil
	for _, p := range projects {
		m.placedAll = append(m.placedAll, placed{p.Path, p.Name, p.Repo, p.RepoDir, m.reposOf(p.Path)})
		if p.Repo == "" {
			// It may be about to get one: whoever asks next has it read again.
			m.forgetRepo(p.Path)
		}
	}
	m.placedAt = time.Now()
	return m.placedAll
}

// ownersOf are the categories the projects in a repository belong to, by everything this device knows: here, said by the
// user on any device, or told by a device that has no such record yet. Whose the addresses make it counts unless the user
// gave away the very folder. known is false while it was given to a boss this device has not heard of.
func (m *Manager) ownersOf(repo, dir string) (owners []string, known bool) {
	found, given := map[string]bool{}, false
	known = true
	note := func(c string, same bool) {
		if c != "" {
			found[c] = true
			given = given || same
		}
	}
	for _, p := range m.placed() {
		if slices.Contains(p.repos, repo) {
			note(m.opt.Bosses.Of(p.path), p.remote == repo && p.dir == dir)
		}
	}
	if m.opt.Marks != nil {
		for _, key := range m.opt.Marks.In(projectmarks.RepoKey(repo, "")) {
			said := m.opt.Marks.Of(key, protocol.MarkBoss)
			for _, c := range said.Texts {
				if _, ok := m.opt.Bosses.Get(c); c != "" && !ok {
					known = false
				}
			}
			c, _ := m.whose(said, "")
			note(c, key == projectmarks.RepoKey(repo, dir))
		}
	}
	for _, c := range m.heldElsewhere(repo) {
		note(c, false)
	}
	if !given {
		note(m.opt.Bosses.OfRepo(repo), false)
	}
	return slices.Sorted(maps.Keys(found)), known
}

// limitOf is what belonging to all of owners allows: only the devices each of them does.
func (m *Manager) limitOf(owners []string) (l protocol.MemoryLimit, known bool) {
	l.Whose, known = owners, true
	for _, id := range owners {
		c, ok := m.opt.Bosses.Get(id)
		if !ok {
			return l, false
		}
		switch {
		case len(c.Devices) == 0:
		case !l.Limited:
			l.Limited, l.Devices = true, slices.Sorted(slices.Values(c.Devices))
		default:
			l.Devices = slices.DeleteFunc(l.Devices, func(d string) bool { return !slices.Contains(c.Devices, d) })
		}
	}
	return l, true
}

// heldElsewhere are the categories that other devices said the user put the projects of a repository in, but for what this
// one has the user's own word on by now: a device that is off may still say what was before.
func (m *Manager) heldElsewhere(repo string) []string {
	if m.opt.Peers == nil {
		return nil
	}
	shares := map[string]bool{}
	for _, d := range m.opt.Peers.List() {
		shares[d.Info.DeviceID] = d.Info.SharesProjects
	}
	m.toldMu.Lock()
	defer m.toldMu.Unlock()
	found := map[string]bool{}
	for category, devices := range m.told {
		for id, t := range devices {
			if slices.ContainsFunc(t.Projects, func(p protocol.BossProject) bool {
				return p.Repo == repo && p.Hold == protocol.HoldMain && !p.ByAddress &&
					(!shares[id] || m.opt.Marks == nil || len(m.opt.Marks.Of(projectmarks.RepoKey(repo, p.RepoDir), protocol.MarkBoss).Texts) == 0)
			}) {
				found[category] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// nameBosses adds to a project's memories, as the settings show them, whose it is.
func (m *Manager) nameBosses(v *protocol.MemoryScopeView) {
	if repo, dir, ok := memory.RepoOf(v.Scope); ok && m.opt.Bosses != nil {
		owners, _ := m.ownersOf(repo, dir)
		v.Bosses, v.WereBosses = m.bossNames(owners), m.bossNames(v.WereBosses)
	}
}

// MemoryPlan is where the memories of each project go once the user lets them be shared.
func (m *Manager) MemoryPlan(ctx context.Context) (protocol.MemoryPlan, error) {
	p, err := m.opt.Memory.Plan(ctx)
	for i, x := range p.Projects {
		repo, dir, _ := memory.RepoOf(x.Scope)
		if x.Name == "" {
			p.Projects[i].Name = path.Base(repo + "/" + dir)
		}
		if m.opt.Bosses != nil {
			owners, _ := m.ownersOf(repo, dir)
			p.Projects[i].Bosses = m.bossNames(owners)
		}
	}
	slices.SortStableFunc(p.Projects, func(a, b protocol.MemoryPlanProject) int { return strings.Compare(a.Name, b.Name) })
	return p, err
}

// bossNames are the names of the categories, for the settings.
func (m *Manager) bossNames(ids []string) []string {
	var out []string
	for _, id := range ids {
		if c, ok := m.opt.Bosses.Get(id); ok {
			out = append(out, c.Ways.Name)
		}
	}
	return out
}

// awayMemories is a project of a boss whose memories are only on other devices.
type awayMemories struct {
	name    string
	place   protocol.HubPlace
	devices []string
}

// memoriesAway are the projects the boss of k looks after that are not on this device.
func (m *Manager) memoriesAway(k kin) (out []awayMemories, unseen []string) {
	far, unseen := m.farSpots(k)
	here := m.MemoriesHere()
	for _, p := range far {
		scope := memory.RepoScope(p.Repo, p.RepoDir)
		if p.Hold == protocol.HoldNone || p.Repo == "" || slices.Contains(here, scope) || m.othersHere(k.category, p.Repo) {
			continue
		}
		place := protocol.HubPlace{Repo: p.Repo, RepoDir: p.RepoDir}
		i := slices.IndexFunc(out, func(a awayMemories) bool { return a.place == place })
		if i < 0 {
			i = len(out)
			out = append(out, awayMemories{name: p.Name, place: place})
		}
		out[i].devices = append(out[i].devices, p.device)
	}
	return out, unseen
}

// lookAway has the devices with projects that are not here look into their memories for a boss, and says of each that
// could not why. Nothing of it is kept here.
func (m *Manager) lookAway(ctx context.Context, from protocol.Task, k kin, req protocol.AgentMemoryRequest) (found []protocol.Memory, names map[string]string, notes []string) {
	if !m.opt.Memory.Begun() {
		return nil, nil, []string{"项目的记忆还没开始共用，不在这台设备上的项目查不到。请用户到“设置 → 记忆”里看过清单，点了开始再查"}
	}
	m.askProjects(ctx, k.category, lookWait)
	away, unseen := m.memoriesAway(k)
	names = map[string]string{}
	var places []protocol.HubPlace
	on := map[string]bool{}
	for _, a := range away {
		places = append(places, a.place)
		names[memory.RepoScope(a.place.Repo, a.place.RepoDir)] = a.name
		for _, d := range a.devices {
			on[d] = true
		}
	}
	if len(places) == 0 {
		return nil, names, unseen
	}
	var open []protocol.Device
	for _, d := range m.opt.Peers.List() {
		if !on[d.Info.DeviceID] {
			continue
		}
		why := m.shut(k.category, d)
		if why == "" && !d.Info.SharesMemories {
			why = "上的 Rift 是旧版，更新后才能查"
		}
		if why != "" {
			notes = append(notes, "「"+d.Info.Name+"」"+why)
			continue
		}
		open = append(open, d)
	}
	// What was noted here may not have got there yet.
	if mine, _, err := m.opt.Memory.Look(ctx, slices.Collect(maps.Keys(names)), req); err == nil {
		found = mine
	}
	c := protocol.HubCall{Caller: m.callerOf(from, k, k.category, ""), Places: places, Request: protocol.AgentHubRequest{Action: protocol.HubMemory, Memory: &protocol.AgentMemoryRequest{Action: req.Action, ID: req.ID, Query: req.Query}}}
	for _, r := range m.askAll(ctx, open, c) {
		name := "「" + r.from.Info.Name + "」"
		var no *UserError
		switch {
		case errors.As(r.err, &no):
			notes = append(notes, name+"："+no.Msg)
			continue
		case r.err != nil:
			notes = append(notes, name+"没有回应")
			continue
		case r.Why != "":
			notes = append(notes, name+"："+r.Why)
		}
		if r.More > 0 {
			notes = append(notes, fmt.Sprintf("%s还有 %d 条没有列出，请换更具体的词", name, r.More))
		}
		for _, x := range r.Memories {
			if names[x.Scope] == "" {
				continue
			}
			// Several have the same project: what was changed last is what counts.
			if i := slices.IndexFunc(found, func(o protocol.Memory) bool { return o.ID == x.ID }); i < 0 {
				found = append(found, x)
			} else if x.N > found[i].N {
				found[i] = x
			}
		}
	}
	for _, u := range unseen {
		if !slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, u[:strings.Index(u+"」", "」")]) }) {
			notes = append(notes, u)
		}
	}
	return found, names, notes
}

// memoryAway answers a boss's search or read with what other devices have of the projects that are not here, after what
// this device had to say.
func (m *Manager) memoryAway(ctx context.Context, from protocol.Task, k kin, req protocol.AgentMemoryRequest, here string, herr error) (string, error) {
	found, names, notes := m.lookAway(ctx, from, k, req)
	unseen := ""
	if len(notes) > 0 {
		unseen = "\n\n有些设备没有查到，那里可能有：\n- " + strings.Join(notes, "\n- ")
	}
	if req.Action == protocol.MemoryRead {
		if herr == nil {
			return here, nil
		}
		if len(found) == 0 {
			if unseen == "" {
				return "", herr
			}
			return "", &memory.Error{Status: 404, Msg: herr.Error() + unseen}
		}
		return memory.Describe(found[0], "项目 "+names[found[0].Scope]+"，不在这台设备上，只能看"), nil
	}
	if herr != nil {
		return "", herr
	}
	if len(found) == 0 {
		return here + unseen, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n不在这台设备上的项目，刚去那边查到 %d 条，用 read_memory 看全文。只能看，要改请派任务到那边：", here, len(found))
	for _, x := range found {
		fmt.Fprintf(&b, "\n%s（项目 %s）", memory.Entry(x), names[x.Scope])
	}
	return b.String() + unseen, nil
}

// memoryAsked answers the boss of another device about the projects here that it looks after. What is not for it is
// passed over in silence: it must not even learn that there is something.
func (m *Manager) memoryAsked(ctx context.Context, device string, me kin, c protocol.HubCall) (ans protocol.HubAnswer, err error) {
	req := c.Request.Memory
	if req == nil || req.Action != protocol.MemorySearch && req.Action != protocol.MemoryRead || !m.livesOn(me.category, device, c.Caller) {
		return ans, &UserError{"只有住在那台设备上的总管能查这里的记忆"}
	}
	if m.opt.Memory == nil || m.opt.MemoryOn != nil && !m.opt.MemoryOn() {
		return ans, &UserError{"那台设备关掉了记忆"}
	}
	if !m.opt.Memory.Begun() {
		return ans, &UserError{"项目的记忆还没开始共用"}
	}
	var scopes []string
	for _, p := range m.projectsOf(me.category) {
		r := m.repoAt(p)
		scope := memory.RepoScope(r.remote, r.dir)
		if r.remote == "" || slices.Contains(scopes, scope) || !slices.Contains(c.Places, protocol.HubPlace{Repo: r.remote, RepoDir: r.dir}) {
			continue
		}
		// By the rules both would keep the memories themselves by, but for having the project there.
		st := m.MemoryStand(scope)
		if !st.Has || !st.Sure || st.Limit.Limited && (!slices.Contains(st.Limit.Devices, device) || !slices.Contains(st.Limit.Devices, m.self())) {
			continue
		}
		scopes = append(scopes, scope)
	}
	if len(scopes) == 0 {
		return ans, &UserError{noProject}
	}
	ans.Memories, ans.More, err = m.opt.Memory.Look(ctx, scopes, *req)
	return ans, err
}

// livesOn is whether the caller is the boss of category, or a talk with it, on the device it lives on.
func (m *Manager) livesOn(category, device string, w protocol.HubCaller) bool {
	if m.opt.Bosses == nil || category == "" {
		return false
	}
	c, ok := m.opt.Bosses.Get(category)
	return ok && !c.Off && slices.ContainsFunc(c.Bosses, func(b protocol.BossAt) bool {
		return b.DeviceID == device && (w.Role == protocol.RoleBossChat || w.Role == protocol.RoleBoss && b.TaskID == w.TaskID)
	})
}
