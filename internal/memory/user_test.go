package memory

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"rift/internal/protocol"
)

func wantStatus(t *testing.T, what string, err error, status int) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Status != status {
		t.Errorf("%s: %v, want %d", what, err, status)
	}
}

func TestUserEditsMemories(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	m, err := s.Save(ctx, protocol.SaveMemoryRequest{Scope: projA, Title: "部署", Body: "一"})
	if err != nil || m.TaskID != "" || m.Version == "" {
		t.Fatalf("new: %+v, %v", m, err)
	}
	first := m.Version
	if m, err = s.Save(ctx, protocol.SaveMemoryRequest{ID: m.ID, Version: first, Title: "部署", Body: "二"}); err != nil || m.Body != "二" || m.Scope != projA {
		t.Fatalf("change: %+v, %v", m, err)
	}
	_, err = s.Save(ctx, protocol.SaveMemoryRequest{ID: m.ID, Version: first, Title: "部署", Body: "三"})
	wantStatus(t, "over a version not seen", err, http.StatusConflict)
	_, err = s.Save(ctx, protocol.SaveMemoryRequest{ID: "m_gone", Title: "x"})
	wantStatus(t, "one that is not there", err, http.StatusNotFound)
	for _, scope := range []string{"", "project", "other:x"} {
		_, err = s.Save(ctx, protocol.SaveMemoryRequest{Scope: scope, Title: "x"})
		wantStatus(t, "scope "+scope, err, http.StatusBadRequest)
	}

	secret := protocol.SaveMemoryRequest{Scope: UserScope, Title: "示例", Body: "密码：" + "Qw3rty-2026"}
	_, err = s.Save(ctx, secret)
	wantStatus(t, "looks like a secret", err, http.StatusUnprocessableEntity)
	secret.NotASecret = true
	if _, err = s.Save(ctx, secret); err != nil {
		t.Errorf("the user says it is none: %v", err)
	}
	// Of a value Rift keeps as a variable there is no doubt.
	_, err = s.Save(ctx, protocol.SaveMemoryRequest{Scope: UserScope, Title: "x", Body: "blue-horse-battery", NotASecret: true})
	wantStatus(t, "a variable's value", err, http.StatusUnprocessableEntity)

	if err := s.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	gone, err := s.List(ctx, projA, true)
	if err != nil || len(gone) != 1 || gone[0].Title != "部署" || gone[0].Body != "二" || !gone[0].Deleted {
		t.Fatalf("deleted ones: %+v, %v", gone, err)
	}
	old, err := s.Versions(ctx, m.ID)
	if err != nil || len(old) != 2 || old[0].Memory.Version == "" {
		t.Fatalf("versions: %+v, %v", old, err)
	}
	back, err := s.Restore(ctx, m.ID, old[1].Memory.Version)
	if err != nil || back.Body != "一" || back.Deleted {
		t.Errorf("restored %+v, %v", back, err)
	}
	if live, _ := s.List(ctx, projA, false); len(live) != 1 || live[0].Version != back.Version {
		t.Errorf("live: %+v", live)
	}
	_, err = s.Restore(ctx, m.ID, "99.x")
	wantStatus(t, "a version that is not there", err, http.StatusNotFound)
}

func TestUndo(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	a := caller{t, s, projA}
	made := a.save("project", "起初", "一")
	if made.Version == "" {
		t.Fatal("a note names no version")
	}
	// Taking back that it was made.
	if err := s.Undo(ctx, made.ID, made.Version); err != nil {
		t.Fatal(err)
	}
	if live, _ := s.List(ctx, projA, false); len(live) != 0 {
		t.Errorf("still there: %+v", live)
	}
	wantStatus(t, "twice", s.Undo(ctx, made.ID, made.Version), http.StatusConflict)

	made = a.save("project", "起初", "一")
	m, _ := s.Store.Get(ctx, made.ID)
	_, changed := a.do(protocol.AgentMemoryRequest{Action: protocol.MemorySave, ID: m.ID, Version: version(m), Title: "改过", Body: "二"})
	wantStatus(t, "an earlier change", s.Undo(ctx, made.ID, made.Version), http.StatusConflict)
	if err := s.Undo(ctx, changed.ID, changed.Version); err != nil {
		t.Fatal(err)
	}
	if m, _ = s.Store.Get(ctx, made.ID); m.Title != "起初" || m.Body != "一" {
		t.Errorf("after taking back a change: %+v", m)
	}
	_, gone := a.do(protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: m.ID})
	if err := s.Undo(ctx, gone.ID, gone.Version); err != nil {
		t.Fatal(err)
	}
	if m, _ = s.Store.Get(ctx, made.ID); m.Deleted || m.Title != "起初" {
		t.Errorf("after taking back a deletion: %+v", m)
	}
}

func TestSettlingAConflict(t *testing.T) {
	ctx := context.Background()
	for _, restore := range []bool{false, true} {
		l := newLan(t, "a", "b")
		note := l.at("a").save("project", "起初", "")
		l.share("a", false, "a", "b")
		l.settle()
		l.online("b", false)
		l.at("a").edit(note, "甲改的")
		l.at("b").edit(note, "乙改的")
		l.online("b", true)
		l.settle()
		s := l.devs["a"]
		old, _ := s.Versions(ctx, note.ID)
		i := slices.IndexFunc(old, func(v protocol.MemoryVersion) bool { return v.Conflict })
		var err error
		want := l.titles("a")
		if restore {
			want = old[i].Memory.Title
			_, err = s.Restore(ctx, note.ID, old[i].Memory.Version)
		} else {
			err = s.KeepCurrent(ctx, note.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		if m, _ := s.Store.Get(ctx, note.ID); m.Conflict || m.Title != want {
			t.Errorf("restore %v: %+v, want %q without a conflict", restore, m, want)
		}
		l.settle()
		l.want("b", want)
	}
}

func TestNewProjectsStartWithTheUsualDevices(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	for _, d := range []string{"a", "c"} {
		l.devs[d].Usual = func() []string { return []string{"b", "left-the-account"} }
	}
	l.at("a").save("user", "偏好", "")
	l.at("a").save("project", "甲", "body-of-a")
	l.settle()
	l.want("b", "甲")
	if v, _ := l.devs["a"].Scope(context.Background(), UserScope); len(v.Devices) != 1 {
		t.Errorf("what applies to the user went out by itself: %+v", v.Devices)
	}
	// The user took b off: the next memory does not bring it back.
	l.share("a", false, "a")
	l.settle()
	l.at("a").save("project", "甲二", "")
	l.settle()
	l.want("b", "")

	l.at("b").save("project", "乙", "body-of-b")
	l.at("c").save("project", "丙", "body-of-c")
	l.settle()
	l.want("b", "乙")
	if s := l.state("c", "b").State; s != protocol.MemoryDeviceUnmerged || l.heard("c", "body-of-b") {
		t.Errorf("b has its own: state %s", s)
	}
}
