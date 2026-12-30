package riftbind

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"rift/internal/mobilenode"
)

// Listener is implemented by the native module, which shows the notifications. device and task open what it is about; what
// has another about does not take the place of what was told of the task before.
type Listener interface {
	OnChange(device, task, about, title, body string)
}

// Settings are kept, so that a service the system starts again without the screens knows them.
func (b *Node) settingsFile() string { return filepath.Join(b.dir, "watch-settings.json") }
func (b *Node) stateFile() string    { return filepath.Join(b.dir, "watch-state.json") }

// SetWatch changes what Watch tells of, given mobilenode.WatchSettings as JSON.
func (b *Node) SetWatch(settings string) error {
	var s mobilenode.WatchSettings
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		return fmt.Errorf("watch settings: %w", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settings = &s
	if b.watcher != nil {
		b.watcher.Set(s)
	}
	kept := s
	// What is on screen now is not after a restart.
	kept.Viewing = ""
	raw, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(b.settingsFile(), raw, 0o600)
}

// watchSettings are those of the screens, or without any the kept ones.
func (b *Node) watchSettings() mobilenode.WatchSettings {
	var s mobilenode.WatchSettings
	if b.settings != nil {
		return *b.settings
	}
	if raw, err := os.ReadFile(b.settingsFile()); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// Watch tells l of tasks that wait for the user or came to an end, until StopWatch. Watching already, it goes on.
func (b *Node) Watch(l Listener) error {
	if _, err := b.Start(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.watcher != nil {
		return nil
	}
	if b.n == nil {
		return errors.New("Rift 已经停止")
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.unwatch = cancel
	b.watcher = b.n.Watch(ctx, b.stateFile(), b.watchSettings(), func(c mobilenode.Change) {
		l.OnChange(c.Device, c.Task, c.About, c.Title, c.Body)
	})
	return nil
}

// StopWatch ends it on purpose: what happens from then on is no news later.
func (b *Node) StopWatch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopWatch()
	_ = os.Remove(b.stateFile())
}

// stopWatch is called with mu held.
func (b *Node) stopWatch() {
	if b.watcher != nil {
		b.unwatch()
		b.watcher, b.unwatch = nil, nil
	}
}
