package tasks

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// ErrChatOwnerOnly refuses a chat for someone this device is only shared with (decision 0064).
var ErrChatOwnerOnly = errors.New("对话只有设备主人能开")

// ErrChatArchived refuses anything that would carry on an archived chat: its folder is gone (decision 0064).
var ErrChatArchived = errors.New("对话已归档，只能查看")

// chatArchived reports whether t is a chat that may only be read now. Caller holds t.mu.
func chatArchived(t *task) bool { return t.t.Chat && t.t.Archived }

// ErrChatFolderGone means the chat's folder was deleted, by archiving or by the user.
var ErrChatFolderGone = errors.New("对话文件夹已删除")

// ChatFolderError means riftd could not make the folder a new chat runs in.
type ChatFolderError struct{ Err error }

func (e *ChatFolderError) Error() string { return "没能创建对话文件夹：" + e.Err.Error() }
func (e *ChatFolderError) Unwrap() error { return e.Err }

// makeChatDir creates <ChatRoot>/<date>-<first 8 hex of the task ID>, adding -2, -3… if that is taken.
func (m *Manager) makeChatDir(id string) (string, error) {
	if err := os.MkdirAll(m.opt.ChatRoot, 0o700); err != nil {
		return "", &ChatFolderError{err}
	}
	hex := strings.TrimPrefix(id, "t_")
	if len(hex) > 8 {
		hex = hex[:8]
	}
	base := m.now().Format("2006-01-02") + "-" + hex
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		dir := filepath.Join(m.opt.ChatRoot, name)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) || n >= 100 {
			return "", &ChatFolderError{err}
		}
	}
}

// removeChatDir deletes a chat's folder, but only something directly under ChatRoot.
// RemoveAll does not follow links: a folder swapped for a link, or a link inside it, loses only the link.
func (m *Manager) removeChatDir(dir string) {
	if err := m.checkChatDir(dir); err != nil {
		log.Printf("对话文件夹不在预期位置，没有删除：%s: %v", dir, err)
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("没能删除对话文件夹 %s: %v", dir, err)
	}
}

func (m *Manager) checkChatDir(dir string) error {
	if m.opt.ChatRoot == "" {
		return errors.New("这台设备没有对话文件夹")
	}
	root, err := filepath.EvalSymlinks(m.opt.ChatRoot)
	if err != nil {
		return err
	}
	dir = filepath.Clean(dir)
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return err
	}
	if parent != root {
		return errors.New("不在对话文件夹的根目录下")
	}
	return nil
}
