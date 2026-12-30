package tasks

import (
	"cmp"
	"context"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"rift/internal/boss"
	"rift/internal/projectmarks"
	"rift/internal/protocol"
)

// markKeys is what the projects of this device go by on all of them, by path, by the same rules as sameProjects; it
// leaves out those that cannot be told now. A folder in no repository goes by its place alone, whatever it is called,
// unless the user put it with another.
func (m *Manager) markKeys(projects []protocol.Project) map[string]string {
	all := map[string]protocol.Project{}
	for _, p := range projects {
		all[p.Path] = p
	}
	out := map[string]string{}
	for path := range all {
		if key, ok := m.markKey(path, all); ok {
			out[path] = key
		}
	}
	return out
}

func (m *Manager) markKey(path string, all map[string]protocol.Project) (string, bool) {
	self := m.self()
	chain := []string{path}
	for {
		at := chain[len(chain)-1]
		g := all[at].Group
		if g.Mode == protocol.GroupAlone {
			return projectmarks.DirKey(self, at), true
		}
		if g.Mode == protocol.GroupWith && g.DeviceID != "" && g.DeviceID != self {
			key, said := m.opt.Marks.Found(g.DeviceID, g.Path)
			if key != "" || !said && !m.departed(g.DeviceID) {
				return key, said
			}
		} else if _, there := all[g.Path]; g.Mode == protocol.GroupWith && there && g.Path != at {
			back := slices.Index(chain, g.Path)
			if back < 0 {
				chain = append(chain, g.Path)
				continue
			}
			// Put with one another in a circle: one of them is taken as put with nobody.
			at = slices.Min(chain[back:])
		}
		r := m.repoAt(at)
		if r.remote != "" {
			return projectmarks.RepoKey(r.remote, r.dir), true
		}
		return projectmarks.DirKey(self, at), r.known
	}
}

// meetRepos has the repositories nobody asked for yet read at the same time. A project just added may be about to get
// its repository: once done is called, whoever asks next is not told that it has none, but has it read again.
func (m *Manager) meetRepos(projects []protocol.Project) (done func()) {
	m.repoMu.Lock()
	unread := slices.DeleteFunc(slices.Clone(projects), func(p protocol.Project) bool { return m.repoCache[p.Path] != nil })
	m.repoMu.Unlock()
	if len(unread) > 0 {
		m.addRepos(unread)
	}
	return func() {
		for _, p := range unread {
			if p.Repo == "" {
				m.forgetRepo(p.Path)
			}
		}
	}
}

// departed is whether a device is known to be none of the account's any more.
func (m *Manager) departed(device string) bool {
	return m.opt.Peers != nil && !m.opt.Peers.Unlisted() && m.self() != "" && !slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool { return d.Info.DeviceID == device })
}

// PutWith are the paths of the projects on a device that the user put projects of this one with.
func (m *Manager) PutWith(device string) []string {
	var out []string
	for _, p := range m.opt.Workdirs.Projects() {
		if p.Group.Mode == protocol.GroupWith && p.Group.DeviceID == device && !slices.Contains(out, p.Group.Path) {
			out = append(out, p.Group.Path)
		}
	}
	slices.Sort(out)
	return out
}

// MarkKeysAt is what the projects at these paths here go by, for a device that has one put with them.
func (m *Manager) MarkKeysAt(paths []string) map[string]string {
	projects := m.opt.Workdirs.Projects()
	keys, out := m.markKeys(projects), map[string]string{}
	for _, path := range paths {
		if key, ok := keys[path]; ok {
			out[path] = key
		} else if !slices.ContainsFunc(projects, func(p protocol.Project) bool { return p.Path == path }) {
			out[path] = ""
		}
	}
	return out
}

// FollowProjects brings the projects here together with what the user said of them on any device: what they changed here
// goes for all devices, what they changed elsewhere is so here from now on (decision 0272).
func (m *Manager) FollowProjects() {
	if m.opt.Marks == nil || m.closing.Load() {
		return
	}
	m.followMu.Lock()
	defer m.followMu.Unlock()
	projects := m.opt.Workdirs.Projects()
	defer m.meetRepos(projects)()
	keys := m.markKeys(projects)
	copies := map[string]int{}
	for _, key := range keys {
		copies[key]++
	}
	fresh := map[string]map[string]bool{}
	for _, p := range projects {
		key, ok := keys[p.Path]
		if !ok {
			continue
		}
		f, err := m.opt.Marks.Take(p.Path, key, m.markedHere(p.Path, copies[key] == 1))
		if err != nil {
			log.Printf("project %s: note its settings for all devices: %v", p.Path, err)
			continue
		}
		fresh[p.Path] = f
	}
	changed := false
	for _, p := range projects {
		f, ok := fresh[p.Path]
		if !ok {
			continue
		}
		news, err := m.follow(p.Path, keys[p.Path], copies[keys[p.Path]] == 1, f)
		if err != nil {
			log.Printf("project %s: go by its settings of all devices: %v", p.Path, err)
		}
		changed = changed || news
	}
	if err := m.opt.Marks.Gone(func(path string) bool {
		return slices.ContainsFunc(projects, func(p protocol.Project) bool { return p.Path == path })
	}); err != nil {
		log.Printf("settings of projects: %v", err)
	}
	if changed {
		m.broadcast(Notice{Projects: true})
		// Whose limits hold for the work there, and what may begin in it, is another matter now.
		m.pumps.Go(func() { m.keepToLimits(context.Background()) })
		m.lineAgain()
	}
}

// ProjectsSaid follows what another device told of, and has clients read it again.
func (m *Manager) ProjectsSaid() {
	m.FollowProjects()
	m.broadcast(Notice{Projects: true})
}

// ProjectMarks is what the user set for projects on all of their devices.
func (m *Manager) ProjectMarks() []protocol.ProjectMarkView {
	if m.opt.Marks == nil {
		return []protocol.ProjectMarkView{}
	}
	return m.opt.Marks.View()
}

// MuteProjects has all devices keep quiet of projects, or no longer.
func (m *Manager) MuteProjects(req protocol.MuteProjectsRequest) ([]protocol.ProjectMarkView, error) {
	if m.opt.Marks == nil {
		return nil, &UserError{"这台设备还不支持"}
	}
	if err := m.opt.Marks.Mute(req); err != nil {
		return nil, err
	}
	m.broadcast(Notice{Projects: true})
	return m.opt.Marks.View(), nil
}

// markedHere is what the user set for the project at path as this device has it. Several copies of one project on a
// device keep names of their own: they are told apart by them.
func (m *Manager) markedHere(path string, named bool) map[string]string {
	has := map[string]string{}
	if p, ok := m.projectAt(path); ok && named {
		has[protocol.MarkName] = ""
		if !p.DefaultName {
			has[protocol.MarkName] = p.Name
		}
	}
	if m.opt.Bosses == nil {
		return has
	}
	main, also := m.opt.Bosses.Placed(path)
	has[protocol.MarkBoss] = main
	for _, c := range m.opt.Bosses.List() {
		has[protocol.MarkAlso+c.ID] = "0"
		if slices.Contains(also, c.ID) {
			has[protocol.MarkAlso+c.ID] = "1"
		}
	}
	return has
}

func (m *Manager) projectAt(path string) (protocol.Project, bool) {
	all := m.opt.Workdirs.Projects()
	i := slices.IndexFunc(all, func(p protocol.Project) bool { return p.Path == path })
	if i < 0 {
		return protocol.Project{}, false
	}
	return all[i], true
}

// follow has the project at path go by what was said of it. Caller holds followMu.
func (m *Manager) follow(path, key string, named bool, fresh map[string]bool) (changed bool, err error) {
	has, keeps := m.markedHere(path, named), map[string]string{}
	want := maps.Clone(has)
	for field, mine := range has {
		said := m.opt.Marks.Of(key, field)
		if field != protocol.MarkBoss {
			if text, ok := said.Plain(field, mine); ok {
				want[field] = text
			}
			continue
		}
		if m.opt.Marks.Keeps(path, key, field, said.ID) {
			keeps[field] = said.ID
			continue
		}
		text, sure := m.whose(said, mine)
		if text != mine && (said.Early || fresh[field] && mine != "") && m.looser(orElse(text, m.byAddress(path)), orElse(mine, m.byAddress(path))) {
			// The user had it kept to fewer devices or models here, and nobody has asked them about it since.
			keeps[field] = said.ID
			continue
		}
		want[field] = text
		if sure && len(said.Texts) > 1 {
			// Other limits by then must not have it change hands again.
			if err := m.opt.Marks.Say(key, field, text); err != nil {
				return false, err
			}
		}
	}
	if name, ok := want[protocol.MarkName]; ok && name != has[protocol.MarkName] {
		if err := m.opt.Workdirs.SetName(path, name); err != nil {
			return false, err
		}
		changed = true
	}
	if m.opt.Bosses != nil {
		var also []string
		moved := want[protocol.MarkBoss] != has[protocol.MarkBoss]
		for field, text := range want {
			c, ok := strings.CutPrefix(field, protocol.MarkAlso)
			if ok && text == "1" && c != want[protocol.MarkBoss] {
				also = append(also, c)
			}
		}
		for field, text := range want {
			c, ok := strings.CutPrefix(field, protocol.MarkAlso)
			moved = moved || ok && (text == "1" && c != want[protocol.MarkBoss]) != (has[field] == "1")
		}
		if moved {
			if err := m.opt.Bosses.Place(path, want[protocol.MarkBoss], also); err != nil {
				return changed, err
			}
			changed = true
		}
	}
	return changed, m.opt.Marks.Done(path, key, m.markedHere(path, named), keeps)
}

// looser is whether work of category could go to devices or models (decision 0268) that work of main may not.
func (m *Manager) looser(category, main string) bool {
	if m.wider(category, main) != nil {
		return true
	}
	c, _ := m.opt.Bosses.Get(category)
	of, _ := m.opt.Bosses.Get(main)
	return of.Models != nil && of.Models.On && (c.Models == nil || !c.Models.Within(*of.Models))
}

// whose is the category a project belongs to, of those said of it apart from each other: the one whose work is kept to
// the fewest devices, then one that is kept to some models, then none, then the one said last. mine is the one it is in
// here. sure is false while it may still come out otherwise, or stays with mine for want of a better reason.
func (m *Manager) whose(said projectmarks.Said, mine string) (category string, sure bool) {
	limit, free := map[string]int{}, map[string]int{}
	for _, c := range said.Texts {
		k, known := m.opt.Bosses.Get(c)
		if k.Models == nil || !k.Models.On {
			free[c] = 1
		}
		switch {
		case c == "":
			limit[c] = boss.AnyDevice
		case !known:
			// It was made on another device, which will have told of it by next time.
			return mine, false
		case len(k.Devices) == 0:
			limit[c] = boss.AnyDevice + free[c]
		default:
			limit[c] = len(k.Devices)
		}
	}
	if len(said.Texts) == 0 {
		return mine, false
	}
	if !said.Early || mine == "" {
		return slices.MinFunc(said.Texts, func(a, b string) int { return cmp.Or(cmp.Compare(limit[a], limit[b]), cmp.Compare(free[a], free[b])) }), !said.Early
	}
	// Each device had one of its own before they told each other: only one that is stricter than all others counts.
	for _, c := range said.Texts {
		if !slices.ContainsFunc(said.Texts, func(o string) bool { return o != c && (m.looser(c, o) || !m.looser(o, c)) }) {
			return c, true
		}
	}
	return mine, false
}

// saidOf is what the user said, on whichever device, of a project of another device as that told of it; ok is false where
// they said nothing, or it cannot be told from here.
func (m *Manager) saidOf(category string, p spot) (hold protocol.ProjectHold, theirs, ok bool) {
	key := farKey(p)
	if m.opt.Marks == nil || key == "" {
		return "", false, false
	}
	said := m.opt.Marks.Of(key, protocol.MarkBoss)
	if said.Early || len(said.Texts) == 0 {
		return "", false, false
	}
	main, _ := m.whose(said, "")
	main = orElse(main, m.opt.Bosses.OfRepo(p.Repo))
	if main == category {
		return protocol.HoldMain, false, true
	}
	if t, _ := m.opt.Marks.Of(key, protocol.MarkAlso+category).Plain(protocol.MarkAlso, ""); t == "1" && m.wider(category, main) == nil {
		return protocol.HoldAlso, false, true
	}
	return protocol.HoldNone, main != "", true
}

// farKey is what a project of another device goes by; empty for one put with a third, which only that device can tell.
func farKey(p spot) string {
	switch {
	case p.Group.Mode == protocol.GroupWith:
		return ""
	case p.Repo == "" || p.Group.Mode == protocol.GroupAlone:
		return projectmarks.DirKey(p.device, p.Path)
	}
	return projectmarks.RepoKey(p.Repo, p.RepoDir)
}

// markedFor is the category the user put a repository in, on whichever device; of several folders in it, the one kept to
// the fewest devices counts.
func (m *Manager) markedFor(repo string) string {
	if m.opt.Marks == nil || repo == "" {
		return ""
	}
	found, least := "", 0
	for _, key := range m.opt.Marks.In(projectmarks.RepoKey(repo, "")) {
		c, _ := m.whose(m.opt.Marks.Of(key, protocol.MarkBoss), "")
		if n := len(m.devicesOf(c)); c != "" && (found == "" || n > 0 && (least == 0 || n < least)) {
			found, least = c, n
		}
	}
	return found
}

// takeable is the project only other devices have that the boss of me means by want, which it may be given; the error
// says why not.
func (m *Manager) takeable(me kin, want string) ([]spot, error) {
	far, _ := m.farSpots(me)
	var out []spot
	keys := map[string]bool{}
	for _, p := range far {
		if p.called(want) && p.Hold == protocol.HoldNone {
			out = append(out, p)
			keys[farKey(p)] = true
		}
	}
	if len(out) == 0 {
		text, found := m.whereabouts(me, want)
		if !found {
			text = "这台设备上没有这个项目：" + want + "。" + text
		}
		return nil, &UserError{text}
	}
	if len(keys) > 1 {
		var at []string
		for _, p := range out {
			at = append(at, p.Path+"（「"+p.name+"」）")
		}
		return nil, &UserError{"有几个项目都叫这个名字，请写路径：" + strings.Join(at, "、")}
	}
	const byHand = "请用户在“设置 → 总管”里加。"
	if m.opt.Marks == nil || keys[""] {
		return nil, &UserError{"「" + want + "」在「" + out[0].name + "」上，不能从这里加。" + byHand}
	}
	devs := m.opt.Peers.List()
	for _, p := range out {
		if !slices.ContainsFunc(devs, func(d protocol.Device) bool { return d.Info.DeviceID == p.device && d.Info.SharesProjects }) {
			return nil, &UserError{"「" + want + "」在「" + p.name + "」上，那里的 Rift 是旧版，不能从这里加。先更新它，或者" + byHand}
		}
	}
	return out, nil
}

// refusedAnyway is whether the project a boss is to look after cannot be given to it, so that there is nothing to ask the
// user about.
func (m *Manager) refusedAnyway(me kin, ch *protocol.WaysChange) bool {
	if ch == nil || ch.AddProject == "" {
		return false
	}
	clean := m.cleanWays(*ch)
	if m.isHere(clean.AddProject) {
		return m.fits(me.category, protocol.CategoryChange{Ways: &clean}) != nil
	}
	_, err := m.takeable(me, clean.AddProject)
	return err != nil
}

func (m *Manager) isHere(path string) bool {
	_, ok := m.projectAt(path)
	return ok
}

// takeFar has the boss look after a project only other devices have, which the user agreed to, and says since when that is
// so there.
func (m *Manager) takeFar(ctx context.Context, me kin, want string, at []spot) (string, error) {
	if err := m.opt.Marks.Say(farKey(at[0]), protocol.MarkBoss, me.category); err != nil {
		return "", err
	}
	m.broadcast(Notice{Projects: true})
	waits := func() (names []string) {
		far, _ := m.farSpots(me)
		for _, p := range at {
			if !slices.ContainsFunc(far, func(x spot) bool {
				return x.device == p.device && x.Path == p.Path && x.Hold == protocol.HoldMain && x.old == ""
			}) {
				names = append(names, "「"+p.name+"」")
			}
		}
		return names
	}
	online := slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool {
		return d.Online && slices.ContainsFunc(at, func(p spot) bool { return p.device == d.Info.DeviceID })
	})
	for i := 0; online && i < 10 && len(waits()) > 0 && ctx.Err() == nil; i++ {
		time.Sleep(200 * time.Millisecond)
		m.askProjects(ctx, me.category, 0)
	}
	if names := waits(); len(names) > 0 {
		return "「" + want + "」归你管了。" + strings.Join(names, "、") + "现在离线或者没有回应，连上以后那里才会照做，在那之前派到那里会被拒绝。", nil
	}
	return "「" + want + "」归你管了，在「" + at[0].name + "」上。", nil
}
