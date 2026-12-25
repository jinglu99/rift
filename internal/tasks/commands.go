package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// ErrCommandsUnavailable means the engine could not list its commands (not installed, not logged in, timed out).
var ErrCommandsUnavailable = errors.New("没能取到命令列表")

const (
	commandsTTL     = 5 * time.Minute
	commandsTimeout = 10 * time.Second
)

type cachedCommands struct {
	list       []protocol.SlashCommand
	expires    time.Time
	refreshing bool
}

// Commands lists the slash commands of an engine in an allowlisted workdir. Results live in memory per engine and
// directory, refreshed in the background after commandsTTL; failures are not cached so the next try probes again.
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
	// A started chat's folder is the owner's, though not a project.
	inChat := chat || by.UserID == "" && m.inChatRoot(workdir)
	if fi, err := os.Stat(workdir); !filepath.IsAbs(workdir) || err != nil || !fi.IsDir() || !inChat && !m.allowed(by.UserID, workdir, "") {
		return nil, &UserError{"这个目录不在允许的工作目录里：" + workdir}
	}
	ad, ok := m.adapters[kind]
	if !ok {
		return nil, &UserError{"不支持这个 Agent"}
	}
	// A shared user's tasks load other skills than the owner's, so their menu is probed and kept apart.
	key := string(kind) + "\x00" + filepath.Clean(workdir) + "\x00" + fmt.Sprint(by.UserID != "")
	shared := by.UserID != ""
	for {
		m.cmdMu.Lock()
		c, hit := m.cmdCache[key]
		if hit {
			// An expired menu still answers at once; the next "/" gets the one refreshed in the background.
			if !m.now().Before(c.expires) && !c.refreshing {
				c.refreshing = true
				m.cmdCache[key] = c
				m.pumps.Go(func() { _, _ = m.probeCommands(context.Background(), ad, key, workdir, shared) })
			}
			m.cmdMu.Unlock()
			return c.list, nil
		}
		wait, busy := m.cmdWait[key]
		if !busy {
			m.cmdWait[key] = make(chan struct{})
			m.cmdMu.Unlock()
			return m.probeCommands(ctx, ad, key, workdir, shared)
		}
		m.cmdMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", ErrCommandsUnavailable, ctx.Err())
		}
		m.cmdMu.Lock()
		_, hit = m.cmdCache[key]
		m.cmdMu.Unlock()
		if !hit {
			return nil, ErrCommandsUnavailable
		}
	}
}

// probeCommands asks the engine for its menu and caches it; a failure leaves what was cached as it was, so the
// next call tries again.
func (m *Manager) probeCommands(ctx context.Context, ad agent.Adapter, key, workdir string, shared bool) ([]protocol.SlashCommand, error) {
	if shared {
		ctx = agent.WithSharedUser(ctx)
	}
	pctx, cancel := context.WithTimeout(ctx, m.commandsTimeout)
	defer cancel()
	var (
		list []protocol.SlashCommand
		err  error
	)
	if lister, ok := ad.(agent.EnvCommandLister); ok {
		var baseEnv []string
		if !shared {
			baseEnv = m.plainEnv()
		}
		baseEnv, err = m.prepareAgentEnv(pctx, ad.Kind(), workdir, workdir, baseEnv)
		if err == nil {
			list, err = lister.CommandsWithEnv(pctx, workdir, baseEnv)
		}
	} else {
		list, err = ad.Commands(pctx, workdir)
	}
	if errors.Is(err, agent.ErrNotImplemented) {
		list, err = []protocol.SlashCommand{}, nil
	}
	m.cmdMu.Lock()
	defer m.cmdMu.Unlock()
	if wait, ok := m.cmdWait[key]; ok {
		close(wait)
		delete(m.cmdWait, key)
	}
	if err != nil {
		if c, ok := m.cmdCache[key]; ok {
			c.refreshing = false
			m.cmdCache[key] = c
		}
		return nil, fmt.Errorf("%w: %w", ErrCommandsUnavailable, err)
	}
	m.cmdCache[key] = cachedCommands{list: list, expires: m.now().Add(commandsTTL)}
	return list, nil
}

// ForgetCommands drops every cached menu, for when what the agents load has changed.
func (m *Manager) ForgetCommands() {
	m.cmdMu.Lock()
	clear(m.cmdCache)
	m.cmdMu.Unlock()
}

// inChatRoot reports whether dir is inside where this device keeps chat folders, now or before a move.
func (m *Manager) inChatRoot(dir string) bool {
	m.chatMu.Lock()
	roots := append([]string{m.chatRoot()}, m.chatDirs...)
	m.chatMu.Unlock()
	roots = append(roots, m.opt.ChatRoot)
	return workdirs.Within(dir, "", slices.DeleteFunc(roots, func(r string) bool { return r == "" }))
}
