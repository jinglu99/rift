package tasks

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// looksOnly are the tools, besides those policy knows to only read, that leave every file as it is.
var looksOnly = map[string]bool{
	"WebFetch": true, "WebSearch": true, "Agent": true, "Task": true, "TaskOutput": true, "BashOutput": true, "KillShell": true, "KillBash": true,
	"TaskStop": true, "ToolSearch": true, "Skill": true, "EnterPlanMode": true, policy.AskUserQuestion: true, policy.ExitPlanMode: true, policy.SendImage: true,
}

// onlyRead is whether what came of a task is only something to look at: an answer, a plan or a drawing, and no change to
// code that somebody has to check first. False also means that nobody can tell.
func (m *Manager) onlyRead(ctx context.Context, id string) (bool, error) {
	t, err := m.Task(ctx, id)
	if err != nil {
		return false, err
	}
	// Those it gave work to have changed what they like.
	if len(m.idsWhere(func(o *task) bool { return o.kin.parent == id })) > 0 {
		return false, nil
	}
	calls, err := m.opt.Store.ToolCalls(ctx, id)
	if err != nil {
		return false, err
	}
	own := t.WorktreeOf != ""
	for _, c := range calls {
		switch {
		case policy.Writes(c.Tool):
			p, _ := policy.ToolPath(c.Tool, c.Input)
			if p != "" && !filepath.IsAbs(p) {
				p = filepath.Join(t.Workdir, p)
			}
			if p == "" || !m.writesNoCode(t, own, p) {
				return false, nil
			}
		case own || policy.ReadOnly(c.Tool) || looksOnly[c.Tool] || strings.HasPrefix(c.Tool, "mcp__rift__"):
			// What a command does in a folder of the task's own, git tells.
		case c.Tool == "Bash":
			anywhere := func(string) bool { return true }
			if ok, _ := (policy.Look{Dir: t.Workdir, May: anywhere}).Harmless(commandOf(c.Input)); !ok {
				return false, nil
			}
		default:
			return false, nil
		}
	}
	if !own {
		return true, nil
	}
	if len(t.WorktreeRepos) == 0 {
		return repoWithoutCode(ctx, t.WorktreeOf, t.Workdir, t.Branch), nil
	}
	if slices.ContainsFunc(groupExtras(t), func(rel string) bool { return !forPeople(t.Workdir, rel) }) {
		return false, nil
	}
	for _, r := range t.WorktreeRepos {
		if !repoWithoutCode(ctx, filepath.Join(t.WorktreeOf, r.Name), filepath.Join(t.Workdir, r.Name), t.Branch) {
			return false, nil
		}
	}
	return true, nil
}

// writesNoCode is whether a file the agent of t wrote is none that matters here: one for people, one git tells about, or
// one outside of all projects.
func (m *Manager) writesNoCode(t protocol.Task, own bool, p string) bool {
	in, err := filepath.Rel(t.Workdir, p)
	if err == nil && in != ".." && !strings.HasPrefix(in, "../") {
		return own || forPeople(t.Workdir, in)
	}
	project, ok := m.opt.Workdirs.ProjectFor(filepath.Dir(p))
	if !ok {
		return true
	}
	in, err = filepath.Rel(project.Path, p)
	return err == nil && forPeople(project.Path, in)
}

// repoWithoutCode is whether all that a task changed on its branch and in its folder is for people to read.
func repoWithoutCode(ctx context.Context, src, dir, branch string) bool {
	if branch == "" || missing(src) || missing(dir) {
		return false
	}
	tipOf, err := look(ctx, src, "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return false
	}
	head, err := look(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || head != tipOf {
		return false
	}
	if on, err := look(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err != nil || on != branch {
		return false
	}
	// The oldest note on a branch is its making, unless git has forgotten that.
	moves, err := look(ctx, src, "reflog", "show", "--format=%H %gs", "refs/heads/"+branch)
	if err != nil {
		return false
	}
	lines := strings.Split(moves, "\n")
	from, how, _ := strings.Cut(lines[len(lines)-1], " ")
	if from == "" || !strings.HasPrefix(how, "branch: Created") {
		return false
	}
	files, fresh, err := changesIn(ctx, dir)
	if err != nil {
		return false
	}
	files = append(files, fresh...)
	if from != tipOf {
		out, err := look(ctx, src, "diff", "--name-only", "-z", "--no-renames", from, tipOf)
		if err != nil {
			return false
		}
		files = append(files, strings.FieldsFunc(out, func(r rune) bool { return r == 0 })...)
	}
	if stashes, err := look(ctx, src, "stash", "list", "--format=%gs"); err != nil || strings.Contains(stashes, " on "+branch+":") || strings.Contains(stashes, "On "+branch+":") {
		return false
	}
	if why, err := midway(ctx, src, dir); err != nil || why != "" {
		return false
	}
	if slices.ContainsFunc(files, func(rel string) bool { return !forPeople(dir, rel) }) {
		return false
	}
	// A commit made while this looked would be in none of it.
	now, err := look(ctx, src, "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
	return err == nil && now == tipOf
}

var (
	paperKinds = map[string]bool{".md": true, ".markdown": true, ".pdf": true, ".doc": true, ".docx": true, ".ppt": true, ".pptx": true, ".xls": true, ".xlsx": true}
	// paperPlaces are the folders documents are kept in; elsewhere such a file may be part of a program.
	paperPlaces = map[string]bool{"docs": true, "doc": true, "design": true, "designs": true, "plans": true, "notes": true, "reports": true, "research": true}
	// agentPapers tell agents what to do, which is much like code.
	agentPapers = map[string]bool{"agents.md": true, "claude.md": true, "gemini.md": true, "skill.md": true}
)

// forPeople is whether a file below root is there to be read by people and by nothing else: a document where documents
// are kept, or part of a drawing made with Open Artifacts.
func forPeople(root, rel string) bool {
	rel = filepath.ToSlash(rel)
	parts := strings.Split(rel, "/")
	name := strings.ToLower(parts[len(parts)-1])
	if agentPapers[name] || slices.ContainsFunc(parts[:len(parts)-1], func(p string) bool { return strings.HasPrefix(p, ".") }) {
		return false
	}
	if paperKinds[path.Ext(name)] && (len(parts) == 1 || slices.ContainsFunc(parts[:len(parts)-1], func(p string) bool { return paperPlaces[strings.ToLower(p)] })) {
		return true
	}
	// A drawing written by hand has the same parts, but none of the notes the tool keeps on this computer.
	if len(parts) > 4 && parts[0] == "design" && parts[3] == "project" {
		if f, err := os.Lstat(filepath.Join(root, "design", parts[1], parts[2], "project", "canvas.json")); err == nil && f.Mode().IsRegular() {
			return true
		}
	}
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		// It is on this computer only: git does not keep it.
		if f, err := os.Lstat(filepath.Join(root, filepath.FromSlash(d), ".artifact.json")); err == nil && f.Mode().IsRegular() {
			return true
		}
	}
	return false
}
