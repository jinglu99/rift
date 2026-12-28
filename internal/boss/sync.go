package boss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	syncTimeout = 20 * time.Second
	// MaxSyncBody bounds what is read of one message.
	MaxSyncBody = 8 << 20
)

var errTooOld = errors.New("its Rift knows no categories yet")

// Syncer has the user's computers and servers agree on the categories, without the server hearing of them: the
// addresses of a company's repositories are none of its business (decision 0207).
type Syncer struct {
	Store *Store
	Self  func() string
	// Devices are the devices this one knows; Dial reaches them, nil while not connected.
	Devices func() []protocol.Device
	Dial    func() http.RoundTripper

	mu sync.Mutex
}

// Sync tells the devices that are online what they have not agreed to yet. It runs after each change and whenever this
// device saw the others anew.
func (y *Syncer) Sync(ctx context.Context) {
	self := y.Self()
	if self == "" {
		return
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	for _, d := range y.Devices() {
		id := d.Info.DeviceID
		if !d.Mine || !d.Online || id == "" || id == self || d.Kind != protocol.KindComputer && d.Kind != protocol.KindServer {
			continue
		}
		if err := y.meet(ctx, id); err != nil {
			log.Printf("categories: %s: %v", id, err)
		}
	}
}

// Receive answers another of the account's computers or servers.
func (y *Syncer) Receive(req protocol.CategorySync) (protocol.CategorySync, error) {
	return y.Store.Merge(req)
}

// meet goes on until the other says the same as this device: either may be changed meanwhile.
func (y *Syncer) meet(ctx context.Context, device string) error {
	before := ""
	for range 5 {
		mine, due := y.Store.due(device)
		if !due {
			return nil
		}
		theirs, err := y.ask(ctx, device, mine)
		if errors.Is(err, errTooOld) || err == nil && written(theirs.Rules) == written(mine.Rules) && (theirs.Bosses == nil || written(theirs.Bosses) == written(mine.Bosses)) {
			y.Store.agree(device, mine)
			return nil
		}
		if err != nil {
			return err
		}
		// An older Rift leaves out what it does not know of; once neither side has news, it has all it can take in.
		now := written(mine) + written(theirs)
		if now == before {
			y.Store.agree(device, mine)
			return nil
		}
		before = now
		if _, err := y.Store.Merge(theirs); err != nil {
			return err
		}
	}
	return errors.New("no end to it")
}

// due is what to tell a device, and whether there is a reason to.
func (s *Store) due(device string) (protocol.CategorySync, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	said := s.said()
	last, met := s.told[device]
	return said, !met || last.said != written(said) || time.Since(last.at) > lookAgain
}

func (s *Store) agree(device string, said protocol.CategorySync) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.told == nil {
		s.told = map[string]agreed{}
	}
	s.told[device] = agreed{said: written(said), at: time.Now()}
}

func (y *Syncer) ask(ctx context.Context, device string, req protocol.CategorySync) (reply protocol.CategorySync, err error) {
	rt := y.Dial()
	if rt == nil {
		return reply, fmt.Errorf("not connected")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return reply, fmt.Errorf("encode: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("https://%s:%d/v1/category-sync", device, protocol.Port), bytes.NewReader(body))
	if err != nil {
		return reply, err
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(hr)
	if err != nil {
		return reply, fmt.Errorf("no answer: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return reply, errTooOld
	case resp.StatusCode/100 != 2:
		return reply, fmt.Errorf("answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, MaxSyncBody)).Decode(&reply); err != nil {
		return reply, fmt.Errorf("read the answer: %w", err)
	}
	return reply, nil
}
