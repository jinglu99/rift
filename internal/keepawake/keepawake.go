// Package keepawake keeps this computer from sleeping on its own while it is plugged in (decision 0211).
package keepawake

import (
	"context"
	"log"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

const retryAfter = time.Minute

// Supported says whether computers running goos can be kept awake.
func Supported(goos string) bool { return goos == "darwin" }

// Keeper keeps the computer awake while its switch is on.
type Keeper struct {
	ctx  context.Context
	on   func() bool
	run  func(ctx context.Context) error
	mu   sync.Mutex
	stop context.CancelFunc
}

// New makes a Keeper that reads the switch from on and stays awake for as long as run runs; it stops with ctx.
func New(ctx context.Context, on func() bool, run func(ctx context.Context) error) *Keeper {
	return &Keeper{ctx: ctx, on: on, run: run}
}

// Follow makes what the switch says now true.
func (k *Keeper) Follow() {
	k.mu.Lock()
	defer k.mu.Unlock()
	// Read under the lock, so that of two changes at once the last one holds.
	on := k.on()
	switch {
	case on && k.stop == nil:
		ctx, stop := context.WithCancel(k.ctx)
		k.stop = stop
		go k.keep(ctx)
	case !on && k.stop != nil:
		k.stop()
		k.stop = nil
	}
}

func (k *Keeper) keep(ctx context.Context) {
	for {
		err := k.run(ctx)
		if ctx.Err() != nil {
			return
		}
		log.Printf("保持唤醒意外停止，%s后再试：%v", retryAfter, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryAfter):
		}
	}
}

// Caffeinate holds the system awake until ctx is done.
func Caffeinate(ctx context.Context) error {
	c := command(os.Getpid())
	return exec.CommandContext(ctx, c[0], c[1:]...).Run()
}

func command(pid int) []string {
	return []string{"/usr/bin/caffeinate", "-s", "-w", strconv.Itoa(pid)}
}
