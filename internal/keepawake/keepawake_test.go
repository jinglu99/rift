package keepawake

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type fake struct {
	on      atomic.Bool
	started atomic.Int32
	running atomic.Int32
	quit    chan error
}

func (f *fake) run(ctx context.Context) error {
	f.started.Add(1)
	f.running.Add(1)
	defer f.running.Add(-1)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-f.quit:
		return err
	}
}

func (f *fake) want(t *testing.T, when string, started, running int32) {
	t.Helper()
	synctest.Wait()
	if s, r := f.started.Load(), f.running.Load(); s != started || r != running {
		t.Fatalf("%s: started %d and running %d, want %d and %d", when, s, r, started, running)
	}
}

func TestKeeperFollowsTheSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		f := &fake{quit: make(chan error)}
		k := New(ctx, f.on.Load, f.run)
		k.Follow()
		f.want(t, "off", 0, 0)
		f.on.Store(true)
		k.Follow()
		k.Follow()
		f.want(t, "on, told twice", 1, 1)
		f.on.Store(false)
		k.Follow()
		f.want(t, "off again", 1, 0)
		f.on.Store(true)
		k.Follow()
		f.want(t, "on again", 2, 1)
		stop()
		f.want(t, "riftd stopping", 2, 0)
	})
}

func TestKeeperStartsAgainAfterItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		f := &fake{quit: make(chan error)}
		f.on.Store(true)
		k := New(ctx, f.on.Load, f.run)
		k.Follow()
		f.want(t, "on", 1, 1)
		f.quit <- errors.New("killed")
		f.want(t, "just ended", 1, 0)
		time.Sleep(retryAfter)
		f.want(t, "a while later", 2, 1)
		f.quit <- errors.New("killed")
		f.want(t, "ended again", 2, 0)
		f.on.Store(false)
		k.Follow()
		time.Sleep(2 * retryAfter)
		f.want(t, "switched off while waiting", 2, 0)
	})
}

func TestCommand(t *testing.T) {
	// -s holds only on mains power, and -w lets go when riftd is killed.
	if got := command(42); !slices.Equal(got, []string{"/usr/bin/caffeinate", "-s", "-w", "42"}) {
		t.Fatalf("command = %q", got)
	}
}

func TestSupported(t *testing.T) {
	for goos, want := range map[string]bool{"darwin": true, "linux": false, "windows": false} {
		if Supported(goos) != want {
			t.Errorf("Supported(%q) = %v", goos, !want)
		}
	}
}
