package projectmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	syncTimeout = 20 * time.Second
	// MaxSyncBody bounds what is read of one message.
	MaxSyncBody = 8 << 20
	// lookAgain is how often devices compare when neither has told the other of a change.
	lookAgain = 10 * time.Minute
	maxWhere  = 500
)

var errTooOld = errors.New("its Rift knows no such settings yet")

type agreed struct {
	said string
	at   time.Time
}

// forPhones are the settings a phone has a use for.
func forPhones(m protocol.ProjectMark) bool {
	return m.Field == protocol.MarkMuted || m.Field == protocol.MarkName
}

// Merge takes in what another device knows and returns what both know now.
func (s *Store) Merge(in []protocol.ProjectMark, phone bool) ([]protocol.ProjectMark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.own()
	for _, m := range in {
		if !sound(m) || phone && !forPhones(m) {
			continue
		}
		m.Said = tidy(slices.Clone(m.Said))
		k := id(m.Project, m.Field)
		mine, ok := s.m[k]
		if !ok && len(s.m) >= maxMarks {
			continue
		}
		both := m
		if ok {
			both = join(mine, m)
		}
		if !ok || written(both) != written(mine) {
			s.m[k], changed = both, true
		}
	}
	if changed {
		if err := s.save(); err != nil {
			return nil, err
		}
		// Whoever told this may not reach the others.
		s.nudge()
		if s.Changed != nil {
			go s.Changed()
		}
	}
	out := s.marks()
	if phone {
		out = slices.DeleteFunc(out, func(m protocol.ProjectMark) bool { return !forPhones(m) })
	}
	return out, nil
}

// Syncer has the user's devices agree, without the server hearing of it: the addresses of a company's repositories are
// none of its business, as in decision 0207.
type Syncer struct {
	Store *Store
	Self  func() string
	// Devices are the devices this one knows; Dial reaches them, nil while not connected.
	Devices func() []protocol.Device
	Dial    func() http.RoundTripper
	// Asks are the paths on a device whose projects this one needs to tell from others, and Answer is what those here go
	// by; nil for neither.
	Asks   func(device string) []string
	Answer func(paths []string) map[string]string

	mu sync.Mutex
}

// Sync tells the devices that are online what they have not agreed to yet. It runs after each change and whenever this
// device saw the others anew.
func (y *Syncer) Sync(ctx context.Context) {
	for _, d := range y.Devices() {
		if err := y.meet(ctx, d, false); err != nil {
			log.Printf("settings of projects: %s: %v", d.Info.DeviceID, err)
		}
	}
}

// Meet asks one device again, as when it said that something changed there.
func (y *Syncer) Meet(ctx context.Context, device string) error {
	for _, d := range y.Devices() {
		if d.Info.DeviceID == device {
			return y.meet(ctx, d, true)
		}
	}
	return nil
}

func (y *Syncer) meet(ctx context.Context, d protocol.Device, anyway bool) error {
	self, to := y.Self(), d.Info.DeviceID
	if self == "" || !d.Mine || !d.Online || to == "" || to == self || d.Kind != protocol.KindComputer && d.Kind != protocol.KindServer {
		return nil
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	req := protocol.ProjectSync{}
	if y.Asks != nil {
		req.Where = y.Asks(to)
	}
	due := false
	if req.Marks, due = y.Store.due(to, req.Where); !due && !anyway {
		return nil
	}
	got, err := y.ask(ctx, to, req)
	if errors.Is(err, errTooOld) {
		y.Store.agree(to, req.Marks, req.Where)
		return nil
	}
	if err != nil {
		return err
	}
	both, err := y.Store.Merge(got.Marks, false)
	if err != nil {
		return err
	}
	if err := y.Store.hear(to, req.Where, got.Found); err != nil {
		return err
	}
	if written(both) == written(got.Marks) {
		y.Store.agree(to, both, req.Where)
	}
	return nil
}

// Receive answers another of the user's devices.
func (y *Syncer) Receive(req protocol.ProjectSync, phone bool) (protocol.ProjectSync, error) {
	marks, err := y.Store.Merge(req.Marks, phone)
	out := protocol.ProjectSync{Marks: marks}
	if err == nil && !phone && y.Answer != nil && len(req.Where) > 0 && len(req.Where) <= maxWhere {
		out.Found = y.Answer(req.Where)
	}
	return out, err
}

// due is what to tell a device, and whether there is a reason to.
func (s *Store) due(device string, where []string) ([]protocol.ProjectMark, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	marks := s.marks()
	last, met := s.told[device]
	return marks, !met || last.said != written(marks)+written(where) || s.now().Sub(last.at) > lookAgain
}

func (s *Store) agree(device string, marks []protocol.ProjectMark, where []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.told == nil {
		s.told = map[string]agreed{}
	}
	s.told[device] = agreed{said: written(marks) + written(where), at: s.now()}
}

// hear notes what the projects asked for go by.
func (s *Store) hear(device string, where []string, found map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, path := range where {
		project, said := found[path]
		if was, ok := s.found[id(device, path)]; said && (project == "" || soundKey(project)) && (!ok || was != project) {
			s.found[id(device, path)], changed = project, true
		}
	}
	if !changed {
		return nil
	}
	if s.Changed != nil {
		go s.Changed()
	}
	return s.save()
}

func (y *Syncer) ask(ctx context.Context, device string, req protocol.ProjectSync) (reply protocol.ProjectSync, err error) {
	rt := y.Dial()
	if rt == nil {
		return reply, errors.New("not connected")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return reply, fmt.Errorf("encode: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("https://%s:%d/v1/project-sync", device, protocol.Port), bytes.NewReader(body))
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
