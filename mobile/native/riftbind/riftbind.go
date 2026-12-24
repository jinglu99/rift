// Package riftbind is the gomobile entry for the phone app: string-only wrappers around internal/mobilenode.
package riftbind

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"rift/internal/mobilenode"
)

// Node is the app's single embedded node; the native module keeps one for the process lifetime.
type Node struct {
	dir, name string

	mu sync.Mutex
	n  *mobilenode.Node

	watcher  *mobilenode.Watcher
	settings *mobilenode.WatchSettings
	unwatch  context.CancelFunc
	pages    PagesListener
	network  Network
}

func NewNode(dataDir, name string) *Node { return &Node{dir: dataDir, name: name} }

// Start serves the loopback API, comes back online if logged in, and returns {"url","secret"} as JSON; a node that already
// runs is returned as it is.
// It blocks while the saved login rejoins the tailnet, so call it off the main thread; login happens over the loopback API.
func (b *Node) Start() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n != nil {
		return address(b.n), nil
	}
	tmp := filepath.Join(b.dir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return "", fmt.Errorf("data dir: %w", err)
	}
	// Android apps have no HOME or /tmp; tsnet panics without somewhere to keep log state (prototype C).
	os.Setenv("TS_LOGS_DIR", b.dir)
	os.Setenv("TMPDIR", tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	n, err := mobilenode.Start(ctx, mobilenode.Options{
		DataDir:  b.dir,
		Name:     b.name,
		Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Updates:  b.updates(),
		// No NewNetwork: Tailscale is off until it is redesigned (decision 0157).
	})
	if err != nil {
		return "", err
	}
	b.n = n
	if b.pages != nil {
		n.WatchPorts(b.pages.OnPages)
	}
	return address(n), nil
}

func address(n *mobilenode.Node) string {
	out, _ := json.Marshal(map[string]string{"url": n.URL(), "secret": n.Secret()})
	return string(out)
}

// Resume is called when the app returns to the foreground.
func (b *Node) Resume() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n != nil {
		b.n.Resume()
	}
}

func (b *Node) Stop() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n == nil {
		return nil
	}
	b.stopWatch()
	err := b.n.Close()
	b.n = nil
	return err
}
