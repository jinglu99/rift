package agent

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

func versionProbe(v string) func(context.Context) protocol.AgentInfo {
	return func(context.Context) protocol.AgentInfo { return protocol.AgentInfo{Version: v} }
}

func expire(c *DetectCache) {
	c.mu.Lock()
	c.at = c.at.Add(-detectTTL)
	c.mu.Unlock()
}

func waitVersion(t *testing.T, c *DetectCache, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := c.Get(context.Background(), versionProbe("unexpected")).Version
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("version = %q, want %q", got, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestDetectCacheSharesFirstProbe(t *testing.T) {
	var c DetectCache
	var runs atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	probe := func(context.Context) protocol.AgentInfo {
		if runs.Add(1) == 1 {
			close(started)
		}
		<-release
		return protocol.AgentInfo{Version: "1"}
	}
	var wg sync.WaitGroup
	get := func() {
		defer wg.Done()
		if got := c.Get(context.Background(), probe); got.Version != "1" {
			t.Errorf("got %+v", got)
		}
	}
	wg.Add(1)
	go get()
	<-started
	wg.Add(3)
	for range 3 {
		go get()
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Fatalf("probed %d times, want 1", n)
	}
	if got := c.Get(context.Background(), versionProbe("2")); got.Version != "1" {
		t.Fatalf("fresh answer was not used: %+v", got)
	}
}

func TestDetectCacheRenewsInBackground(t *testing.T) {
	var c DetectCache
	c.Get(context.Background(), versionProbe("1"))
	expire(&c)

	release := make(chan struct{})
	var runs atomic.Int32
	slow := func(context.Context) protocol.AgentInfo {
		runs.Add(1)
		<-release
		return protocol.AgentInfo{Version: "2"}
	}
	got := make(chan string, 2)
	go func() {
		for range 2 {
			got <- c.Get(context.Background(), slow).Version
		}
	}()
	for range 2 {
		select {
		case v := <-got:
			if v != "1" {
				t.Fatalf("while renewing = %q, want the last answer", v)
			}
		case <-time.After(10 * time.Second):
			close(release)
			t.Fatal("Get waited for the probe although it had an answer")
		}
	}
	close(release)
	waitVersion(t, &c, "2")
	if n := runs.Load(); n != 1 {
		t.Fatalf("renewed %d times at once, want 1", n)
	}
}

// A probe that began before an install or a sign-in must not bring the old answer back.
func TestDetectCacheForgetDropsRunningProbe(t *testing.T) {
	var c DetectCache
	c.Get(context.Background(), versionProbe("1"))
	expire(&c)
	release, ended := make(chan struct{}), make(chan struct{})
	c.Get(context.Background(), func(context.Context) protocol.AgentInfo {
		defer close(ended)
		<-release
		return protocol.AgentInfo{Version: "before"}
	})
	c.Forget()
	if got := c.Get(context.Background(), versionProbe("after")); got.Version != "after" {
		t.Fatalf("after Forget = %+v", got)
	}
	close(release)
	<-ended
	time.Sleep(20 * time.Millisecond)
	if got := c.Get(context.Background(), versionProbe("unexpected")); got.Version != "after" {
		t.Fatalf("the older probe replaced the answer: %+v", got)
	}
}

// The answer outlives the request that asked, so its caller hanging up must not be recorded as "signed out".
func TestDetectCacheIgnoresCallerCancel(t *testing.T) {
	var c DetectCache
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	cancel()
	c.Get(ctx, func(ctx context.Context) protocol.AgentInfo {
		if err := ctx.Err(); err != nil {
			t.Errorf("probe context: %v", err)
		}
		if d, ok := ctx.Deadline(); !ok || !d.Equal(deadline) {
			t.Errorf("deadline = %v, %v; want the caller's", d, ok)
		}
		return protocol.AgentInfo{}
	})
}

// What must not go by an old answer waits for the new one; others are given the old one meanwhile.
func TestDetectCacheRenewWaits(t *testing.T) {
	var c DetectCache
	c.Get(context.Background(), versionProbe("1"))
	c.Renew(context.Background(), versionProbe("too soon"))
	if got := c.Get(context.Background(), versionProbe("unexpected")); got.Version != "1" {
		t.Fatalf("a recent answer was renewed: %+v", got)
	}
	expire(&c)
	begun, release, renewed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(renewed)
		c.Renew(context.Background(), func(context.Context) protocol.AgentInfo {
			close(begun)
			<-release
			return protocol.AgentInfo{Version: "2"}
		})
	}()
	<-begun
	if got := c.Get(context.Background(), versionProbe("unexpected")); got.Version != "1" {
		t.Errorf("meanwhile = %+v", got)
	}
	close(release)
	<-renewed
	if got := c.Get(context.Background(), versionProbe("unexpected")); got.Version != "2" {
		t.Errorf("renewed = %+v", got)
	}
}
