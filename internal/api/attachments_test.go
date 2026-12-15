package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func multipartUpload(t *testing.T, url, field, filename string, data []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestAttachmentUploadReadAndLimitsAPI(t *testing.T) {
	e := setup(t)

	// Upload > 1 MiB non-image file (proves upload route is independent of 1 MiB JSON decode limit).
	twoMB := bytes.Repeat([]byte("log\n"), 512*1024)
	resp, err := http.DefaultClient.Do(multipartUpload(t, e.srv.URL+"/v1/attachments", "file", "app.log", twoMB))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload 2MB = %d %s", resp.StatusCode, b)
	}
	var staged protocol.AttachmentRef
	if err := json.NewDecoder(resp.Body).Decode(&staged); err != nil {
		t.Fatal(err)
	}
	if staged.Kind != protocol.AttachmentFile || staged.Size != int64(len(twoMB)) {
		t.Fatalf("staged = %+v", staged)
	}

	// Image over 5 MiB returns 413.
	bigPNG := append(append([]byte(nil), png...), bytes.Repeat([]byte{0}, int(tasks.MaxImageBytes))...)
	resp2, err := http.DefaultClient.Do(multipartUpload(t, e.srv.URL+"/v1/attachments", "file", "huge.png", bigPNG))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("big png status = %d, want 413", resp2.StatusCode)
	}

	// JSON decode still caps at 1 MiB.
	hugeJSON := `{"prompt":"` + strings.Repeat("a", 1<<20+64) + `"}`
	if code := e.do(t, "POST", "/v1/tasks", hugeJSON, nil); code != http.StatusBadRequest {
		t.Fatalf("huge JSON = %d, want 400", code)
	}

	// Create task claiming staged attachment, then upload another via raw binary and read it back.
	var task protocol.Task
	if code := e.do(t, "POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		Prompt: "看日志", ClientMsgID: "api-att-1", AttachmentIDs: []string{staged.ID},
	}, &task); code != http.StatusOK {
		t.Fatalf("create = %d", code)
	}

	rawReq, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/tasks/"+task.ID+"/attachments", bytes.NewReader(png))
	rawReq.Header.Set("Content-Type", "image/png")
	rawReq.Header.Set("X-Filename", "pic.png")
	resp3, err := http.DefaultClient.Do(rawReq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp3.Body)
		t.Fatalf("raw upload = %d %s", resp3.StatusCode, b)
	}
	var imgRef protocol.AttachmentRef
	_ = json.NewDecoder(resp3.Body).Decode(&imgRef)

	getResp, err := http.Get(e.srv.URL + "/v1/tasks/" + task.ID + "/attachments/" + imgRef.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer getResp.Body.Close()
	gotBytes, _ := io.ReadAll(getResp.Body)
	if getResp.StatusCode != http.StatusOK || !bytes.Equal(gotBytes, png) {
		t.Fatalf("get = %d len=%d", getResp.StatusCode, len(gotBytes))
	}
	if getResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header: %v", getResp.Header)
	}
	if getResp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("content-type = %q", getResp.Header.Get("Content-Type"))
	}
}

func TestAttachmentShareIsolationAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ownerDir := filepath.Join(home, "owner")
	sharedDir := filepath.Join(home, "shared")
	_ = os.Mkdir(ownerDir, 0o700)
	_ = os.Mkdir(sharedDir, 0o700)
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wd.Add(ownerDir)
	m, err := tasks.New(context.Background(), tasks.Options{
		Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		Shared: func(uid string) ([]string, bool) { return []string{sharedDir}, uid == "u_alice" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })

	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m, Workdirs: wd, Remote: true})
	owner := auth.Principal{UserID: "u_owner", Owner: true}
	alice := auth.Principal{UserID: "u_alice", Name: "Alice", Workdirs: []string{sharedDir}}
	bob := auth.Principal{UserID: "u_bob", Name: "Bob", Workdirs: []string{sharedDir}}

	as := func(p auth.Principal, req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		return rec
	}

	// Owner creates a task with an attachment.
	rec := as(owner, multipartUpload(t, "/v1/attachments", "file", "o.txt", []byte("owner")))
	if rec.Code != 200 {
		t.Fatalf("owner upload = %d %s", rec.Code, rec.Body.String())
	}
	var oAtt protocol.AttachmentRef
	_ = json.Unmarshal(rec.Body.Bytes(), &oAtt)
	oTask, err := m.CreateAs(context.Background(), tasks.Creator{}, protocol.CreateTaskRequest{
		Workdir: ownerDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "o-1", AttachmentIDs: []string{oAtt.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Alice creates her own task with an attachment.
	rec = as(alice, multipartUpload(t, "/v1/attachments", "file", "a.txt", []byte("alice")))
	if rec.Code != 200 {
		t.Fatalf("alice upload = %d %s", rec.Code, rec.Body.String())
	}
	var aAtt protocol.AttachmentRef
	_ = json.Unmarshal(rec.Body.Bytes(), &aAtt)
	aTask, err := m.CreateAs(context.Background(), tasks.Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{
		Workdir: sharedDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "a-1", AttachmentIDs: []string{aAtt.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Alice reads her own attachment -> 200.
	if rec := as(alice, httptest.NewRequest("GET", "/v1/tasks/"+aTask.ID+"/attachments/"+aAtt.ID, nil)); rec.Code != 200 {
		t.Fatalf("alice own = %d", rec.Code)
	}
	// Alice reads owner's attachment -> 404 (cannot see owner's task).
	if rec := as(alice, httptest.NewRequest("GET", "/v1/tasks/"+oTask.ID+"/attachments/"+oAtt.ID, nil)); rec.Code != 404 {
		t.Fatalf("alice on owner = %d, want 404", rec.Code)
	}
	// Bob reads Alice's attachment -> 404.
	if rec := as(bob, httptest.NewRequest("GET", "/v1/tasks/"+aTask.ID+"/attachments/"+aAtt.ID, nil)); rec.Code != 404 {
		t.Fatalf("bob on alice = %d, want 404", rec.Code)
	}
	// Device owner tries to read or upload to Alice's task -> 403 (cannot read another user's task conversation).
	if rec := as(owner, httptest.NewRequest("GET", "/v1/tasks/"+aTask.ID+"/attachments/"+aAtt.ID, nil)); rec.Code != 403 {
		t.Fatalf("owner reading alice = %d, want 403", rec.Code)
	}
	if rec := as(owner, multipartUpload(t, "/v1/tasks/"+aTask.ID+"/attachments", "file", "x.txt", []byte("x"))); rec.Code != 403 {
		t.Fatalf("owner uploading to alice = %d, want 403", rec.Code)
	}

	// Images the agent returned in Alice's task follow the same rules (decision 0065).
	imgTask, err := m.CreateAs(context.Background(), tasks.Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{
		Workdir: sharedDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "a-2", Prompt: "[[image_result png]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	var resultImg protocol.AttachmentRef
	deadline := time.Now().Add(10 * time.Second)
	for resultImg.ID == "" {
		evs, err := m.Events(context.Background(), imgTask.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range evs {
			if ev.Type == protocol.EventToolResult && len(ev.Attachments) == 1 {
				resultImg = ev.Attachments[0]
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no tool result image in %+v", evs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	path := "/v1/tasks/" + imgTask.ID + "/attachments/" + resultImg.ID
	if rec := as(alice, httptest.NewRequest("GET", path, nil)); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("alice result image = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := as(bob, httptest.NewRequest("GET", path, nil)); rec.Code != 404 {
		t.Fatalf("bob result image = %d, want 404", rec.Code)
	}
	if rec := as(owner, httptest.NewRequest("GET", path, nil)); rec.Code != 403 {
		t.Fatalf("owner result image = %d, want 403", rec.Code)
	}
}
