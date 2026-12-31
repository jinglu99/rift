package tasks

import (
	"path"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// checkRefs is msg with a word for the agent below each project the user named in it that this device cannot find in its
// own list or in what the others said of theirs: only the client says what was picked (decision 0294).
func (m *Manager) checkRefs(k kin, msg string) string {
	var far []spot
	var asked bool
	return protocol.CheckProjects(msg, func(r protocol.ProjectRef) string {
		here := m.self() == "" || m.opt.Peers == nil || r.Device == protocol.RefName(m.deviceName(m.self()))
		if here && m.hasRef(r) {
			return ""
		}
		if !asked && m.opt.Bosses != nil {
			far, _ = m.spots(m.categoryOf(k))
			asked = true
		}
		known := false
		for _, p := range far {
			if p.name == "" || protocol.RefName(p.name) != r.Device {
				continue
			}
			known = true
			if (p.Path == r.Path || path.Dir(r.Path) == p.Path) && sameRepo(r, p.Repo, p.RepoDir) {
				return ""
			}
		}
		if here && !known {
			return "Rift 没找到这个项目：可能改了名字或路径，先问用户是哪个"
		}
		if !known {
			return "Rift 现在看不到那台设备上的项目，没能核对，先照用户说的来"
		}
		return "Rift 没找到这个项目：可能改了名字或路径，也可能不归你管，先问用户"
	})
}

// hasRef is whether r is a project here, or a repository in a project group here.
func (m *Manager) hasRef(r protocol.ProjectRef) bool {
	group := path.Dir(r.Path)
	for _, p := range m.opt.Workdirs.Projects() {
		switch p.Path {
		case r.Path:
			at := m.repoAt(r.Path)
			return sameRepo(r, at.remote, at.dir)
		case group:
			if repos, ok := m.groupRepos(group); ok && slices.Contains(repos, path.Base(r.Path)) {
				return true
			}
		}
	}
	return false
}

// sameRepo is whether r may be the project in that repository: where one of them does not say, only the path tells.
func sameRepo(r protocol.ProjectRef, repo, dir string) bool {
	return r.Repo == "" || repo == "" || strings.EqualFold(r.Repo, repo) && r.RepoDir == dir
}
