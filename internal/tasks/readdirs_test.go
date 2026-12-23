package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// outsideDoc makes ~/.hotspot_doc/repos/a.md, a knowledge base a skill reads, outside every project.
func outsideDoc(t *testing.T) (file, dir string) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(home, ".hotspot_doc")
	file = filepath.Join(dir, "repos", "a.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("doc"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, dir
}

func lastRequest(t *testing.T, e *env, id string) protocol.Event {
	t.Helper()
	reqs := find(e.events(t, id), protocol.EventPermissionRequest)
	if len(reqs) == 0 {
		t.Fatalf("no permission request; events %v", e.types(t, id))
	}
	return reqs[len(reqs)-1]
}

// Reading outside the allowlist asks the owner, offering the folder under home (decision 0115).
func TestReadOutsideAsksAndRemembers(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	file, dir := outsideDoc(t)
	task := e.create(t, protocol.PermissionAuto, "[[read "+file+"]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	req := lastRequest(t, e, task.ID)
	if req.SuggestedReadDir != dir {
		t.Fatalf("suggested_read_dir = %q, want %q", req.SuggestedReadDir, dir)
	}
	var ue *UserError
	for _, bad := range []protocol.PermissionDecisionRequest{
		{Decision: protocol.DecisionAllow, AlwaysReadDir: filepath.Dir(dir)},
		{Decision: protocol.DecisionDeny, AlwaysReadDir: dir},
	} {
		if _, err := e.m.Respond(ctx, task.ID, req.RequestID, bad); !errors.As(err, &ue) {
			t.Fatalf("Respond(%+v) = %v, want a UserError", bad, err)
		}
	}
	if len(e.wd.ReadDirs()) != 0 {
		t.Fatalf("remembered before approving: %v", e.wd.ReadDirs())
	}
	if _, err := e.m.Respond(ctx, task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysReadDir: dir}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	real, _ := filepath.EvalSymlinks(dir)
	if got := e.wd.ReadDirs(); !slices.Equal(got, []string{real}) {
		t.Fatalf("read dirs = %v, want %v", got, real)
	}

	again := e.create(t, protocol.PermissionAuto, "[[read "+file+"]]")
	e.wait(t, again.ID, protocol.TaskIdle)
	res := find(e.events(t, again.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Decision != protocol.DecisionAllow || res[0].Reason != protocol.ResolvedByPolicy {
		t.Fatalf("second read resolved %+v", res)
	}
}

// In "all" the owner is not asked about files outside the project, folders of keys included (decision 0142).
func TestAllReachesOutsideWithoutAsking(t *testing.T) {
	e := setup(t)
	file, _ := outsideDoc(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"[[read " + file + "]]", "[[read " + filepath.Join(home, ".claude", "skills", "x.md") + "]]", "[[write " + filepath.Join(home, "note.txt") + "]]"} {
		task := e.create(t, protocol.PermissionAll, prompt)
		e.wait(t, task.ID, protocol.TaskIdle)
		if slices.Contains(e.types(t, task.ID), "status:waiting") {
			t.Fatalf("%s asked the user", prompt)
		}
		res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
		if len(res) != 1 || res[0].Decision != protocol.DecisionAllow || res[0].Reason != protocol.ResolvedByPolicy {
			t.Fatalf("%s resolved %+v", prompt, res)
		}
	}
}

// Allowing once remembers nothing; a request inside a project offers no folder.
func TestReadOutsideAllowOnce(t *testing.T) {
	e := setup(t)
	file, _ := outsideDoc(t)
	task := e.create(t, protocol.PermissionAsk, "[[read "+file+"]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	req := lastRequest(t, e, task.ID)
	if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if len(e.wd.ReadDirs()) != 0 {
		t.Fatalf("allowing once remembered %v", e.wd.ReadDirs())
	}
	inside := e.create(t, protocol.PermissionAsk, "[[read "+filepath.Join(e.workdir, "a.go")+"]]")
	e.wait(t, inside.ID, protocol.TaskWaiting)
	if got := lastRequest(t, e, inside.ID).SuggestedReadDir; got != "" {
		t.Fatalf("a read inside the project offered %q", got)
	}
}

// A folder of keys and tokens is never offered for "always allow", and naming it in the answer is refused
// (decision 0126).
func TestReadOutsideCredentialFolderNotOffered(t *testing.T) {
	e := setup(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".ssh/config", ".claude/settings.json"} {
		file := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		task := e.create(t, protocol.PermissionAuto, "[[read "+file+"]]")
		e.wait(t, task.ID, protocol.TaskWaiting)
		req := lastRequest(t, e, task.ID)
		if req.SuggestedReadDir != "" {
			t.Fatalf("%s offered %q for \"always allow\"", rel, req.SuggestedReadDir)
		}
		_, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysReadDir: filepath.Dir(file)})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("answering with %s as the folder to remember = %v, want a UserError", filepath.Dir(file), err)
		}
		if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
			t.Fatal(err)
		}
		e.wait(t, task.ID, protocol.TaskIdle)
	}
	if len(e.wd.ReadDirs()) != 0 {
		t.Fatalf("a folder of credentials was remembered: %v", e.wd.ReadDirs())
	}
}

// A shared user is never asked about, nor let into, the owner's read-only folders.
func TestSharedUserReadOutsideDenied(t *testing.T) {
	e, share, _ := sharedEnv(t)
	file, dir := outsideDoc(t)
	if _, err := e.wd.AddReadDir(dir); err != nil {
		t.Fatal(err)
	}
	task, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAll, "[[read "+file+"]]")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Decision != protocol.DecisionDeny {
		t.Fatalf("shared user's read resolved %+v", res)
	}
}
