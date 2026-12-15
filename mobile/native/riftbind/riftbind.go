// Package riftbind is the gomobile entry for the phone app: string-only wrappers around internal/mobilenode.
package riftbind

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"rift/internal/mobilenode"
	"rift/internal/tailnet/ts"
)

// Node is the app's single embedded node; the native module keeps one for the process lifetime.
type Node struct {
	dir, name string

	mu sync.Mutex
	n  *mobilenode.Node
}

func NewNode(dataDir, name string) *Node { return &Node{dir: dataDir, name: name} }

func (b *Node) Joined() bool { return mobilenode.Joined(b.dir) }

// Start blocks until the node is online and returns {"url","secret"} as JSON; call it off the main thread.
func (b *Node) Start(link string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n != nil {
		return "", errors.New("Rift 已经在运行")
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
		Network:  ts.New(filepath.Join(b.dir, "tailnet")),
	}, link)
	if err != nil {
		return "", err
	}
	b.n = n
	out, _ := json.Marshal(map[string]string{"url": n.URL(), "secret": n.Secret()})
	return string(out), nil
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
	err := b.n.Close()
	b.n = nil
	return err
}
