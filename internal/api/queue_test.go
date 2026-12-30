package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestOnlyTheOwnerMovesTheLine(t *testing.T) {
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
	call := func(p auth.Principal, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(auth.WithPrincipal(context.Background(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for _, x := range []struct {
		path, body, says string
		want             int
	}{
		{"/v1/categories/work/queue", `{"on":false}`, `"why":"user"`, 200},
		{"/v1/categories/work/queue", `{"on":true}`, `"busy":[]`, 200},
		{"/v1/categories/nope/queue", `{"on":true}`, "", 404},
		{"/v1/categories/work/queue", `{"on":7}`, "", 400},
		{"/v1/todos/todo_1/queue", `7`, "", 400},
	} {
		if rec := call(auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}, x.path, x.body); rec.Code != x.want || !strings.Contains(rec.Body.String(), x.says) {
			t.Errorf("%s %s = %d %s, want %d", x.path, x.body, rec.Code, rec.Body, x.want)
		}
		if rec := call(auth.Principal{UserID: "u_amy", Device: "nAmy"}, x.path, x.body); rec.Code != http.StatusForbidden {
			t.Errorf("a shared user: %s = %d %s", x.path, rec.Code, rec.Body)
		}
	}
}
