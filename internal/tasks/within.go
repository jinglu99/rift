package tasks

import (
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/agent"
	"rift/internal/memory"
	"rift/internal/protocol"
)

// categoryOfProject is the category of the project at path: the one the user put it in, or else the one its repository's
// address says (decision 0207). Empty when it is in none.
func (m *Manager) categoryOfProject(path string) string {
	if m.opt.Bosses == nil || path == "" {
		return ""
	}
	if c := m.opt.Bosses.Of(path); c != "" {
		return c
	}
	return m.byAddress(path)
}

// byAddress is the category the addresses of a project's repositories belong to.
func (m *Manager) byAddress(path string) string {
	if !m.opt.Bosses.Sorts() {
		return ""
	}
	found := ""
	for _, repo := range m.reposOf(path) {
		// Of several repositories in one folder, one whose work is kept to some devices keeps the folder there.
		if c := m.opt.Bosses.OfRepo(repo); c != "" && (found == "" || len(m.devicesOf(found)) == 0 && len(m.devicesOf(c)) > 0) {
			found = c
		}
	}
	return found
}

// looksAfter is whether the boss of category has a say in the project at path: it belongs to it, or it looks after it as
// well (decision 0215). That ends while it could do the work on devices the project must not get to.
func (m *Manager) looksAfter(category, path string) bool {
	main := m.categoryOfProject(path)
	if category == main || m.opt.Bosses == nil {
		return category == main
	}
	return path != "" && slices.Contains(m.opt.Bosses.AlsoOf(path), category) && m.wider(category, main) == nil
}

// wider says why the boss of category may not look after what belongs to main; nil when it may.
func (m *Manager) wider(category, main string) error {
	in, mine := m.devicesOf(main), m.devicesOf(category)
	if len(in) == 0 {
		return nil
	}
	c, _ := m.opt.Bosses.Get(category)
	of, _ := m.opt.Bosses.Get(main)
	what := "这个项目归「" + of.Ways.Name + "」，只能在 " + m.deviceNames(in) + " 上做"
	if len(mine) == 0 {
		return &UserError{what + "，而「" + c.Ways.Name + "」不限设备。先给它限定设备，再一起负责"}
	}
	if more := slices.DeleteFunc(slices.Clone(mine), func(id string) bool { return slices.Contains(in, id) }); len(more) > 0 {
		return &UserError{what + "，而「" + c.Ways.Name + "」还能用 " + m.deviceNames(more) + "。先给它限定设备，再一起负责"}
	}
	return nil
}

// fits refuses projects a boss is to look after as well where its devices are too many.
func (m *Manager) fits(id string, ch protocol.CategoryChange) error {
	now, _ := m.opt.Bosses.Get(id)
	var more []string
	if ch.Also != nil {
		more = *ch.Also
	}
	// Named by the boss itself, one of another's becomes one of both.
	if ch.Ways != nil && ch.Ways.AddProject != "" && !slices.Contains(now.Projects, ch.Ways.AddProject) {
		more = append(slices.Clone(more), ch.Ways.AddProject)
	}
	for _, p := range more {
		if slices.Contains(now.Also, p) || m.categoryOfProject(p) == id {
			continue
		}
		if err := m.wider(id, m.categoryOfProject(p)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) deviceNames(ids []string) string {
	var names []string
	for _, id := range ids {
		names = append(names, m.deviceName(id))
	}
	return strings.Join(names, "、")
}

// beyond is outside for a task of kin k, which has to keep to the limits of the boss it works for and of the one its
// project belongs to.
func (m *Manager) beyond(k kin, agentDevice, via string) error {
	works := m.categoryOf(k)
	if err := m.outside(works, agentDevice, via); err != nil || k.bossy() || k.device != "" {
		return err
	}
	if main := m.categoryOfProject(m.projectOf(k.place)); main != works {
		return m.outside(main, agentDevice, via)
	}
	return nil
}

// reposOf are the addresses of the repositories of the project at path, as last read; it waits for git only the first
// time.
func (m *Manager) reposOf(path string) []string {
	r := m.repoAt(path)
	if r.inRepo || len(r.repos) == 0 {
		return []string{r.remote}
	}
	var out []string
	for _, name := range r.repos {
		out = append(out, m.repoAt(filepath.Join(path, name)).remote)
	}
	return out
}

func (m *Manager) repoAt(path string) projectRepo {
	m.repoMu.Lock()
	r := m.repoCache[path]
	old := r != nil && r.reading == nil && !m.now().Before(r.expires)
	first := r == nil || r.reading != nil
	m.repoMu.Unlock()
	read := func() { m.addRepos([]protocol.Project{{Path: path}}) }
	if first {
		read()
	} else if old {
		go read()
	}
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	r = m.repoCache[path]
	return projectRepo{remote: r.remote, dir: r.dir, repos: slices.Clone(r.repos), inRepo: r.inRepo, known: r.known}
}

// projectsOf are the projects here of a category, whichever way they belong to it.
func (m *Manager) projectsOf(category string) []string {
	out := []string{}
	for _, p := range m.opt.Workdirs.Projects() {
		if m.looksAfter(category, p.Path) {
			out = append(out, p.Path)
		}
	}
	return out
}

// whole is c with the projects its addresses find here.
func (m *Manager) whole(c protocol.Category) protocol.Category {
	c.Matched = slices.DeleteFunc(m.projectsOf(c.ID), func(p string) bool {
		return slices.Contains(c.Projects, p) || m.categoryOfProject(p) != c.ID
	})
	// Its address may have made one its own since.
	c.Also = slices.DeleteFunc(append([]string{}, c.Also...), func(p string) bool { return m.categoryOfProject(p) == c.ID })
	return c
}

func (m *Manager) devicesOf(category string) []string {
	if m.opt.Bosses == nil || category == "" {
		return nil
	}
	c, _ := m.opt.Bosses.Get(category)
	return c.Devices
}

func (m *Manager) self() string {
	if m.opt.SelfDeviceID == nil {
		return ""
	}
	return m.opt.SelfDeviceID()
}

func (m *Manager) deviceName(id string) string {
	if m.opt.DeviceName != nil {
		if n := m.opt.DeviceName(id); n != "" {
			return n
		}
	}
	return "一台已经不在的设备"
}

// outside says why work of a category may not be done here, with the agent on agentDevice, or with its model requests
// going through via; both are empty for this device. nil when it may.
func (m *Manager) outside(category, agentDevice, via string) error {
	in := m.devicesOf(category)
	if len(in) == 0 {
		return nil
	}
	c, _ := m.opt.Bosses.Get(category)
	only := "「" + c.Ways.Name + "」的事只能在 " + m.deviceNames(in) + " 上做"
	switch self := m.self(); {
	case self == "":
		return &UserError{only + "。这台设备还没有登录，认不出是不是其中一台，登录后再试"}
	case !slices.Contains(in, self):
		return &UserError{only + "，这台设备不在里面。请到那台设备上做，或者在“设置 → 总管”里修改"}
	case agentDevice != "" && !slices.Contains(in, agentDevice):
		return &UserError{only + "，不能用 " + m.deviceName(agentDevice) + " 上的 Agent"}
	case via != "" && !slices.Contains(in, via):
		return &UserError{only + "，但这个模型供应商要经 " + m.deviceName(via) + " 转发。请改用这台设备能直接连上的供应商"}
	}
	return nil
}

// stays says why task t may not go on as it is now: where it is, or what model it uses.
func (m *Manager) stays(t *task) error {
	if err := m.beyond(t.kin, t.t.AgentDeviceID, ""); err != nil {
		return err
	}
	return m.beyondOwn(t.kin, t.t)
}

// MayRelay says why the model requests of a task may not go through device now; the rule may have changed since its
// process started.
func (m *Manager) MayRelay(taskID, device string) error {
	k, ok := m.kinship(taskID)
	if !ok {
		return nil
	}
	return m.beyond(k, "", device)
}

// MayRemember is whether device may have the memories of a scope.
func (m *Manager) MayRemember(scope, device string) bool {
	if m.opt.Bosses == nil {
		return true
	}
	if id, ok := memory.CategoryOf(scope); ok {
		in := m.devicesOf(id)
		return len(in) == 0 || slices.Contains(in, device)
	}
	repo, ok := memory.RepoOf(scope)
	if !ok {
		return true
	}
	category := ""
	for _, p := range m.opt.Workdirs.Projects() {
		if c := m.opt.Bosses.Of(p.Path); c != "" && slices.Contains(m.reposOf(p.Path), repo) {
			category = c
			break
		}
	}
	if category == "" {
		category = orElse(m.markedFor(repo), orElse(m.heldElsewhere(repo), m.opt.Bosses.OfRepo(repo)))
	}
	in := m.devicesOf(category)
	return len(in) == 0 || slices.Contains(in, device)
}

// extensionKey is how a category names a skill or an MCP server.
func extensionKey(kind protocol.ExtensionKind, name string) string { return string(kind) + ":" + name }

// kept is which categories a skill or an MCP server is only for.
func (m *Manager) keptFor(key string) []protocol.Category {
	if m.opt.Bosses == nil {
		return nil
	}
	return slices.DeleteFunc(m.opt.Bosses.List(), func(c protocol.Category) bool { return !slices.Contains(c.Extensions, key) })
}

// MayCopy says why another device may not have a skill or an MCP server of this one.
func (m *Manager) MayCopy(kind protocol.ExtensionKind, name, device string) error {
	for _, c := range m.keptFor(extensionKey(kind, name)) {
		if len(c.Devices) > 0 && !slices.Contains(c.Devices, device) {
			return &UserError{name + " 只给「" + c.Ways.Name + "」用，那台设备不在「" + c.Ways.Name + "」能用的设备里，不能复制过去"}
		}
	}
	return nil
}

// only leaves out of x what is for other categories than that of t.
func (m *Manager) only(t *task, x *agent.Extensions) {
	if x == nil {
		return
	}
	mine := m.categoryOf(t.kin)
	foreign := func(kind protocol.ExtensionKind, name string) bool {
		cs := m.keptFor(extensionKey(kind, name))
		return len(cs) > 0 && !slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == mine })
	}
	x.Skills = slices.DeleteFunc(x.Skills, func(s agent.SkillDir) bool { return foreign(protocol.ExtensionSkill, s.Name) })
	for name := range x.MCP {
		if foreign(protocol.ExtensionMCP, name) {
			delete(x.MCP, name)
		}
	}
}
