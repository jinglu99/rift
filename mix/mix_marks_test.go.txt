//go:build realtime

package integration

import (
	"slices"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixMarks: what is set for a project on today's Rift leaves an older one as it was; once that is updated it follows,
// and going back to the old program and on again keeps what the user changed there (decision 0272).
func TestMixMarks(t *testing.T) {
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
	project := func(r *riftd, path string) (out protocol.Project) {
		var ps []protocol.Project
		r.do("GET", "/v1/projects", nil, &ps)
		for _, p := range ps {
			if p.Path == path {
				out = p
			}
		}
		return out
	}
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			a := mixTwo(t, serverNow, today, old)
			d, b := a.proj[a.desk], a.proj[a.box]
			set := func(r *riftd, method, path string, body any) {
				t.Helper()
				if code := r.do(method, path, body, nil); code != 200 {
					t.Fatalf("%s %s = %d", method, path, code)
				}
			}
			within(t, 40*time.Second, "desk knows its repository", func() bool { return project(a.desk, d).Repo != "" })
			was, p := project(a.box, b).Name, project(a.desk, d)
			set(a.desk, "PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{d}})
			set(a.desk, "PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: d, Name: "网店"})
			set(a.desk, "PUT", "/v1/project-marks", protocol.MuteProjectsRequest{Projects: []string{"repo:" + p.Repo + "#" + p.RepoDir}, Muted: true})
			time.Sleep(3 * time.Second)
			if owner(a.box, b) != "" || project(a.box, b).Name != was {
				t.Errorf("the old one changed: %q %q", owner(a.box, b), project(a.box, b).Name)
			}
			// From today's client it is changed there by itself, also with the fields it does not know.
			set(a.desk, "PUT", "/v1/devices/"+a.id[a.box]+"/v1/categories/personal", protocol.CategoryChange{Projects: &[]string{b}, ProjectsWere: &[]string{}})
			a.works(t, a.desk, a.box)
			a.works(t, a.box, a.desk)
			if owner(a.box, b) != "personal" || owner(a.desk, d) != "work" {
				t.Errorf("one changed the other: %q %q", owner(a.box, b), owner(a.desk, d))
			}
			as := func(ver string) {
				t.Helper()
				a.box.kill()
				a.box.bin = mixBin(t, ver, "riftd")
				a.box.start()
				within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
			}
			as(today)
			within(t, 30*time.Second, "updated it follows", func() bool { return owner(a.box, b) == "work" && project(a.box, b).Name == "网店" })
			if old == "v0.1.6" {
				// It cannot read today's database, whatever is set for projects.
				return
			}
			as(old)
			if owner(a.box, b) != "work" || project(a.box, b).Name != "网店" {
				t.Errorf("back on the old program: %q %q", owner(a.box, b), project(a.box, b).Name)
			}
			set(a.box, "PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: b, Name: "旧版里改的"})
			set(a.box, "PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{}})
			as(today)
			within(t, 30*time.Second, "what was changed there meanwhile goes for both", func() bool {
				return project(a.desk, d).Name == "旧版里改的" && owner(a.desk, d) == "" && owner(a.box, b) == ""
			})
		})
	}
}
