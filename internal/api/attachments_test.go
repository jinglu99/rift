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
	"testing/iotest"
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

func uploadRig(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	return Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m, Workdirs: wd}), st
}

type formField struct{ name, filename, body string }

// form builds a multipart body with the given fields in order; a field with a filename is a file.
func form(t *testing.T, fields ...formField) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		var w io.Writer
		var err error
		if f.filename == "" {
			w, err = mw.CreateFormField(f.name)
		} else {
			w, err = mw.CreateFormFile(f.name, f.filename)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return mw.FormDataContentType(), buf.Bytes()
}

// An upload that cannot be read is refused with the reason, and nothing is kept from it.
func TestAttachmentUploadRefusesWhatItCannotRead(t *testing.T) {
	h, st := uploadRig(t)
	post := func(ct string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/attachments", bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(req))
		return rec
	}
	file := formField{"file", "a.txt", "hello"}
	_, noteFirst := form(t, formField{"note", "", "first"}, file)
	ctHuge, hugeFirst := form(t, formField{"note", "", strings.Repeat("n", int(tasks.MaxFileBytes)+(1<<20)+16)}, file)
	ctNoFile, noFile := form(t, formField{"note", "", "just a field"})
	ctWhole, whole := form(t, file)
	for _, tc := range []struct {
		name string
		ct   string
		body []byte
		want int
		msg  string
	}{
		{"no boundary", "multipart/form-data", noteFirst, 400, "上传格式不对"},
		{"not a form", "multipart/form-data; boundary=x", []byte("hello"), 400, "缺少上传文件"},
		{"only other fields", ctNoFile, noFile, 400, "缺少上传文件"},
		{"a part whose header is broken", "multipart/form-data; boundary=b", []byte("--b\r\nnot a header\r\n\r\nbody\r\n--b--\r\n"), 400, "上传内容无法读取"},
		{"cut off before the end", ctWhole, whole[:len(whole)-12], 400, "上传没有传完"},
		{"too much before the file", ctHuge, hugeFirst, 413, "文件不能超过 20 MB"},
	} {
		rec := post(tc.ct, tc.body)
		var got protocol.ErrorResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != tc.want || tc.msg != "" && !strings.Contains(got.Error, tc.msg) {
			t.Errorf("%s = %d %s, want %d %q", tc.name, rec.Code, rec.Body.String(), tc.want, tc.msg)
		}
	}
	// A raw upload whose connection drops halfway is refused the same way.
	req := httptest.NewRequest("POST", "/v1/attachments", io.MultiReader(strings.NewReader("drop"), iotest.ErrReader(io.ErrUnexpectedEOF)))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Filename", "note.txt")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(req))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "上传没有传完") {
		t.Errorf("raw upload cut off = %d %s", rec.Code, rec.Body.String())
	}
	if kept, err := st.ExpiredStagingAttachments(context.Background(), time.Now().Add(24*time.Hour)); err != nil || len(kept) != 0 {
		t.Fatalf("refused uploads left %+v (%v)", kept, err)
	}
	if left, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), "attachments", "_staging", "*", "*")); len(left) != 0 {
		t.Fatalf("refused uploads left files %v", left)
	}
	if rec := post(ctWhole, whole); rec.Code != 200 {
		t.Fatalf("a well-formed upload = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRawUploadIsNamedByContentDisposition(t *testing.T) {
	e := setup(t)
	for _, tc := range []struct{ disposition, old, want string }{
		{"attachment; filename*=UTF-8''%E6%8A%A5%E9%94%99%20%E6%97%A5%E5%BF%97%231.txt", "", "报错 日志#1.txt"},
		{"attachment; filename*=UTF-8''%E6%96%B0.txt", "old.txt", "新.txt"},
		{"attachment; filename*=UTF-8''..%2F..%2Fetc%2Fpasswd", "", "passwd"},
		{"broken; filename*", "old.txt", "old.txt"},
		{"", "old.txt", "old.txt"},
	} {
		req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/attachments", strings.NewReader("x"))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Content-Disposition", tc.disposition)
		req.Header.Set("X-Filename", tc.old)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var got protocol.AttachmentRef
		_ = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || got.Name != tc.want {
			t.Errorf("%q, %q = %d %q, want %q", tc.disposition, tc.old, resp.StatusCode, got.Name, tc.want)
		}
	}
}

func TestAttachmentReadReportsWhatIsMissing(t *testing.T) {
	e := setup(t)
	task := e.create(t, "hi", "c-missing")
	var got protocol.ErrorResponse
	if code := e.do(t, "GET", "/v1/tasks/"+task.ID+"/attachments/a_nope", nil, &got); code != http.StatusNotFound || got.Error != tasks.ErrAttachmentNotFound.Error() {
		t.Fatalf("read a missing attachment = %d %s, want 404 %q", code, got.Error, tasks.ErrAttachmentNotFound.Error())
	}
}
