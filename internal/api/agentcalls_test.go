package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
)

func TestWhatOnlyTheUserMayDo(t *testing.T) {
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"POST", "/v1/tasks/t_1/permissions/r_1", true},
		{"PUT", "/v1/tasks/t_1/permission_mode", true},
		{"PUT", "/v1/tasks/t_1/agent", true},
		{"POST", "/v1/tasks/t_1/plan", true},
		{"PUT", "/v1/tasks/t_1/seen", true},
		{"GET", "/v1/tasks/t_1/terminal", true},
		{"POST", "/v1/tasks/t_1/terminal/close", true},
		{"GET", "/v1/agents/claude_code/login", true},
		{"POST", "/v1/tasks/t_1/messages", false},
		{"GET", "/v1/tasks", false},
		{"PUT", "/v1/providers/p_1", false},
		{"PUT", "/v1/categories/work", true},
		{"POST", "/v1/categories/work/boss", true},
		{"POST", "/v1/categories", true},
		{"GET", "/v1/categories", false},
		{"PATCH", "/v1/todos/todo_1", true},
		{"POST", "/v1/todos/todo_1/back", true},
		{"POST", "/v1/todos/todo_1/start", true},
		{"POST", "/v1/todos/todo_1/queue", true},
		{"POST", "/v1/todos/todo_1/hand", true},
		{"POST", "/v1/categories/work/queue", true},
		{"GET", "/v1/todos", false},
		{"GET", "/v1/works", true},
		{"PATCH", "/v1/works/w_1", true},
		{"POST", "/v1/works/w_1/end", true},
		{"POST", "/v1/works/w_1/archive", true},
		{"POST", "/v1/tasks/t_1/let-others", true},
		{"GET", "/v1/project-rules", true},
		{"PUT", "/v1/project-rules", true},
		// Making a port of another device reachable here stays something the user may approve (decision 0203).
		{"POST", "/v1/port-maps", false},
	} {
		if got := usersAlone(c.method, c.path); got != c.want {
			t.Errorf("%s %s: %v", c.method, c.path, got)
		}
	}
}

// What decode would read of a call is what is looked at.
func TestFieldsAreSeenHoweverTheyAreSent(t *testing.T) {
	for _, body := range []string{`{"prompt":"x","todo_id":"todo_1"}`, `{"todo_id":"todo_1"} {}`, `{"todo_id":"todo_1"} trailing`} {
		r := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader(body))
		call := map[string]any{}
		if err := describeBody(r, r.URL.Path, call); err != nil {
			t.Fatal(err)
		}
		if f, _ := call["fields"].([]string); !slices.Contains(f, "todo_id") {
			t.Errorf("%s: %v", body, f)
		}
	}
}

func TestOnDevice(t *testing.T) {
	for in, want := range map[string][2]string{
		"/v1/tasks":                 {"", "/v1/tasks"},
		"/v1/devices":               {"", "/v1/devices"},
		"/v1/devices/d1/v1/tasks/t": {"d1", "/v1/tasks/t"},
	} {
		if d, p := onDevice(in); d != want[0] || p != want[1] {
			t.Errorf("%s: %q %q", in, d, p)
		}
	}
}

func TestCardNamesFieldsButNotTheirValues(t *testing.T) {
	body := `{"name":"x","api_key":"sk-secret-1"}`
	r := httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(body))
	call := map[string]any{}
	if err := describeBody(r, r.URL.Path, call); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(call["fields"], []string{"api_key", "name"}) {
		t.Errorf("fields %v", call["fields"])
	}
	if b, _ := json.Marshal(call); strings.Contains(string(b), "sk-secret-1") {
		t.Errorf("the card has a key: %s", b)
	}
	if rest, _ := io.ReadAll(r.Body); string(rest) != body {
		t.Errorf("the handler would read %q", rest)
	}
}

func TestCardShowsWhatATaskIsTold(t *testing.T) {
	long := strings.Repeat("字", maxCallText+5)
	r := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader(`{"prompt":"`+long+`","permission_mode":"all","workdir":"/w"}`))
	call := map[string]any{}
	if err := describeBody(r, r.URL.Path, call); err != nil {
		t.Fatal(err)
	}
	if call["permission_mode"] != "all" || call["workdir"] != "/w" || call["text"] != strings.Repeat("字", maxCallText)+"…" {
		t.Errorf("card %v", call)
	}
}

// Without tasks there is nobody to ask, so an agent gets nothing while the user goes on as before.
func TestAgentIsRefusedWhereNobodyCanBeAsked(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{})
	for task, want := range map[string]int{"": 200, "t_1": 403} {
		r := httptest.NewRequest("GET", "/v1/info", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Local: true, Owner: true, AgentTask: task})))
		if w.Code != want {
			t.Errorf("task %q: %d", task, w.Code)
		}
	}
}
