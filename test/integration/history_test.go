package integration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// A new connection lists tasks without their history; a client loads it page by page (decision 0095).
func TestEventStreamLeavesHistoryToPaging(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "[[unknown]]", ClientMsgID: "h1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "再说一遍", ClientMsgID: "h2"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	task = r.wait(task.ID, protocol.TaskIdle)

	fresh := streamFor(t, r, "/v1/events", time.Second)
	if !strings.Contains(fresh, `"id":"`+task.ID+`"`) || strings.Contains(fresh, "event: event") {
		t.Fatalf("a new connection should list the task without its events:\n%s", fresh)
	}

	all := r.events(task.ID)
	var paged []protocol.Event
	for since := int64(0); ; {
		var page []protocol.Event
		if code := r.do("GET", fmt.Sprintf("/v1/tasks/%s/events?since=%d&limit=3", task.ID, since), nil, &page); code != 200 {
			t.Fatalf("page after %d: %d", since, code)
		}
		paged = append(paged, page...)
		if len(page) < 3 {
			break
		}
		since = page[len(page)-1].Seq
	}
	if len(paged) != len(all) || len(all) == 0 || all[len(all)-1].Seq != task.LastSeq || int64(len(all)) >= task.LastSeq {
		t.Fatalf("paged %d, whole %d, last seq %d: want the same non-raw events ending at the last seq", len(paged), len(all), task.LastSeq)
	}
	for i, ev := range paged {
		if ev.Seq != all[i].Seq || ev.Type == protocol.EventRaw {
			t.Fatalf("paged event %d = %+v, want seq %d and no raw", i, ev, all[i].Seq)
		}
	}

	// The latest page and older pages before its first seq put the same events back together.
	var backward []protocol.Event
	for before := int64(0); ; {
		var page []protocol.Event
		if code := r.do("GET", fmt.Sprintf("/v1/tasks/%s/events?before=%d&limit=3", task.ID, before), nil, &page); code != 200 {
			t.Fatalf("page before %d: %d", before, code)
		}
		backward = append(page, backward...)
		if len(page) < 3 {
			break
		}
		before = page[0].Seq
	}
	if len(backward) != len(all) {
		t.Fatalf("backward paged %d, whole %d", len(backward), len(all))
	}
	for i, ev := range backward {
		if ev.Seq != all[i].Seq || ev.Type == protocol.EventRaw {
			t.Fatalf("backward event %d = %+v, want seq %d and no raw", i, ev, all[i].Seq)
		}
	}

	mid := all[len(all)/2].Seq
	resumed := streamFor(t, r, fmt.Sprintf("/v1/events?since=%s:%d", task.ID, mid), time.Second)
	if want := strings.Count(resumed, "event: event"); want != len(all)-len(all)/2-1 {
		t.Fatalf("resuming after seq %d sent %d events, want %d:\n%s", mid, want, len(all)-len(all)/2-1, resumed)
	}
}

// A command that began in the background before the latest page comes with it as long as it runs (decision 0176).
func TestLatestPageCarriesWhatRunsInTheBackground(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "[[longtask bash 60000 bg]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[many 5]]", ClientMsgID: "c2"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	carried := func(query string) (ids []string) {
		t.Helper()
		var page []protocol.Event
		if code := r.do("GET", "/v1/tasks/"+task.ID+"/events?before=0&limit=3"+query, nil, &page); code != 200 {
			t.Fatalf("latest page: %d", code)
		}
		for _, ev := range page {
			if ev.Carried {
				ids = append(ids, string(ev.Type)+" "+ev.ToolUseID)
			}
		}
		return ids
	}
	got := carried("&carry=1")
	if len(got) != 2 || !strings.HasPrefix(got[0], "tool_call ") || got[1] != "task_started "+strings.TrimPrefix(got[0], "tool_call ") {
		t.Fatalf("carried %q, want the command and its start", got)
	}
	if got := carried(""); got != nil {
		t.Fatalf("carried %q without being asked", got)
	}
	id := strings.TrimPrefix(got[0], "tool_call ")
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/steps/"+id+"/stop", nil, nil); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	eventually(t, "the stopped command is no longer carried", func() bool { return carried("&carry=1") == nil })
}

// streamFor reads /v1/events for a while and returns what arrived.
func streamFor(t *testing.T, r *riftd, path string, d time.Duration) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://riftd"+path, nil)
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
