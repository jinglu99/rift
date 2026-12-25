package envvars

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	pushTimeout = 10 * time.Second
	retryEvery  = time.Minute
	// reportWithin is how long a device that took a value has to report it before it is sent again.
	reportWithin = 5 * time.Second
)

// push is the last time a revision was sent to a device, and whether the device took it or how often it has failed.
type push struct {
	rev   int64
	at    time.Time
	took  bool
	fails int
}

// wait is how long to leave the device alone after p. A device that just restarted is back within seconds, which may go
// unnoticed here, so the first tries follow soon.
func (p push) wait(every time.Duration) time.Duration {
	return min(every, reportWithin<<min(max(p.fails-1, 0), 10))
}

var (
	errTooOld   = errors.New("its Rift does not take variables yet")
	errNoAnswer = errors.New("no answer")
)

// Sync lines this device up with the server's list, reports what it holds, and carries values to the picked devices that
// lack them. It runs whenever the device saw the others anew and after a change; what fails is tried again later.
func (s *Service) Sync(ctx context.Context) {
	b, self, err := s.account()
	if err != nil {
		return
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	before, err := s.Store.All()
	if err != nil {
		log.Printf("envvars: the variables file could not be used: %v", err)
		return
	}
	vars, synced, err := s.fetch(ctx, b)
	if err != nil || !synced {
		return
	}
	if err := s.reconcile(before, vars, self); err != nil {
		log.Printf("envvars: the variables file could not be updated: %v", err)
		return
	}
	retry := s.carry(ctx, vars, self)
	s.report(ctx, b, vars, self)
	s.later(ctx, retry)
}

// later has Sync run once more after d, unless that is arranged already.
func (s *Service) later(ctx context.Context, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d <= 0 || s.Later == nil || s.arranged {
		return
	}
	s.arranged = true
	ctx = context.WithoutCancel(ctx)
	s.Later(d, func() {
		s.mu.Lock()
		s.arranged = false
		s.mu.Unlock()
		s.Sync(ctx)
	})
}

// reconcile settles writes the server never answered and drops what was deleted or taken off this device. Only records
// that stood as they are now before the list was read are touched: the list may be older than the others.
func (s *Service) reconcile(before map[string]Record, vars []protocol.EnvVarMeta, self string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := s.Store.All()
	if err != nil {
		return err
	}
	for id, r := range now {
		if old, ok := before[id]; !ok || s.writing[id] || old.WriteID != r.WriteID || old.Pending != r.Pending {
			continue
		}
		v, listed := find(vars, id)
		if r.Pending {
			if listed && v.WriteID == r.WriteID {
				r.Pending, r.Prev = false, nil
				err = s.Store.Put(r)
			} else {
				err = s.restore(r)
			}
			if err != nil {
				return err
			}
			if r.Pending && r.Prev == nil {
				continue
			}
			if r.Pending {
				r = *r.Prev
			}
		}
		if !listed || r.Kind != protocol.EnvVarPlain && v.Revision > r.Revision && !slices.Contains(v.DeviceIDs, self) {
			if err := s.Store.Delete(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// carry sends each value this device holds at the account's revision to the devices picked for it here. What the server
// says of who holds it only decides whether to send again, never to whom. What failed is to be tried again after retry, 0
// when nothing did.
func (s *Service) carry(ctx context.Context, vars []protocol.EnvVarMeta, self string) (retry time.Duration) {
	recs, err := s.Store.All()
	if err != nil {
		return 0
	}
	own := s.own()
	every := s.RetryEvery
	if every <= 0 {
		every = retryEvery
	}
	due := map[string][]Record{}
	var again time.Duration
	soonest := func(d time.Duration) {
		if again == 0 || d < again {
			again = d
		}
	}
	s.mu.Lock()
	if s.lastPush == nil {
		s.lastPush, s.outdated = map[string]push{}, map[tooOld]bool{}
	}
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		r := recs[id]
		v, ok := find(vars, id)
		if !ok || r.Pending || v.Revision != r.Revision || v.WriteID != r.WriteID {
			continue
		}
		for _, d := range goesTo(r, own) {
			dev, mine := own[d.DeviceID]
			at := pushKey(id, d.DeviceID)
			held := v.Held[d.DeviceID] == r.Revision
			if held {
				delete(s.outdated, tooOld{d.DeviceID, r.Kind})
			}
			if held || mine && !dev.Online {
				// It arrived. Should the device lose it later, by logging out, there is nothing to wait for; nor when one that
				// was away comes back.
				delete(s.lastPush, at)
			}
			if d.DeviceID == self || !mine || !dev.Online || held && !r.Leaving {
				continue
			}
			if last := s.lastPush[at]; last.rev == r.Revision && time.Since(last.at) < last.wait(every) {
				if last.fails > 0 && !s.outdated[tooOld{d.DeviceID, r.Kind}] {
					soonest(last.wait(every) - time.Since(last.at))
				}
				continue
			}
			due[d.DeviceID] = append(due[d.DeviceID], r)
		}
	}
	s.mu.Unlock()

	// One that hangs holds up nothing but what is for itself.
	var wg sync.WaitGroup
	for id, list := range due {
		wg.Go(func() {
			for _, r := range list {
				last, err := s.deliver(ctx, id, r)
				if err != nil && !errors.Is(err, errTooOld) {
					s.mu.Lock()
					soonest(last.wait(every))
					s.mu.Unlock()
				}
				if errors.Is(err, errNoAnswer) {
					// The rest would wait for it as long.
					return
				}
			}
		})
	}
	wg.Wait()
	return again
}

func pushKey(id, device string) string { return id + " " + device }

// deliver sends r to a device it goes to and notes how that went.
func (s *Service) deliver(ctx context.Context, device string, r Record) (push, error) {
	to := protocol.EnvVarDevice{DeviceID: device}
	if i := slices.IndexFunc(r.Devices, func(d protocol.EnvVarDevice) bool { return d.DeviceID == device }); i >= 0 {
		to = r.Devices[i]
	}
	err := s.send(ctx, to, r)
	at := pushKey(r.ID, device)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastPush == nil {
		// Logged out meanwhile.
		return push{}, err
	}
	sent := push{rev: r.Revision, at: time.Now(), took: err == nil}
	if err != nil {
		if last := s.lastPush[at]; last.rev == r.Revision {
			sent.fails = last.fails
		}
		sent.fails++
		log.Printf("envvars: %s did not reach %s: %v", r.ID, device, err)
	}
	s.lastPush[at] = sent
	s.outdated[tooOld{device, r.Kind}] = errors.Is(err, errTooOld)
	// Only the device's own answer counts here: the server's word must not make the last copy go.
	if now, aerr := s.Store.All(); err == nil && r.Leaving && aerr == nil && now[r.ID].WriteID == r.WriteID {
		if derr := s.Store.Delete(r.ID); derr != nil {
			log.Printf("envvars: %s could not be dropped here: %v", r.ID, derr)
		}
	}
	return sent, err
}

// goesTo is where r may go: the devices picked for a secret, all the account's computers and servers for a plain variable.
func goesTo(r Record, own map[string]protocol.Device) []protocol.EnvVarDevice {
	if r.Kind != protocol.EnvVarPlain {
		return r.Devices
	}
	out := []protocol.EnvVarDevice{}
	for _, id := range slices.Sorted(maps.Keys(own)) {
		out = append(out, protocol.EnvVarDevice{DeviceID: id})
	}
	return out
}

// send hands r to d; the body is the only place the value travels, and a secret goes only to the key d had when the user picked it.
func (s *Service) send(ctx context.Context, d protocol.EnvVarDevice, r Record) error {
	key, err := s.DeviceKey(d.DeviceID)
	if err != nil {
		return err
	}
	if r.Kind != protocol.EnvVarPlain && (d.KeyHash == "" || key != d.KeyHash) {
		return errors.New("its key is not the one it was picked with")
	}
	var rt http.RoundTripper
	if s.Dial != nil {
		rt = s.Dial()
	}
	if rt == nil {
		return errors.New("not connected")
	}
	body, err := json.Marshal(protocol.EnvVarPush{ID: r.ID, Name: r.Name, Note: r.Note, Kind: r.Kind, Value: r.Value, Devices: r.Devices, Revision: r.Revision, WriteID: r.WriteID})
	if err != nil {
		return errors.New("could not be encoded")
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut,
		fmt.Sprintf("https://%s:%d/v1/env-var/%s", d.DeviceID, protocol.Port, url.PathEscape(r.ID)), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("%w: %v", errNoAnswer, err)
	}
	defer resp.Body.Close()
	switch {
	// One that knows variables but no kinds refuses the body for a field it does not know.
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusBadRequest && r.Kind == protocol.EnvVarPlain:
		return errTooOld
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("answered %d", resp.StatusCode)
	}
	return nil
}

// report tells the server which revisions are here, when that is not what it has.
func (s *Service) report(ctx context.Context, b Backend, vars []protocol.EnvVarMeta, self string) {
	recs, err := s.Store.All()
	if err != nil {
		return
	}
	held, changed := map[string]int64{}, false
	for _, v := range vars {
		r, ok := recs[v.ID]
		if ok && !r.Pending {
			held[v.ID] = r.Revision
		}
		changed = changed || held[v.ID] != v.Held[self]
	}
	if !changed {
		return
	}
	if err := b.PutEnvVarHeld(ctx, protocol.EnvVarHeld{Held: held}); err != nil {
		log.Printf("envvars: what this device holds was not reported: %v", err)
	}
}

// Receive takes a variable from another device of the account: this device must be among those picked for it, and once it
// is here only one of the devices already picked, by the key it had then, may change it. A plain variable is taken from
// any of the account's computers and servers.
func (s *Service) Receive(ctx context.Context, fromDevice, fromKeyHash string, p protocol.EnvVarPush) error {
	b, self, err := s.account()
	if err != nil {
		return err
	}
	value, err := cleanValue(p.Kind, p.Value)
	if err != nil || checkName(p.Kind, p.Name) != nil || p.Kind == protocol.EnvVarPlain && len(p.Devices) > 0 || p.ID == "" || p.WriteID == "" || p.Revision < 1 {
		return &Error{http.StatusBadRequest, "请求格式不对"}
	}
	sender := protocol.EnvVarDevice{DeviceID: fromDevice, KeyHash: fromKeyHash}
	if fromDevice == "" || fromKeyHash == "" {
		return errNotPicked
	}
	if p.Kind == protocol.EnvVarPlain {
		return s.receivePlain(ctx, b, p, value)
	}
	recs, err := s.Store.All()
	if err != nil {
		return stored(err)
	}
	// This device may have been away while the one it knew handed the variable to another and left. What it has is outdated
	// then, and the newcomer's copy is taken as a first arrival.
	outdated := false
	if old, have := recs[p.ID]; have && !slices.Contains(old.Devices, sender) {
		if vars, synced, ferr := s.fetch(ctx, b); ferr == nil && synced {
			v, ok := find(vars, p.ID)
			outdated = ok && v.Revision > old.Revision && v.Revision == p.Revision && v.WriteID == p.WriteID
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if recs, err = s.Store.All(); err != nil {
		return stored(err)
	}
	old, have := recs[p.ID]
	if have && old.Kind != p.Kind {
		return errNotPicked
	}
	first := !have || outdated
	if !slices.Contains(p.Devices, protocol.EnvVarDevice{DeviceID: self, KeyHash: s.SelfKey()}) {
		return errNotPicked
	}
	// A device handing the variable over as it leaves is not on the new list, so a first arrival is checked by key when it is.
	if !first && !slices.Contains(old.Devices, sender) || first && standIn(p.Devices, sender) {
		return errNotPicked
	}
	switch {
	case have && (old.Pending || s.writing[p.ID]):
		return errChanged
	case have && p.Revision <= old.Revision:
		return nil
	}
	return stored(s.Store.Put(Record{ID: p.ID, Name: p.Name, Note: CleanNote(p.Note), Value: value, Devices: p.Devices, Revision: p.Revision, WriteID: p.WriteID,
		Unconfirmed: first || old.Unconfirmed}))
}

// receivePlain takes only what the server counts as the latest: any computer of the account may send a plain variable, and
// one gone wrong must not put a value here that no later edit gets past.
func (s *Service) receivePlain(ctx context.Context, b Backend, p protocol.EnvVarPush, value string) error {
	vars, _, err := s.fetch(ctx, b)
	if err != nil {
		return err
	}
	if v, ok := find(vars, p.ID); !ok || v.Revision != p.Revision || v.WriteID != p.WriteID {
		return errChanged
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.Store.All()
	if err != nil {
		return stored(err)
	}
	old, have := recs[p.ID]
	switch {
	case have && old.Kind != p.Kind:
		return errNotPicked
	case have && (old.Pending || s.writing[p.ID]):
		return errChanged
	case have && p.Revision <= old.Revision:
		return nil
	}
	return stored(s.Store.Put(Record{ID: p.ID, Name: p.Name, Note: CleanNote(p.Note), Kind: p.Kind, Value: value, Revision: p.Revision, WriteID: p.WriteID}))
}

// standIn is whether the list names sender's device with another key.
func standIn(list []protocol.EnvVarDevice, sender protocol.EnvVarDevice) bool {
	return slices.ContainsFunc(list, func(d protocol.EnvVarDevice) bool {
		return d.DeviceID == sender.DeviceID && d.KeyHash != sender.KeyHash
	})
}
