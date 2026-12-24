package portmap

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	// GrantTTL is short because a grant names a port, not a program: another service may use the port tomorrow.
	GrantTTL  = 24 * time.Hour
	maxGrants = 200
)

var ErrTooManyGrants = fmt.Errorf("开放的网页太多，最多 %d 个，请先收回几个", maxGrants)

// Grants are the ports the owner opened to people the device is shared with (decision 0169).
type Grants struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	list []protocol.PortGrant
}

// OpenGrants reads the grants at path; a missing file means none.
func OpenGrants(path string, now func() time.Time) (*Grants, error) {
	g := &Grants{path: path, now: now}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read port grants: %w", err)
	}
	if json.Unmarshal(b, &g.list) != nil {
		// Losing them only means opening a page again; trusting half a file could open one too many.
		g.list = nil
	}
	return g, nil
}

func (g *Grants) live() []protocol.PortGrant {
	now := g.now()
	return slices.DeleteFunc(slices.Clone(g.list), func(x protocol.PortGrant) bool { return !until(x).After(now) })
}

func until(x protocol.PortGrant) time.Time {
	t, _ := time.Parse(time.RFC3339, x.ExpiresAt)
	return t
}

// List is what is open to userID, or to everybody for "".
func (g *Grants) List(userID string) []protocol.PortGrant {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []protocol.PortGrant{}
	for _, x := range g.live() {
		if userID == "" || x.UserID == userID {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b protocol.PortGrant) int {
		return cmp.Or(a.Port-b.Port, cmp.Compare(a.UserName, b.UserName), cmp.Compare(a.UserID, b.UserID))
	})
	return out
}

// Until says how long userID may still open port; the zero time means not at all.
func (g *Grants) Until(userID string, port int) time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range g.live() {
		if x.UserID == userID && x.Port == port {
			return until(x)
		}
	}
	return time.Time{}
}

// Put opens port to a user for another GrantTTL.
func (g *Grants) Put(userID, name string, port int) error {
	if port < 1 || port > 65535 {
		return ErrPort
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	next := slices.DeleteFunc(g.live(), func(x protocol.PortGrant) bool { return x.UserID == userID && x.Port == port })
	if len(next) >= maxGrants {
		return ErrTooManyGrants
	}
	return g.save(append(next, protocol.PortGrant{Port: port, UserID: userID, UserName: name,
		ExpiresAt: g.now().Add(GrantTTL).UTC().Format(time.RFC3339)}))
}

// Keep drops every grant keep says no to.
func (g *Grants) Keep(keep func(protocol.PortGrant) bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	next := slices.DeleteFunc(g.live(), func(x protocol.PortGrant) bool { return !keep(x) })
	if len(next) == len(g.list) {
		return nil
	}
	return g.save(next)
}

func (g *Grants) save(next []protocol.PortGrant) error {
	if len(next) == 0 {
		if err := os.Remove(g.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove port grants: %w", err)
		}
		g.list = nil
		return nil
	}
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(g.path), ".port-grants-*")
	if err != nil {
		return fmt.Errorf("save port grants: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), g.path) // CreateTemp makes it 0600
	}
	if err != nil {
		return fmt.Errorf("save port grants: %w", err)
	}
	g.list = next
	return nil
}
