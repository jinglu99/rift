package tasks

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"rift/internal/agent"
	"rift/internal/memory"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// Memory is what this device remembers for its owner's agents (memory.Service in production).
type Memory interface {
	// Agent does what an agent asks for in project, a scope, or "" for a chat; note is set when something changed.
	Agent(ctx context.Context, project string, req protocol.AgentMemoryRequest, w memory.Writer) (text string, note *protocol.MemoryNote, err error)
	// Adopt gives what a folder remembered to the repository it has become part of.
	Adopt(ctx context.Context, folder, repo string) error
	// Brief is what an agent in project is told at its start.
	Brief(ctx context.Context, project string) (string, error)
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
	projectOf := m.memoryProject(t)
	w := memory.Writer{TaskID: t.t.ID, TaskTitle: t.t.Title}
	t.mu.Unlock()
	if !own {
		return "", ErrAgentToken
	}
	project, err := projectOf(ctx)
	if err != nil {
		return "", err
	}
	text, note, err := m.opt.Memory.Agent(ctx, project, req, w)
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

// remembers is whether the task's next agent gets Rift's memory: only the owner's own, running here. Caller holds t.mu
// or owns t.
func (m *Manager) remembers(t *task) bool {
	return m.opt.Memory != nil && (m.opt.MemoryOn == nil || m.opt.MemoryOn()) && m.ownAgent(t)
}

// memoryProject finds the scope of t's project, "" for a chat, without t's lock. Caller holds t.mu or owns t.
func (m *Manager) memoryProject(t *task) func(context.Context) (string, error) {
	if t.t.Chat {
		return func(context.Context) (string, error) { return "", nil }
	}
	dir := t.t.Workdir
	if t.t.WorktreeOf != "" {
		dir = t.t.WorktreeOf
	}
	return func(ctx context.Context) (string, error) { return m.memoryScope(ctx, dir) }
}

// briefFiles matches what offerMemory writes in the folder of toolsConfig.
const briefFiles = "*.memory-*.md"

// offerMemory tells the agent how to remember and what there is; the returned release also removes the file that says
// it. An agent must start without, too. Caller holds t.mu.
func (m *Manager) offerMemory(ctx context.Context, t *task, spec *agent.SessionSpec, release func()) func() {
	if !t.remembers || spec.ToolsConfig == "" {
		return release
	}
	spec.RiftTools = true
	project, err := m.memoryProject(t)(ctx)
	if err != nil {
		log.Printf("task %s: starts without its project's memories: %v", t.t.ID, err)
	}
	text, err := m.opt.Memory.Brief(ctx, project)
	if err != nil {
		log.Printf("task %s: starts without memories: %v", t.t.ID, err)
		return release
	}
	f, err := os.CreateTemp(filepath.Dir(spec.ToolsConfig), strings.Replace(briefFiles, "*", t.t.ID, 1))
	if err != nil {
		log.Printf("task %s: starts without memories: %v", t.t.ID, err)
		return release
	}
	_, err = f.WriteString(text)
	if err := errors.Join(err, f.Close()); err != nil {
		log.Printf("task %s: starts without memories: %v", t.t.ID, err)
		_ = os.Remove(f.Name())
		return release
	}
	spec.Remember = f.Name()
	return func() { _ = os.Remove(f.Name()); release() }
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
