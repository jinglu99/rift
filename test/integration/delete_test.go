package integration

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// A deleted task is gone for good: from the list, the event stream and every file riftd keeps, also after a restart. A
// client that was away finds it missing from the snapshots before synced. What is pinned stays pinned.
func TestDeleteTaskForGood(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	const secret = "zebra-crossing-7391 不想留下的话"
	create := func(req protocol.CreateTaskRequest) protocol.Task {
		t.Helper()
		req.Agent, req.PermissionMode = protocol.AgentClaudeCode, protocol.PermissionAsk
		var task protocol.Task
		if code := r.do("POST", "/v1/tasks", req, &task); code != 200 {
			t.Fatalf("create: %d", code)
		}
		return r.wait(task.ID, protocol.TaskIdle)
	}
	code, file := uploadVia(t, r, "/v1/attachments", "note.txt", []byte(secret))
	if code != 200 {
		t.Fatalf("upload: %d", code)
	}
	kept := create(protocol.CreateTaskRequest{Workdir: workdir, Prompt: "留下的", ClientMsgID: "k1"})
	gone := create(protocol.CreateTaskRequest{Workdir: workdir, Prompt: secret, ClientMsgID: "g1", AttachmentIDs: []string{file.ID}})
	chat := create(protocol.CreateTaskRequest{Chat: true, Prompt: secret, ClientMsgID: "c1"})
	if err := os.WriteFile(filepath.Join(workdir, "work.txt"), []byte("项目里的文件"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pinned protocol.Task
	if code := r.do("PUT", "/v1/tasks/"+kept.ID+"/pinned", protocol.SetPinnedRequest{Pinned: true}, &pinned); code != 200 || pinned.PinnedAt == "" {
		t.Fatalf("pin: %d %+v", code, pinned)
	}
	if left := mentioning(t, r, secret[:19], gone.ID, chat.ID); len(left) == 0 {
		t.Fatal("nothing riftd keeps mentions the tasks before they are deleted, so finding nothing afterwards proves nothing")
	}

	stream, cancel := sse(t, r, "/v1/events")
	defer cancel()
	waitLine(t, stream, "event: synced")
	var resp protocol.DeleteTaskResponse
	if code := r.do("DELETE", "/v1/tasks/"+gone.ID, nil, &resp); code != 200 || resp != (protocol.DeleteTaskResponse{}) {
		t.Fatalf("delete: %d %+v", code, resp)
	}
	waitLine(t, stream, `data: {"id":"`+gone.ID+`"}`)
	if code := r.do("DELETE", "/v1/tasks/"+chat.ID, nil, &resp); code != 200 || resp.ChatFolder == nil || resp.ChatFolder.State != protocol.FolderDeleted {
		t.Fatalf("delete the chat: %d %+v", code, resp)
	}
	if _, err := os.Stat(chat.Workdir); !os.IsNotExist(err) {
		t.Errorf("the chat's folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "work.txt")); err != nil {
		t.Errorf("the project's file: %v", err)
	}

	check := func(when string) {
		t.Helper()
		var list []protocol.Task
		if code := r.do("GET", "/v1/tasks", nil, &list); code != 200 || len(list) != 1 || list[0].ID != kept.ID || list[0].PinnedAt != pinned.PinnedAt {
			t.Errorf("%s: %d tasks %+v, want only the pinned one", when, code, list)
		}
		for _, id := range []string{gone.ID, chat.ID} {
			if code := r.do("GET", "/v1/tasks/"+id+"/events", nil, nil); code != 404 {
				t.Errorf("%s: events of a deleted task: %d", when, code)
			}
		}
		got := streamFor(t, r, "/v1/events?since="+gone.ID+":1,"+kept.ID+":0", time.Second)
		snapshots, rest, synced := strings.Cut(got, "event: synced\ndata: {}\n\n")
		if !synced || strings.Count(snapshots, "event: task\n") != 1 || !strings.Contains(snapshots, kept.ID) || strings.Contains(snapshots, "event: event\n") {
			t.Errorf("%s: want one snapshot and then synced:\n%s", when, got)
		}
		if !strings.Contains(rest, "event: event\n") || strings.Contains(got, gone.ID) || strings.Contains(got, chat.ID) {
			t.Errorf("%s: want the history of the remaining task and no word of the others:\n%s", when, got)
		}
		if left := mentioning(t, r, secret[:19], "不想留下的话", gone.ID, chat.ID); len(left) != 0 {
			t.Errorf("%s: still mentioned in %v", when, left)
		}
	}
	check("right after")
	r.kill()
	r.start()
	check("after a restart")
}

// mentioning lists the files riftd keeps whose name or bytes contain one of the texts.
func mentioning(t *testing.T, r *riftd, texts ...string) []string {
	t.Helper()
	var found []string
	root := filepath.Join(r.home(), ".rift")
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		var b []byte
		if d.Type().IsRegular() {
			if b, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		for _, text := range texts {
			if strings.Contains(d.Name(), text) || bytes.Contains(b, []byte(text)) {
				found = append(found, strings.TrimPrefix(path, root)+": "+text)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}
