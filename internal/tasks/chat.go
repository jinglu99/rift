package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// ErrChatOwnerOnly refuses a chat for someone this device is only shared with (decision 0070).
var ErrChatOwnerOnly = errors.New("对话只有设备主人能开")

// ErrChatArchived refuses anything that would carry on an archived chat: its folder is gone (decision 0070).
var ErrChatArchived = errors.New("对话已归档，只能查看")

// chatArchived reports whether t is a chat that may only be read now. Caller holds t.mu.
func chatArchived(t *task) bool { return t.t.Chat && t.t.Archived }

// ErrChatFolderGone means the chat's folder was deleted, by archiving or by the user.
var ErrChatFolderGone = errors.New("对话文件夹已删除")

// ChatFolderError means riftd could not make the folder a new chat runs in.
type ChatFolderError struct{ Err error }

func (e *ChatFolderError) Error() string { return "没能创建对话文件夹：" + e.Err.Error() }
func (e *ChatFolderError) Unwrap() error { return e.Err }

// chatRoot is where new chats get their folders: the one set in the settings, else Options.ChatRoot.
func (m *Manager) chatRoot() string {
	if m.opt.Workdirs != nil {
		if r := m.opt.Workdirs.ChatRoot(); r != "" {
			return r
		}
	}
	return m.opt.ChatRoot
}

// ChatRoot reports where new chats get their folders and whether that is the default.
func (m *Manager) ChatRoot() protocol.ChatRoot {
	r := m.chatRoot()
	return protocol.ChatRoot{Path: r, Default: r == m.opt.ChatRoot}
}

// worktreeRoot is where new worktrees go: the settings' choice, else the default; empty means none.
func (m *Manager) worktreeRoot() string {
	if m.opt.WorktreeRoot == "" {
		return ""
	}
	if m.opt.Workdirs != nil {
		if r := m.opt.Workdirs.WorktreeRoot(); r != "" {
			return r
		}
	}
	return m.opt.WorktreeRoot
}

// WorktreeRoot reports where new worktrees go and whether that is the default.
func (m *Manager) WorktreeRoot() protocol.WorktreeRoot {
	r := m.worktreeRoot()
	return protocol.WorktreeRoot{Path: r, Default: r == m.opt.WorktreeRoot}
}

// SetWorktreeRoot moves where new worktrees go; worktrees already made stay where they are.
func (m *Manager) SetWorktreeRoot(dir string) error {
	if dir != "" && m.inChatRoot(dir) {
		return &workdirs.WorktreeRootError{Msg: "worktree 位置不能放在对话文件夹里：" + dir}
	}
	return m.opt.Workdirs.SetWorktreeRoot(dir)
}

// chatDirName matches the names makeChatDir gives: <date>-<8 hex of the task ID>, maybe -2…-100.
var chatDirName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-([0-9a-zA-Z]{1,8})(-\d{1,3})?$`)

// makeChatDir creates <chat root>/<date>-<first 8 hex of the task ID>, adding -2, -3… if that is taken.
func (m *Manager) makeChatDir(id string) (string, error) {
	root := m.chatRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", &ChatFolderError{err}
	}
	base := m.now().Format("2006-01-02") + "-" + chatID8(id)
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		dir := filepath.Join(root, name)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) || n >= 100 {
			return "", &ChatFolderError{err}
		}
	}
}

func chatID8(id string) string {
	hex := strings.TrimPrefix(id, "t_")
	if len(hex) > 8 {
		hex = hex[:8]
	}
	return hex
}

// chatFolderUsers finds, for chat's folder, the chat riftd made it for, "" when it made none like it, and why the folder
// has to stay when chat is archived or deleted, "" when it may go: a chat's forks share its folder, and the user may
// have made it a project, whose tasks outlast its place on the list.
func (m *Manager) chatFolderUsers(ctx context.Context, chat protocol.Task) (maker, inUse string, err error) {
	m.mu.Lock()
	list := make([]*task, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()
	sub := chatDirName.FindStringSubmatch(filepath.Base(filepath.Clean(chat.Workdir)))
	chats, others := 0, 0
	for _, t := range list {
		t.mu.Lock()
		o := t.t
		t.mu.Unlock()
		if !o.Chat {
			if !o.Archived && worksIn(o, chat.Workdir) {
				others++
			}
			continue
		}
		if o.Workdir != chat.Workdir {
			continue
		}
		if o.ID != chat.ID && !o.Archived {
			chats++
		}
		if sub != nil && sub[1] == chatID8(o.ID) {
			maker = o.ID
		}
	}
	if maker == "" {
		// That chat may have been deleted while this one still used the folder (decision 0129).
		kept, err := m.opt.Store.KeptDirs(ctx)
		if err != nil {
			return "", "", err
		}
		for _, d := range kept {
			if d.Path == chat.Workdir {
				maker = d.Maker
			}
		}
	}
	switch {
	case chats > 0 && others > 0:
		return maker, fmt.Sprintf("还有 %d 个对话和 %d 个任务在用这个文件夹", chats, others), nil
	case chats > 0:
		return maker, fmt.Sprintf("还有 %d 个对话在用这个文件夹", chats), nil
	case others > 0:
		return maker, fmt.Sprintf("还有 %d 个任务在用这个文件夹", others), nil
	}
	for _, p := range m.opt.Workdirs.All() {
		if workdirs.Within(p, "", []string{chat.Workdir}) {
			return maker, "这个文件夹在你的项目列表里", nil
		}
	}
	return maker, "", nil
}

// worksIn reports whether t works in dir or in a folder inside it, or in a worktree made from such a folder.
func worksIn(t protocol.Task, dir string) bool {
	in := []string{dir}
	return workdirs.Within(t.Workdir, "", in) || t.WorktreeOf != "" && workdirs.Within(t.WorktreeOf, "", in)
}

// dropChatFolder deletes a chat's folder, given what chatFolderUsers found out about it; nil when there is none.
func (m *Manager) dropChatFolder(dir, maker, inUse string) *protocol.FolderOutcome {
	switch {
	case folderGone(dir):
		return nil
	case inUse != "":
		return &protocol.FolderOutcome{State: protocol.FolderKept, Reason: inUse}
	case missing(dir):
		return &protocol.FolderOutcome{State: protocol.FolderKept, Reason: folderAway}
	case maker == "":
		return &protocol.FolderOutcome{State: protocol.FolderKept, Reason: "这个文件夹不是 Rift 给对话建的"}
	}
	if err := m.removeChatDir(maker, dir); err != nil {
		log.Printf("没能删除对话文件夹 %s: %v", dir, err)
		return &protocol.FolderOutcome{State: protocol.FolderFailed, Reason: err.Error()}
	}
	return &protocol.FolderOutcome{State: protocol.FolderDeleted}
}

// removeChatDir deletes chat id's folder, but only one carrying the name makeChatDir gave it: the chat root may
// have moved since, so where it sits proves nothing (decision 0087).
// RemoveAll does not follow links: a folder swapped for a link, or a link inside it, loses only the link.
func (m *Manager) removeChatDir(id, dir string) error {
	clean := filepath.Clean(dir)
	sub := chatDirName.FindStringSubmatch(filepath.Base(clean))
	if !filepath.IsAbs(clean) || sub == nil || sub[1] != chatID8(id) {
		return errors.New("这个文件夹不是这个对话建的")
	}
	return os.RemoveAll(clean)
}
