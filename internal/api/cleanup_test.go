package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestOnlyTheOwnerCleans(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cats, err := boss.Open(filepath.Join(dir, "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, DataDir: dir, Bosses: cats})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	h := Handler(noInfo, Services{Tasks: m, Workdirs: wd, Remote: true})
	call := func(p auth.Principal, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(auth.WithPrincipal(context.Background(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	owner := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	amy := auth.Principal{UserID: "u_amy", Device: "nAmy"}
	for _, x := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/v1/categories/work/cleanup", "", 200},
		{"GET", "/v1/categories/work/cleanup?match=1", "", 200},
		{"GET", "/v1/categories/work/cleanup?live=1", "", 200},
		{"GET", "/v1/categories/work/cleanup?live=1&match=1&since=17", "", 200},
		{"GET", "/v1/categories/nope/cleanup", "", 404},
		{"GET", "/v1/categories/nope/cleanup?live=1", "", 404},
		{"POST", "/v1/categories/work/cleanup", `{"tasks":[{"task_id":"t_1","lose":true}]}`, 200},
		{"POST", "/v1/categories/work/cleanup", `{"tasks":7}`, 400},
		{"POST", "/v1/categories/work/cleanup", `{"background":true,"tasks":[{"task_id":"t_1"}]}`, 200},
		{"GET", "/v1/categories/work/cleanup/job", "", 200},
		{"GET", "/v1/categories/nope/cleanup/job", "", 404},
		{"POST", "/v1/categories/work/cleanup/stop", "", 200},
		{"POST", "/v1/categories/work/cleanup/clean_1/restore", "", 400},
	} {
		if rec := call(owner, x.method, x.path, x.body); rec.Code != x.want {
			t.Errorf("%s %s = %d %s, want %d", x.method, x.path, rec.Code, rec.Body, x.want)
		}
		if rec := call(amy, x.method, x.path, x.body); rec.Code != http.StatusForbidden {
			t.Errorf("a shared user: %s %s = %d %s", x.method, x.path, rec.Code, rec.Body)
		}
	}
	var got protocol.CleanResponse
	rec := call(owner, "POST", "/v1/categories/work/cleanup", `{"tasks":[{"task_id":"t_1","lose":true}]}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Outcomes) != 1 || got.Outcomes[0].Done {
		t.Errorf("a task that is not there: %v %s", err, rec.Body)
	}
	if rec := call(owner, "PUT", "/v1/categories/work", `{"clean":{"on":true,"since":"2020-01-01T00:00:00Z"}}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "2020") {
		t.Errorf("a client says since when: %d %s", rec.Code, rec.Body)
	}
	if rec := call(owner, "PUT", "/v1/categories/work", `{"clean_more":{"idle_hours":168,"idle_since":"2020-01-01T00:00:00Z"}}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "2020") || !strings.Contains(rec.Body.String(), `"idle_hours":168`) {
		t.Errorf("a client says since when: %d %s", rec.Code, rec.Body)
	}
	if rec := call(amy, "PUT", "/v1/categories/work", `{"clean_more":{"match":true}}`); rec.Code != http.StatusForbidden {
		t.Errorf("a shared user changes the rules: %d", rec.Code)
	}
	if !usersAlone("PUT", "/v1/categories/work") {
		t.Error("a command of an agent may change the rules")
	}
	if !usersAlone("POST", "/v1/categories/work/cleanup") || !usersAlone("POST", "/v1/categories/work/cleanup/stop") {
		t.Error("a command of an agent may clean")
	}
}
