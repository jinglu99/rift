package portmap

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "port-grants.json")
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	g, err := OpenGrants(path, clock)
	if err != nil || len(g.List("")) != 0 {
		t.Fatal(err)
	}
	for _, x := range []struct {
		user, name string
		port       int
	}{{"u_b", "Bo", 3000}, {"u_a", "Amy", 3000}, {"u_a", "Amy", 80}, {"u_a", "Amy", 80}} {
		if err := g.Put(x.user, x.name, x.port); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Put("u_a", "Amy", 0); !errors.Is(err, ErrPort) {
		t.Fatalf("port 0: %v", err)
	}
	if l := g.List(""); len(l) != 3 || l[0].Port != 80 || l[1].UserName != "Amy" || l[2].UserName != "Bo" {
		t.Fatalf("list = %+v", l)
	}
	if l := g.List("u_b"); len(l) != 1 || l[0].UserID != "u_b" {
		t.Fatalf("Bo's = %+v", l)
	}
	if !g.Until("u_a", 3000).Equal(now.Add(GrantTTL)) || !g.Until("u_b", 80).IsZero() || !g.Until("", 3000).IsZero() {
		t.Fatal("wrong ports are open")
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", st, err)
	}

	again, err := OpenGrants(path, clock)
	if err != nil || len(again.List("")) != 3 {
		t.Fatalf("after a restart: %v %v", again.List(""), err)
	}
	if err := again.Keep(func(x protocol.PortGrant) bool { return x.UserID == "u_b" }); err != nil || len(again.List("")) != 1 {
		t.Fatalf("keep: %v %v", again.List(""), err)
	}
	now = now.Add(GrantTTL)
	if !again.Until("u_b", 3000).IsZero() || len(again.List("")) != 0 {
		t.Fatal("still open after its time")
	}
	if err := again.Keep(func(protocol.PortGrant) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("an empty file is left: %v", err)
	}
	if err := os.WriteFile(path, []byte(`[{"port":3000,`), 0o600); err != nil {
		t.Fatal(err)
	}
	if g, err := OpenGrants(path, clock); err != nil || len(g.List("")) != 0 {
		t.Fatalf("a broken file: %v", err)
	}
	for i := range maxGrants {
		if err := again.Put("u", "U", i+1); err != nil {
			t.Fatal(err)
		}
	}
	if err := again.Put("u", "U", 9999); !errors.Is(err, ErrTooManyGrants) {
		t.Fatalf("one too many: %v", err)
	}
}

func TestSharedConnectionsEndAlone(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	h := NewHost(nil)
	open := func(user string, until time.Time) *Stream {
		t.Helper()
		s, err := h.Dial(t.Context(), From{Device: "d" + user, User: user, Until: until}, svc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	later := time.Now().Add(time.Hour)
	owner, amy, bo, short := open("", time.Time{}), open("amy", later), open("bo", later), open("cy", time.Now().Add(30*time.Millisecond))
	h.CloseUnless(func(user string, port int) bool { return user != "amy" || port != svc })
	if amy.ctx.Err() == nil || owner.ctx.Err() != nil || bo.ctx.Err() != nil {
		t.Fatal("the wrong connections ended")
	}
	select {
	case <-short.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a connection outlived its grant")
	}
}
