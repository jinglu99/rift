package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// ErrCommandsUnavailable means the engine could not list its commands (not installed, not logged in, timed out).
var ErrCommandsUnavailable = errors.New("没能取到命令列表")

const (
	commandsTTL     = 5 * time.Minute
	commandsTimeout = 10 * time.Second
)

type cachedCommands struct {
	list    []protocol.SlashCommand
	expires time.Time
}

// Commands lists the slash commands of an engine in an allowlisted workdir. Results live in memory for
// commandsTTL per engine and directory; failures are not cached so the next try starts a fresh probe.
func (m *Manager) Commands(ctx context.Context, kind protocol.AgentKind, workdir string) ([]protocol.SlashCommand, error) {
	return m.CommandsAs(ctx, Creator{}, kind, workdir)
}

// CommandsAs is Commands for by, checking workdir against what by may use.
// An empty workdir is a chat not started yet: its menu is read in the chat root, the owner's only.
func (m *Manager) CommandsAs(ctx context.Context, by Creator, kind protocol.AgentKind, workdir string) ([]protocol.SlashCommand, error) {
	chat := workdir == "" && by.UserID == "" && m.chatRoot() != ""
	if chat {
		workdir = m.chatRoot()
		if err := os.MkdirAll(workdir, 0o700); err != nil {
			return nil, &ChatFolderError{err}
		}
	}
	if fi, err := os.Stat(workdir); !filepath.IsAbs(workdir) || err != nil || !fi.IsDir() || !chat && !m.allowed(by.UserID, workdir, "") {
		return nil, &UserError{"这个目录不在允许的工作目录里：" + workdir}
	}
	ad, ok := m.adapters[kind]
	if !ok {
		return nil, &UserError{"不支持这个 Agent"}
	}
	// A shared user's tasks load other skills than the owner's, so their menu is probed and kept apart.
	key := string(kind) + "\x00" + filepath.Clean(workdir) + "\x00" + fmt.Sprint(by.UserID != "")
	m.cmdMu.Lock()
	c, hit := m.cmdCache[key]
	m.cmdMu.Unlock()
	if hit && m.now().Before(c.expires) {
		return c.list, nil
	}
	if by.UserID != "" {
		ctx = agent.WithSharedUser(ctx)
	}
	pctx, cancel := context.WithTimeout(ctx, m.commandsTimeout)
	defer cancel()
	list, err := ad.Commands(pctx, workdir)
	switch {
	case errors.Is(err, agent.ErrNotImplemented):
		list = []protocol.SlashCommand{}
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrCommandsUnavailable, err)
	}
	m.cmdMu.Lock()
	m.cmdCache[key] = cachedCommands{list: list, expires: m.now().Add(commandsTTL)}
	m.cmdMu.Unlock()
	return list, nil
}

// ForgetCommands drops every cached menu, for when what the agents load has changed.
func (m *Manager) ForgetCommands() {
	m.cmdMu.Lock()
	clear(m.cmdCache)
	m.cmdMu.Unlock()
}
