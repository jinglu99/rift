package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestAProjectIsSetOnce: whose a project is, its name and whether to be told of it, set on one device, go for all of the
// user's devices, also for one that was off meanwhile; neither rift-server nor a log hears of it.
func TestAProjectIsSetOnce(t *testing.T) {
	a := newEnvAccount(t)
	const remote, key = "https://code.example.com/acme/webshop.git", "repo:code.example.com/acme/webshop#"
	at := map[*riftd]string{a.desk: a.desk.kept("webshop", remote, false), a.box: a.box.kept("webshop-clone", remote, false)}
	loose := a.box.kept("webshop", "https://code.example.com/other/webshop.git", false)
	owner := func(r *riftd, path string) string {
		var cs []protocol.Category
		r.do("GET", "/v1/categories", nil, &cs)
		for _, c := range cs {
			if slices.Contains(c.Projects, path) {
				return c.ID
			}
		}
		return ""
	}
	name := func(r *riftd, path string) string {
		var ps []protocol.Project
		r.do("GET", "/v1/projects", nil, &ps)
		i := slices.IndexFunc(ps, func(p protocol.Project) bool { return p.Path == path })
		return ps[i].Name
	}
	muted := func(r *riftd) string {
		var list []map[string]any
		r.do("GET", "/v1/project-marks", nil, &list)
		for _, m := range list {
			if m["project"] == key {
				return fmt.Sprint(m["muted"])
			}
		}
		return "nothing"
	}
	give := func(r *riftd, id string, paths ...string) {
		t.Helper()
		paths = append([]string{}, paths...)
		if code := r.do("PUT", "/v1/categories/"+id, protocol.CategoryChange{Projects: &paths}, nil); code != 200 {
			t.Fatalf("give to %s = %d", id, code)
		}
	}
	rename := func(r *riftd, to string) {
		t.Helper()
		if code := r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: at[r], Name: to, InitScript: "echo not-for-others"}, nil); code != 200 {
			t.Fatalf("rename = %d", code)
		}
	}
	mute := func(r *riftd, on bool) {
		t.Helper()
		if code := r.do("PUT", "/v1/project-marks", map[string]any{"projects": []string{key}, "muted": on}, nil); code != 200 {
			t.Fatalf("mute = %d", code)
		}
	}

	give(a.desk, "work", at[a.desk])
	eventually(t, "box has it with the same boss", func() bool { return owner(a.box, at[a.box]) == "work" })
	rename(a.box, "网店")
	eventually(t, "desk calls it the same", func() bool { return name(a.desk, at[a.desk]) == "网店" })
	// Rack has no such project, and is told and tells all the same.
	mute(a.rack, true)
	eventually(t, "all keep quiet of it", func() bool { return muted(a.desk) == "true" && muted(a.box) == "true" })
	if owner(a.box, loose) != "" || name(a.box, loose) != "webshop" {
		t.Error("another project of the same name was taken for it")
	}

	a.box.kill()
	eventually(t, "desk sees that box is off", func() bool {
		var list []protocol.Device
		a.desk.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, a.id[a.box])
		return ok && !d.Online
	})
	give(a.desk, "personal", at[a.desk])
	rename(a.desk, "新网店")
	mute(a.desk, false)
	a.box.start()
	eventually(t, "box follows once it is back", func() bool {
		return owner(a.box, at[a.box]) == "personal" && name(a.box, at[a.box]) == "新网店" && muted(a.box) == "false"
	})
	if owner(a.desk, at[a.desk]) != "personal" || name(a.desk, at[a.desk]) != "新网店" || muted(a.desk) != "false" {
		t.Error("what box had before is back on desk")
	}
	late := a.rack.kept("clone", remote, false)
	eventually(t, "one that gets it later has it so", func() bool { return owner(a.rack, late) == "personal" && name(a.rack, late) == "新网店" })
	give(a.box, "personal")
	eventually(t, "taken out on one, it is on all", func() bool { return owner(a.desk, at[a.desk]) == "" && owner(a.rack, late) == "" })

	for _, r := range []*riftd{a.desk, a.rack} {
		b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "project-marks.json"))
		if err != nil || strings.Contains(string(b), "not-for-others") {
			t.Errorf("a script is passed on: %v", err)
		}
	}
	if where := holdsAny(a.serverData, "acme/webshop", "网店"); where != "" {
		t.Errorf("rift-server's files hold it: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if strings.Contains(l.String(), "acme/webshop") {
			t.Errorf("a log holds it:\n%s", l.String())
		}
	}
}
