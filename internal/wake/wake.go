// Package wake tells that this computer slept, and whether its network is back (decision 0223).
package wake

import (
	"net"
	"sync"
	"time"
)

const (
	// shortest is how much further the wall clock has to go than the monotonic one, which stands still during sleep, to
	// tell sleep from a clock that is set right.
	shortest = 15 * time.Second
	// between is how long a computer may be up between two naps of the same night: it wakes now and then to see to its mail.
	between = 5 * time.Minute
)

// Clock is the time of day and the time this computer was up.
type Clock func() (wall time.Time, up time.Duration)

// System is the real clock.
func System() Clock {
	start := time.Now()
	return func() (time.Time, time.Duration) {
		now := time.Now()
		return now.Round(0), now.Sub(start)
	}
}

// Nap is the last time the computer slept.
type Nap struct {
	// Began is when it fell asleep, for several naps in a row the first time.
	Began time.Time
	// Woke is on the clock that stands still during sleep.
	Woke time.Duration
}

// Watch notices sleep by looking at the clock every now and then.
type Watch struct {
	clock Clock
	mu    sync.Mutex
	wall  time.Time
	up    time.Duration
	nap   Nap
	slept bool
}

func New(clock Clock) *Watch {
	w := &Watch{clock: clock}
	w.wall, w.up = clock()
	return w
}

// Look returns the time the computer was up and its last nap; slept is false when it had none.
func (w *Watch) Look() (up time.Duration, nap Nap, slept bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wall, up := w.clock()
	if wall.Sub(w.wall)-(up-w.up) >= shortest {
		if !w.slept || up-w.nap.Woke >= between {
			w.nap.Began = w.wall
		}
		w.nap.Woke, w.slept = up, true
	}
	w.wall, w.up = wall, up
	return up, w.nap, w.slept
}

// Online is whether a network interface that leads out of this computer has an address. It asks nobody: that is all that
// can be known without sending something somewhere.
func Online() bool {
	list, err := net.Interfaces()
	if err != nil {
		return true
	}
	for _, i := range list {
		// A VPN keeps its own address through sleep and leads nowhere without the others.
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				return true
			}
		}
	}
	return false
}
