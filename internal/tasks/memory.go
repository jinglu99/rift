package tasks

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/agent"
	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// Memory is what this device remembers for its owner's agents (memory.Service in production).
type Memory interface {
	// Agent does what an agent asks for within r; note is set when something changed.
	Agent(ctx context.Context, r memory.Reach, req protocol.AgentMemoryRequest, w memory.Writer) (text string, note *protocol.MemoryNote, err error)
	// Adopt gives what a folder remembered to the repository it has become part of.
	Adopt(ctx context.Context, folder, repo string) error
	// Join is Adopt also where other devices share the repository's: the user has seen where the memories go.
	Join(ctx context.Context, folder, repo string) error
	// Brief is what an agent with reach r, in the category of that name, is told at its start.
	Brief(ctx context.Context, r memory.Reach, category string) (string, error)
	// Look is what a boss on another device finds in scopes; more is how many were left out.
	Look(ctx context.Context, scopes []string, req protocol.AgentMemoryRequest) (found []protocol.Memory, more int, err error)
	Scope(ctx context.Context, scope string) (protocol.MemoryScopeView, error)
	// Plan is where the memories of projects go once the user lets them be shared, and Begun whether they have.
	Plan(ctx context.Context) (protocol.MemoryPlan, error)
	Begun() bool
	// Undo takes back the change that made version, unless there has been another since.
	Undo(ctx context.Context, id, version string) error
	// Scopes are all that hold a memory here or are shared.
	Scopes(ctx context.Context) ([]string, error)
	// LegacyPending is whether Claude Code has memories of its own of the project at paths, not decided about yet.
	LegacyPending(ctx context.Context, paths []string) (bool, error)
	Legacy(ctx context.Context, paths []string, project string) (protocol.LegacyProject, error)
	// ImportLegacy copies files of those into project and settles the rest.
	ImportLegacy(ctx context.Context, paths []string, project string, files []string) (protocol.ImportMemoriesResponse, error)
}

// memoryElsewhere stands in a conversation's record for text of a memory: deleting the memory must delete all of it.
const memoryElsewhere = "（内容在记忆里，不留在对话记录中）"

var errRepoUnknown = &memory.Error{Status: 503, Msg: "暂时读不出这个项目属于哪个仓库，请稍后再试"}

// AgentMemory answers a memory tool of the token's task: the owner's own, its agent here and running.
func (m *Manager) AgentMemory(ctx context.Context, token string, req protocol.AgentMemoryRequest) (string, error) {
	t := m.taskByToken(token)
	if token == "" || t == nil || m.opt.Memory == nil {
		return "", ErrAgentToken
	}
	if err := t.lock(); err != nil {
		return "", ErrAgentToken
	}
	own := t.remembers && t.sess != nil
	reachOf := m.memoryReach(t)
	w := memory.Writer{TaskID: t.t.ID, TaskTitle: t.t.Title}
	from, k := t.t, t.kin
	t.mu.Unlock()
	if !own {
		return "", ErrAgentToken
	}
	reach, _, err := reachOf(ctx)
	if err != nil {
		return "", err
	}
	text, note, err := m.opt.Memory.Agent(ctx, reach, req, w)
	if (req.Action == protocol.MemorySearch || req.Action == protocol.MemoryRead) && k.bossy() && k.device == "" && reach.Category != "" && m.opt.Peers != nil {
		return m.memoryAway(ctx, from, k, req, text, err)
	}
	if err != nil || note == nil {
		return text, err
	}
	if t.lock() == nil {
		// The change is made: a conversation that cannot say so is no reason to tell the agent it failed.
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventMemory, Memory: note}); err != nil {
			log.Printf("task %s: note a memory: %v", w.TaskID, err)
		}
		t.mu.Unlock()
	}
	return text, nil
}

// remembers is whether the task's next agent gets Rift's memory: only the owner's own, running here. Claude Code goes
// on with its own in a project where that has something the user has not decided about: switched over, it would seem to
// have forgotten everything. Caller holds t.mu or owns t.
func (m *Manager) remembers(ctx context.Context, t *task) bool {
	t.keepsOwnMemory = false
	if m.opt.Memory == nil || m.opt.MemoryOn != nil && !m.opt.MemoryOn() || !m.ownAgent(t) {
		return false
	}
	if t.t.Agent != protocol.AgentClaudeCode || t.t.Chat {
		return true
	}
	pending, err := m.opt.Memory.LegacyPending(ctx, m.legacyPaths(ctx, m.projectDir(t)))
	if err != nil {
		log.Printf("task %s: look for Claude Code's own memories: %v", t.t.ID, err)
	}
	t.keepsOwnMemory = pending
	return !pending
}

// projectDir is the project a task is in: it may work in a folder inside, in a worktree, or name it by a link. Caller
// holds t.mu or owns t.
func (m *Manager) projectDir(t *task) string {
	dir := t.t.Workdir
	if t.t.WorktreeOf != "" {
		dir = t.t.WorktreeOf
	}
	if p, ok := m.opt.Workdirs.ProjectFor(dir); ok {
		return p.Path
	}
	return dir
}

// legacyPaths are the folders Claude Code may have filed the memories of the project in dir under: its own, and that of
// the repository's first checkout, which all worktrees and subfolders share.
func (m *Manager) legacyPaths(ctx context.Context, dir string) []string {
	paths := []string{dir}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return paths
	}
	if real != dir {
		paths = append(paths, real)
	}
	if !inRepo(real) {
		return paths
	}
	ctx, cancel := context.WithTimeout(ctx, m.repoTimeout)
	defer cancel()
	common, err := git(ctx, real, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if root, ok := strings.CutSuffix(common, string(filepath.Separator)+".git"); err == nil && ok && !slices.Contains(paths, root) {
		paths = append(paths, root)
	}
	return paths
}

// noteMemory tells the user what the agent just started does not know: each time that its memories could not be loaded,
// and in a new task that it goes on with its own. Caller holds t.mu.
func (m *Manager) noteMemory(ctx context.Context, t *task, fresh bool) {
	if t.memoryMissing {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "这次没有加载记忆，Agent 可能不知道以前记下的内容"})
	}
	if t.keepsOwnMemory && fresh {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventLegacyMemory,
			Text: "这个项目有 Claude Code 以前记下的内容，这个任务先用它自己的记忆。"})
	}
}

// MemoryScopes lists the user's own memories, those of each project here, and those kept here for projects that only
// other devices have.
func (m *Manager) MemoryScopes(ctx context.Context) ([]protocol.MemoryScopeView, error) {
	projects, err := m.memoryProjects(ctx)
	if err != nil {
		return nil, err
	}
	rest, err := m.opt.Memory.Scopes(ctx)
	if err != nil {
		return nil, err
	}
	out := []protocol.MemoryScopeView{}
	seen := map[string]bool{}
	add := func(scope string, p protocol.Project) error {
		if seen[scope] {
			return nil
		}
		seen[scope] = true
		v, err := m.opt.Memory.Scope(ctx, scope)
		v.Name, v.Path = p.Name, p.Path
		m.nameBosses(&v)
		out = append(out, v)
		return err
	}
	if err := add(memory.UserScope, protocol.Project{}); err != nil {
		return nil, err
	}
	for _, p := range projects {
		if err := add(p.scope, p.Project); err != nil {
			return nil, err
		}
	}
	for _, scope := range rest {
		before := len(out)
		p, into := folderProject(projects, scope)
		if id, ok := memory.CategoryOf(scope); ok && m.opt.Bosses != nil {
			if c, ok := m.opt.Bosses.Get(id); ok {
				p.Name = c.Ways.Name + "的记忆"
			}
		}
		if err := add(scope, p.Project); err != nil {
			return nil, err
		}
		if into && len(out) > before {
			out[before].JoinScope = p.scope
		}
	}
	return out, nil
}

// folderProject is the project here whose folder scope is, if that has become part of a repository since.
func folderProject(projects []memoryProject, scope string) (memoryProject, bool) {
	for _, p := range projects {
		if scope == memory.FolderScope(p.Path) && p.scope != scope {
			return p, true
		}
	}
	return memoryProject{}, false
}

// JoinMemoryScope puts what a project's folder remembered into the scope of its repository.
func (m *Manager) JoinMemoryScope(ctx context.Context, scope string) error {
	projects, err := m.memoryProjects(ctx)
	if err != nil {
		return err
	}
	p, ok := folderProject(projects, scope)
	if !ok {
		return workdirs.ErrNotProject
	}
	return m.opt.Memory.Join(ctx, scope, p.scope)
}

// NamedMemoryScope adds the project v is about, if there is one here.
func (m *Manager) NamedMemoryScope(ctx context.Context, v protocol.MemoryScopeView) protocol.MemoryScopeView {
	projects, _ := m.memoryProjects(ctx)
	for _, p := range projects {
		if p.scope == v.Scope {
			v.Name, v.Path = p.Name, p.Path
			break
		}
	}
	m.nameBosses(&v)
	return v
}

type memoryProject struct {
	protocol.Project
	scope string
}

// memoryProjects are the projects here with their scopes; one whose repository cannot be told now is left out.
func (m *Manager) memoryProjects(ctx context.Context) ([]memoryProject, error) {
	projects, err := m.Projects(ctx)
	if err != nil {
		return nil, err
	}
	var out []memoryProject
	for _, p := range projects {
		scope := memory.RepoScope(p.Repo, p.RepoDir)
		if p.Repo == "" {
			if scope, err = m.memoryScope(ctx, p.Path); err != nil {
				continue
			}
		}
		out = append(out, memoryProject{p, scope})
	}
	return out, nil
}

// UndoMemory takes back a change an agent made, and has its conversation say so.
func (m *Manager) UndoMemory(ctx context.Context, id string, req protocol.MemoryVersionRequest) error {
	if err := m.opt.Memory.Undo(ctx, id, req.Version); err != nil || req.TaskID == "" {
		return err
	}
	t, err := m.lock(req.TaskID)
	if err != nil {
		return nil // The conversation was deleted meanwhile; the change is undone all the same.
	}
	defer t.mu.Unlock()
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventMemory, Memory: &protocol.MemoryNote{ID: id, Change: protocol.MemoryUndone, Version: req.Version}})
}

// LegacyMemories lists what Claude Code itself remembers of each project here.
func (m *Manager) LegacyMemories(ctx context.Context) ([]protocol.LegacyProject, error) {
	projects, err := m.Projects(ctx)
	if err != nil {
		return nil, err
	}
	out := []protocol.LegacyProject{}
	for _, p := range projects {
		l, err := m.opt.Memory.Legacy(ctx, m.legacyPaths(ctx, p.Path), "")
		if err != nil {
			return nil, err
		}
		if len(l.Memories) > 0 {
			l.Path, l.Name = p.Path, p.Name
			out = append(out, l)
		}
	}
	return out, nil
}

// ImportMemories copies what Claude Code remembers of the project at req.Path into Rift's memory.
func (m *Manager) ImportMemories(ctx context.Context, req protocol.ImportMemoriesRequest) (protocol.ImportMemoriesResponse, error) {
	p, ok := m.opt.Workdirs.ProjectFor(req.Path)
	if !ok {
		return protocol.ImportMemoriesResponse{}, workdirs.ErrNotProject
	}
	scope, err := m.memoryScope(ctx, p.Path)
	if err != nil {
		return protocol.ImportMemoriesResponse{}, err
	}
	return m.opt.Memory.ImportLegacy(ctx, m.legacyPaths(ctx, p.Path), scope, req.Files)
}

// memoryReach finds whose memories t's agent gets at, and the name of its category, without t's lock. Caller holds t.mu
// or owns t.
func (m *Manager) memoryReach(t *task) func(context.Context) (memory.Reach, string, error) {
	if t.t.Chat {
		return func(context.Context) (memory.Reach, string, error) { return memory.Reach{}, "", nil }
	}
	me, dir := t.kin, m.projectDir(t)
	return func(ctx context.Context) (r memory.Reach, name string, err error) {
		var c protocol.Category
		if id := m.categoryOf(me); id != "" && !m.off(id) {
			c, _ = m.opt.Bosses.Get(id)
			r.Category, name = memory.CategoryScope(id), c.Ways.Name
		}
		if !me.bossy() {
			r.Project, err = m.memoryScope(ctx, dir)
			if before := memory.FolderScope(dir); err == nil && r.Project != before {
				r.Before = before
			}
			return r, name, err
		}
		for _, p := range m.projectsOf(c.ID) {
			// One whose repository cannot be told now is left out until it can.
			if scope, err := m.memoryScope(ctx, p); err == nil {
				r.Others = append(r.Others, memory.Named{Name: filepath.Base(p), Scope: scope})
			}
		}
		r.Others = m.memoriesElsewhere(me, r.Others)
		return r, name, nil
	}
}

// briefFiles matches what offerBrief writes in the folder of toolsConfig.
const briefFiles = "*.memory-*.md"

// offerBrief tells the agent how to remember, what there is, and its place among the others; the returned release also
// removes the file that says it. An agent must start without, too. Caller holds t.mu.
func (m *Manager) offerBrief(ctx context.Context, t *task, spec *agent.SessionSpec, release func()) func() {
	t.memoryMissing = false
	if spec.ToolsConfig == "" {
		return release
	}
	guide, remembered := m.guide(t), ""
	if t.kin.bossy() && m.keepsWorks() {
		guide = strings.TrimSpace(guide + "\n\n" + boss.WorksGuide + "\n\n" + m.workBrief(t))
	}
	if t.remembers {
		spec.RiftTools = true
		remembered = m.memoryBrief(ctx, t)
	}
	keep := ""
	if m.opt.Guard != nil {
		keep = policy.GuardBrief
	}
	if guide == "" && remembered == "" && keep == "" {
		return release
	}
	text := strings.TrimSpace(strings.TrimSpace(guide+"\n\n"+keep) + "\n\n" + remembered)
	f, err := os.CreateTemp(filepath.Dir(spec.ToolsConfig), strings.Replace(briefFiles, "*", t.t.ID, 1))
	if err == nil {
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(f.Name())
		}
	}
	if err != nil {
		log.Printf("task %s: starts without what it should be told: %v", t.t.ID, err)
		t.memoryMissing = t.remembers
		return release
	}
	spec.Brief, spec.OwnMemoryOff = f.Name(), remembered != ""
	return func() { _ = os.Remove(f.Name()); release() }
}

// memoryBrief is how to remember and what there is; empty when it cannot be read, which t then notes.
func (m *Manager) memoryBrief(ctx context.Context, t *task) string {
	reach, category, err := m.memoryReach(t)(ctx)
	if err != nil {
		log.Printf("task %s: starts without its project's memories: %v", t.t.ID, err)
		t.memoryMissing = true
	}
	text, err := m.opt.Memory.Brief(ctx, reach, category)
	if err != nil {
		log.Printf("task %s: starts without memories: %v", t.t.ID, err)
		t.memoryMissing = true
		return ""
	}
	return text
}

// dropBriefs removes what agents were told before riftd was killed: it holds titles that may be deleted by now.
func (m *Manager) dropBriefs() {
	old, _ := filepath.Glob(filepath.Join(m.opt.DataDir, "agent-tools", briefFiles))
	for _, p := range old {
		_ = os.Remove(p)
	}
}

// memoryScope is whose memories the project in dir has: its repository's, shared by every clone and worktree of it, or
// the folder's own.
func (m *Manager) memoryScope(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, m.repoTimeout)
	defer cancel()
	repo, answered := readRepo(ctx, dir)
	if !answered {
		return "", errRepoUnknown
	}
	folder := memory.FolderScope(dir)
	if repo.remote == "" {
		return folder, nil
	}
	scope := memory.RepoScope(repo.remote, repo.dir)
	if err := m.opt.Memory.Adopt(ctx, folder, scope); err != nil {
		return "", errors.Join(errRepoUnknown, err)
	}
	return scope, nil
}

// shownInput is what the conversation keeps of a memory tool's input: no text, also not of one that was refused for
// holding a credential.
func shownInput(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"id", "scope"} {
		if v, ok := input[k]; ok {
			out[k] = v
		}
	}
	return out
}

// shownResult is what it keeps of the answer: why something failed, which is the first line.
func shownResult(text string, failed bool) string {
	if !failed {
		return memoryElsewhere
	}
	why, _, _ := strings.Cut(text, "\n")
	return why
}

// hideMemory takes the text of memories out of an event before it is kept.
func (t *task) hideMemory(ev *protocol.Event) {
	switch ev.Type {
	case protocol.EventToolCall:
		if policy.MemoryTool(ev.Tool) {
			ev.Input = shownInput(ev.Input)
			t.step(ev.ToolUseID).memory = true
		}
	case protocol.EventPermissionRequest:
		if policy.MemoryTool(ev.Tool) {
			ev.Input = shownInput(ev.Input)
		}
	case protocol.EventToolResult:
		if s := t.steps[ev.ToolUseID]; s != nil && s.memory {
			ev.Text = shownResult(ev.Text, ev.IsError)
		}
	}
}
