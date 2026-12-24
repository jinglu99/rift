package tasks

import (
	"context"
	"errors"
	"log"
	"strings"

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
	own, chat, dir := m.ownAgent(t) && t.sess != nil, t.t.Chat, t.t.Workdir
	if t.t.WorktreeOf != "" {
		dir = t.t.WorktreeOf
	}
	w := memory.Writer{TaskID: t.t.ID, TaskTitle: t.t.Title}
	t.mu.Unlock()
	if !own {
		return "", ErrAgentToken
	}
	project := ""
	if !chat {
		var err error
		if project, err = m.memoryScope(ctx, dir); err != nil {
			return "", err
		}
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
