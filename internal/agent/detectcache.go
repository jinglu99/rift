package agent

import (
	"context"
	"sync"
	"time"

	"rift/internal/protocol"
)

const detectTTL = 30 * time.Second

// DetectCache keeps an adapter's last Detect answer and renews it in the background: /v1/info is also how other devices
// measure the way here, so it must not wait for agents to start (decision 0198). The zero value is ready to use.
type DetectCache struct {
	mu   sync.Mutex
	info protocol.AgentInfo
	// at is zero while there is no answer to give.
	at time.Time
	// running is closed when the probe under way ends; Forget disowns that probe by clearing it.
	running chan struct{}
}

// Forget drops the answer, so the next Get waits for a new one.
func (c *DetectCache) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at, c.running = time.Time{}, nil
}

// Renew waits until the last answer is a recent one, for what must not go by an old one. Get goes on giving that one
// meanwhile.
func (c *DetectCache) Renew(ctx context.Context, probe func(context.Context) protocol.AgentInfo) {
	c.mu.Lock()
	wait := c.running
	switch {
	case wait != nil:
		c.mu.Unlock()
		<-wait
		return
	case !c.at.IsZero() && time.Since(c.at) < detectTTL:
		c.mu.Unlock()
		return
	}
	done := make(chan struct{})
	c.running = done
	c.mu.Unlock()
	c.run(ctx, done, probe)
}

// Get returns the last answer, or waits for probe when there is none.
func (c *DetectCache) Get(ctx context.Context, probe func(context.Context) protocol.AgentInfo) protocol.AgentInfo {
	c.mu.Lock()
	for c.at.IsZero() && c.running != nil {
		wait := c.running
		c.mu.Unlock()
		<-wait
		c.mu.Lock()
	}
	first, last := c.at.IsZero(), c.info
	if !first && (c.running != nil || time.Since(c.at) < detectTTL) {
		c.mu.Unlock()
		return last
	}
	done := make(chan struct{})
	c.running = done
	c.mu.Unlock()

	if first {
		return c.run(ctx, done, probe)
	}
	go c.run(ctx, done, probe)
	return last
}

func (c *DetectCache) run(ctx context.Context, done chan struct{}, probe func(context.Context) protocol.AgentInfo) protocol.AgentInfo {
	// The answer is kept for others, so the asker hanging up must not cut the probe short and leave a wrong one.
	pctx := context.WithoutCancel(ctx)
	if d, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		pctx, cancel = context.WithDeadline(pctx, d)
		defer cancel()
	}
	info := probe(pctx)
	c.mu.Lock()
	if c.running == done {
		c.info, c.at, c.running = info, time.Now(), nil
	}
	c.mu.Unlock()
	close(done)
	return info
}
