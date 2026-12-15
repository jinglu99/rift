//go:build rifttest

package fake

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/tailnet"
)

const key = "tskey-auth-fake1-tag:rift-device"

func up(t *testing.T, dir, name string) *Network {
	t.Helper()
	n := New(dir, filepath.Join(dir, "state-"+name))
	if err := n.Up(context.Background(), key, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	return n
}

func TestJoinDialWhoIs(t *testing.T) {
	dir, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ctx := context.Background()

	if err := New(dir, filepath.Join(dir, "state-x")).Up(ctx, "", "x"); !errors.Is(err, tailnet.ErrNotJoined) {
		t.Fatalf("up without key err = %v", err)
	}

	a, b := up(t, dir, "a"), up(t, dir, "b")
	if !b.Self().HasTag("tag:rift-device") {
		t.Fatalf("self = %+v", b.Self())
	}
	ln, err := b.Listen(7443)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- err.Error()
			return
		}
		who, err := b.WhoIs(ctx, c.RemoteAddr().String())
		line, _ := bufio.NewReader(c).ReadString('\n')
		got <- who.NodeID + "|" + line
		c.Close()
		_ = err
	}()
	c, err := a.Dial(ctx, b.Self().NodeID, 7443)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("hello\n"))
	if g := <-got; g != a.Self().NodeID+"|hello\n" {
		t.Fatalf("server saw %q", g)
	}
	c.Close()

	peers, err := a.Peers(ctx)
	if err != nil || len(peers) != 1 || peers[0].NodeID != b.Self().NodeID || !peers[0].Online {
		t.Fatalf("peers = %+v %v", peers, err)
	}

	// The watcher polls every 200ms: let it see b online first, or b's whole online spell can fall between two polls.
	time.Sleep(600 * time.Millisecond)
	select {
	case <-a.Changes():
	default:
	}
	ln.Close()
	select {
	case <-a.Changes():
	case <-time.After(3 * time.Second):
		t.Fatal("no change signal after peer went away")
	}
	peers, _ = a.Peers(ctx)
	if peers[0].Online {
		t.Fatal("peer still online after its listener closed")
	}

	// Saved state means no key is needed on restart, and the node ID is stable.
	id := b.Self().NodeID
	b.Close()
	b2 := New(dir, filepath.Join(dir, "state-b"))
	if err := b2.Up(ctx, "", "b"); err != nil || b2.Self().NodeID != id {
		t.Fatalf("restart = %+v %v", b2.Self(), err)
	}
	b2.Close()

	if _, err := a.WhoIs(ctx, "127.0.0.1:1234"); err == nil {
		t.Fatal("WhoIs accepted a non-tailnet address")
	}
}
