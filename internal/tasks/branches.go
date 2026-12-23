package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// maxFound is how many branches one search answers; nobody reads on past that.
const maxFound = 60

// WorktreeBranches finds the branches of the project in workdir, or of all repositories of the project group there,
// whose name contains every word of q. They are sorted here, as only the first of them are sent.
func (m *Manager) WorktreeBranches(ctx context.Context, workdir, q string, sort protocol.BranchSort) (protocol.WorktreeBranches, error) {
	none := protocol.WorktreeBranches{}
	if fi, err := os.Stat(workdir); err != nil || !fi.IsDir() || !m.allowed("", workdir, "") {
		return none, &UserError{"这个目录不在允许的工作目录里：" + workdir}
	}
	switch sort {
	case "", protocol.BranchShared, protocol.BranchRecent, protocol.BranchName:
	default:
		return none, &UserError{"不支持的排序方式：" + string(sort)}
	}
	repos, group := m.groupRepos(workdir)
	if !group {
		repos = []string{""}
	}
	if len(repos) > maxGroupRepos {
		repos = repos[:maxGroupRepos]
	}
	lists := make([][]foundBranch, len(repos))
	errs := make([]error, len(repos))
	words := strings.Fields(strings.ToLower(q))
	eachRepo(len(repos), func(i int) {
		lists[i], errs[i] = findBranches(ctx, filepath.Join(workdir, repos[i]), words)
	})
	byName := map[string]*foundBranch{}
	where := map[string][]string{}
	for i, list := range lists {
		if errs[i] != nil {
			if !group {
				return none, errs[i]
			}
			continue // one broken repository must not hide the branches of the others
		}
		for _, b := range list {
			if old := byName[b.name]; old == nil {
				byName[b.name] = &b
			} else {
				old.at = max(old.at, b.at)
			}
			where[b.name] = append(where[b.name], repos[i])
		}
	}
	all := make([]*foundBranch, 0, len(byName))
	for _, b := range byName {
		all = append(all, b)
	}
	slices.SortFunc(all, func(a, b *foundBranch) int {
		if d := len(where[b.name]) - len(where[a.name]); d != 0 && (sort == "" || sort == protocol.BranchShared) {
			return d
		}
		if d := strings.Compare(b.at, a.at); d != 0 && sort != protocol.BranchName {
			return d
		}
		if d := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	out := protocol.WorktreeBranches{Branches: []protocol.WorktreeBranch{}, More: len(all) > maxFound}
	for _, b := range all[:min(len(all), maxFound)] {
		wb := protocol.WorktreeBranch{Name: b.name}
		if group {
			wb.Repos = where[b.name]
		}
		out.Branches = append(out.Branches, wb)
	}
	return out, nil
}

// foundBranch is a branch and when its last commit was made, in a form that sorts by time.
type foundBranch struct{ name, at string }

// findBranches lists the local and remote-tracking branches in dir whose name contains every word, all in lower case.
func findBranches(ctx context.Context, dir string, words []string) ([]foundBranch, error) {
	out, err := git(ctx, dir, nil, "for-each-ref", "--format=%(committerdate:format:%Y%m%d%H%M%S) %(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	var found []foundBranch
	for line := range strings.SplitSeq(out, "\n") {
		at, ref, _ := strings.Cut(line, " ")
		name, local := strings.CutPrefix(ref, "refs/heads/")
		if !local {
			var remote bool
			if name, remote = strings.CutPrefix(ref, "refs/remotes/"); !remote || strings.HasSuffix(name, "/HEAD") {
				continue
			}
		}
		lower := strings.ToLower(name)
		if lookupName(name) && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(lower, w) }) {
			found = append(found, foundBranch{name, at})
		}
	}
	return found, nil
}
