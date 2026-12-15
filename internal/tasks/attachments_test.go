package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestSanitizeFilename(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"shot.png", "shot.png"},
		{"../../etc/passwd", "passwd"},
		{`C:\Users\me\secret.txt`, "secret.txt"},
		{"..hidden..file.log", "hidden_file.log"},
		{"a:b*c?d.txt", "a_b_c_d.txt"},
		{"   ", "attachment"},
		{"..", "attachment"},
		{"/", "attachment"},
		{"dir/", "dir"},
		{"a\x00b\u001fc\u007fd\t.txt", "abcd.txt"},
		{"name \x00", "name"},
		{"report .txt", "report .txt"},
		{strings.Repeat("a", 116) + ".png", strings.Repeat("a", 116) + ".png"},
		{strings.Repeat("a", 150) + ".png", strings.Repeat("a", 116) + ".png"},
		// Length is counted in characters, so a Chinese name keeps as many as a Latin one.
		{strings.Repeat("中", 150) + ".png", strings.Repeat("中", 116) + ".png"},
		// An unusably long extension is dropped rather than kept at the cost of the name.
		{strings.Repeat("a", 100) + "." + strings.Repeat("b", 20), strings.Repeat("a", 100) + "." + strings.Repeat("b", 19)},
		{strings.Repeat("a", 150) + "." + strings.Repeat("图", 3), strings.Repeat("a", 116) + "." + strings.Repeat("图", 3)},
	}
	for _, tc := range cases {
		if got := sanitizeFilename(tc.in); got != tc.want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAttachmentStagingClaimAndRead(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	imgRef, err := e.m.UploadStaging(ctx, Creator{}, "../dir/shot.png", "image/png", bytes.NewReader(testPNG))
	if err != nil {
		t.Fatal(err)
	}
	if imgRef.Name != "shot.png" || imgRef.Kind != protocol.AttachmentImage || imgRef.MIME != "image/png" || imgRef.Size != int64(len(testPNG)) {
		t.Fatalf("unexpected ref: %+v", imgRef)
	}

	// Staging file lives in _staging/owner and must not pollute the project workdir.
	if ents, _ := os.ReadDir(e.workdir); len(ents) != 0 {
		t.Fatalf("workdir polluted: %v", ents)
	}

	// Attachment-only task creation succeeds and generates a fallback title.
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir:        e.workdir,
		Agent:          protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto,
		Prompt:         "",
		ClientMsgID:    "att-create-1",
		AttachmentIDs:  []string{imgRef.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Title != "图片：shot.png" {
		t.Fatalf("title = %q, want 图片：shot.png", task.Title)
	}
	e.wait(t, task.ID, protocol.TaskIdle)

	// Staging directory should no longer hold the moved file.
	if ents, _ := os.ReadDir(filepath.Join(e.opt.DataDir, "attachments", "_staging", "owner")); len(ents) != 0 {
		t.Fatalf("staging not emptied: %v", ents)
	}
	// Task directory should have 0700 permissions and hold the file.
	info, err := os.Stat(filepath.Join(e.opt.DataDir, "attachments", task.ID))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("task dir mode = %v (%v)", info, err)
	}
	// OpenAttachment returns original bytes.
	gotRef, rc, err := e.m.OpenAttachment(ctx, task.ID, imgRef.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	gotBytes, _ := io.ReadAll(rc)
	if !bytes.Equal(gotBytes, testPNG) || gotRef.ID != imgRef.ID {
		t.Fatalf("read back mismatch: %d bytes", len(gotBytes))
	}

	// Event log carries lightweight metadata and fakeclaude confirmed receiving the image block.
	evs, _ := e.m.Events(ctx, task.ID, 0, 0)
	var sawUser, sawReply bool
	for _, ev := range evs {
		if ev.Type == protocol.EventUserMessage && len(ev.Attachments) == 1 && ev.Attachments[0].ID == imgRef.ID {
			sawUser = true
		}
		if ev.Type == protocol.EventAssistantText && strings.Contains(ev.Text, fmt.Sprintf("[image:image/png:%dB]", len(testPNG))) {
			sawReply = true
		}
	}
	if !sawUser || !sawReply {
		t.Fatalf("sawUser=%v sawReply=%v events=%+v", sawUser, sawReply, evs)
	}
}

func TestAttachmentLimitsAndValidation(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	// Empty file rejected.
	var ue *UserError
	if _, err := e.m.UploadStaging(ctx, Creator{}, "empty.txt", "text/plain", bytes.NewReader(nil)); !errors.As(err, &ue) {
		t.Fatalf("empty = %v, want UserError", err)
	}

	// Image over 5 MiB rejected with TooLargeError.
	bigPNG := append(append([]byte(nil), testPNG...), bytes.Repeat([]byte{0}, int(MaxImageBytes))...)
	var te *TooLargeError
	if _, err := e.m.UploadStaging(ctx, Creator{}, "big.png", "image/png", bytes.NewReader(bigPNG)); !errors.As(err, &te) {
		t.Fatalf("big png = %v, want TooLargeError", err)
	}

	// Non-image over 5 MiB (e.g. 6 MiB log) succeeds, while > 20 MiB fails.
	sixMB := bytes.Repeat([]byte("a"), 6<<20)
	ref, err := e.m.UploadStaging(ctx, Creator{}, "mid.log", "text/plain", bytes.NewReader(sixMB))
	if err != nil || ref.Kind != protocol.AttachmentFile || ref.Size != 6<<20 {
		t.Fatalf("6MB log = %+v (%v)", ref, err)
	}
	over20 := io.LimitReader(zeroReader{}, MaxFileBytes+1)
	if _, err := e.m.UploadStaging(ctx, Creator{}, "huge.bin", "application/octet-stream", over20); !errors.As(err, &te) {
		t.Fatalf(">20MB = %v, want TooLargeError", err)
	}

	// More than 5 attachments per message rejected.
	var ids []string
	for i := range MaxMessageAttachments + 1 {
		r, err := e.m.UploadStaging(ctx, Creator{}, fmt.Sprintf("f%d.txt", i), "text/plain", strings.NewReader("hi"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	if _, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "too-many", AttachmentIDs: ids,
	}); !errors.As(err, &ue) {
		t.Fatalf(">5 attachments = %v, want UserError", err)
	}

	// Duplicate attachment id rejected.
	if _, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "dup-att", AttachmentIDs: []string{ids[0], ids[0]},
	}); !errors.As(err, &ue) {
		t.Fatalf("duplicate id = %v, want UserError", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestAttachmentStagingOwnershipAndTTL(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sharedDir := filepath.Join(filepath.Dir(e.workdir), "shared")
	if err := os.Mkdir(sharedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.opt.Shared = func(uid string) ([]string, bool) {
		if uid == "u_alice" || uid == "u_bob" {
			return []string{sharedDir}, true
		}
		return nil, false
	}
	e.m.Close()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	e.opt.StagingTTL = 30 * time.Minute
	e.m = e.newManager(t)
	e.m.now = func() time.Time { return now }

	alice := Creator{UserID: "u_alice", Name: "Alice"}
	bob := Creator{UserID: "u_bob", Name: "Bob"}

	ownerAtt, err := e.m.UploadStaging(ctx, Creator{}, "owner.txt", "text/plain", strings.NewReader("mine"))
	if err != nil {
		t.Fatal(err)
	}
	aliceAtt, err := e.m.UploadStaging(ctx, alice, "alice.txt", "text/plain", strings.NewReader("alice"))
	if err != nil {
		t.Fatal(err)
	}

	// Bob cannot claim Alice's or owner's staged attachment.
	var ue *UserError
	for _, steal := range []string{ownerAtt.ID, aliceAtt.ID} {
		if _, err := e.m.CreateAs(ctx, bob, protocol.CreateTaskRequest{
			Workdir: sharedDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
			ClientMsgID: "steal-" + steal, AttachmentIDs: []string{steal},
		}); !errors.As(err, &ue) {
			t.Fatalf("stealing %s = %v, want UserError", steal, err)
		}
	}

	// Advance past TTL: CleanStaging removes expired files and Create rejects them.
	now = now.Add(31 * time.Minute)
	if _, err := e.m.CreateAs(ctx, alice, protocol.CreateTaskRequest{
		Workdir: sharedDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		ClientMsgID: "expired-alice", AttachmentIDs: []string{aliceAtt.ID},
	}); !errors.As(err, &ue) {
		t.Fatalf("expired claim = %v, want UserError", err)
	}
	removed, err := e.m.CleanStaging(ctx)
	if err != nil || removed != 2 {
		t.Fatalf("CleanStaging = %d (%v), want 2", removed, err)
	}
	if _, err := e.st.Attachment(ctx, aliceAtt.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected deleted record, got %v", err)
	}
}

func TestAttachmentPolicyReadOnlyExceptionAndIsolation(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sharedDir := filepath.Join(filepath.Dir(e.workdir), "shared")
	if err := os.Mkdir(sharedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Put a sensitive file in DataDir simulating account.json.
	accountFile := filepath.Join(e.opt.DataDir, "account.json")
	if err := os.WriteFile(accountFile, []byte(`{"secret":"nope"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.opt.Shared = func(uid string) ([]string, bool) {
		return []string{sharedDir}, uid == "u_alice"
	}
	e.m.Close()
	e.m = e.newManager(t)

	alice := Creator{UserID: "u_alice", Name: "Alice"}
	t1, err := e.m.CreateAs(ctx, alice, protocol.CreateTaskRequest{
		Workdir: sharedDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		Prompt: "你好", ClientMsgID: "p-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, t1.ID, protocol.TaskIdle)

	t2 := e.create(t, protocol.PermissionAuto, "主人的任务")
	e.wait(t, t2.ID, protocol.TaskIdle)

	// Upload a log file to Alice's task and another to owner's task.
	log1, err := e.m.UploadTaskAttachment(ctx, t1.ID, alice, "trace.log", "text/plain", strings.NewReader("line1"))
	if err != nil {
		t.Fatal(err)
	}
	log2, err := e.m.UploadTaskAttachment(ctx, t2.ID, Creator{}, "owner.log", "text/plain", strings.NewReader("secret"))
	if err != nil {
		t.Fatal(err)
	}

	// Read on own attachment succeeds automatically (even for shared user).
	if _, err := e.m.Send(ctx, t1.ID, protocol.SendMessageRequest{
		Text: "[[read_attachment]]", ClientMsgID: "p-read", AttachmentIDs: []string{log1.ID},
	}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, t1.ID, protocol.TaskIdle)
	evs, _ := e.m.Events(ctx, t1.ID, 0, 0)
	var readAllowed bool
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionResolved && ev.Decision == protocol.DecisionAllow && ev.Reason == protocol.ResolvedByPolicy {
			readAllowed = true
		}
	}
	if !readAllowed {
		t.Fatalf("expected Read on own attachment to auto-allow; events=%+v", evs)
	}

	// Write on own attachment is denied!
	if _, err := e.m.Send(ctx, t1.ID, protocol.SendMessageRequest{
		Text: "[[write_attachment]]", ClientMsgID: "p-write", AttachmentIDs: []string{log1.ID},
	}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, t1.ID, protocol.TaskIdle)
	evs, _ = e.m.Events(ctx, t1.ID, 0, 0)
	var writeDenied bool
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionResolved && ev.Decision == protocol.DecisionDeny && strings.Contains(ev.Text, "白名单") {
			writeDenied = true
		}
	}
	if !writeDenied {
		t.Fatalf("expected Write on attachment to be denied; events=%+v", evs)
	}

	// Direct helper checks: cross-task, account.json, and symlink escape must all be denied.
	rec2, _ := e.st.Attachment(ctx, log2.ID)
	otherPath := filepath.Join(e.opt.DataDir, "attachments", t2.ID, rec2.DiskName)
	escapeLink := filepath.Join(e.opt.DataDir, "attachments", t1.ID, "escape.txt")
	if err := os.Symlink(accountFile, escapeLink); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"other task":  otherPath,
		"account":     accountFile,
		"symlink out": escapeLink,
		"dir itself":  filepath.Join(e.opt.DataDir, "attachments", t1.ID),
	} {
		if e.m.allowedTaskAttachment(t1.ID, bad, sharedDir) {
			t.Errorf("allowedTaskAttachment(%s) = true, want false", name)
		}
	}

	// Shared user cannot attach t2's attachment to t1.
	var ue *UserError
	if _, err := e.m.Send(ctx, t1.ID, protocol.SendMessageRequest{
		Text: "hi", ClientMsgID: "cross-att", AttachmentIDs: []string{log2.ID},
	}); !errors.As(err, &ue) {
		t.Fatalf("cross-task attachment = %v, want UserError", err)
	}
}

func TestAttachmentInitScriptRestoreAndQueueWithdrawAndPurge(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	// Configure a failing init script first.
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{
		Path: e.workdir, Name: "proj", InitScript: "exit 1",
	}); err != nil {
		t.Fatal(err)
	}
	staged, err := e.m.UploadStaging(ctx, Creator{}, "first.png", "image/png", bytes.NewReader(testPNG))
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		Prompt: "", ClientMsgID: "init-att-1", AttachmentIDs: []string{staged.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskError)

	// Queue an attachment-only message while init is pending, edit it, and withdraw another.
	qAtt1, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "keep.txt", "text/plain", strings.NewReader("keep"))
	if err != nil {
		t.Fatal(err)
	}
	qAtt2, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "drop.txt", "text/plain", strings.NewReader("drop"))
	if err != nil {
		t.Fatal(err)
	}
	r1, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{
		Text: "", ClientMsgID: "q-att-1", Mode: protocol.SendQueue, AttachmentIDs: []string{qAtt1.ID},
	})
	if err != nil || r1.Queued == nil || len(r1.Queued.Attachments) != 1 {
		t.Fatalf("enqueue 1 = %+v (%v)", r1, err)
	}
	r2, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{
		Text: "撤回我", ClientMsgID: "q-att-2", Mode: protocol.SendQueue, AttachmentIDs: []string{qAtt2.ID},
	})
	if err != nil || r2.Queued == nil {
		t.Fatalf("enqueue 2 = %+v (%v)", r2, err)
	}
	if err := e.m.WithdrawQueued(ctx, task.ID, r2.Queued.ID); err != nil {
		t.Fatal(err)
	}
	// Withdrawing unreferenced queued attachment deletes its record and disk file.
	if _, err := e.st.Attachment(ctx, qAtt2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("withdrawn attachment still in store: %v", err)
	}

	// Simulate riftd restart, fix init script, retry -> both firstAttachments and queued attachment are delivered!
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{
		Path: e.workdir, Name: "proj", InitScript: "echo ok",
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		evs, _ := e.m.Events(ctx, task.ID, 0, 0)
		var userMsgs int
		var sawFirst, sawQueued bool
		for _, ev := range evs {
			if ev.Type == protocol.EventUserMessage {
				userMsgs++
				for _, a := range ev.Attachments {
					if a.ID == staged.ID {
						sawFirst = true
					}
					if a.ID == qAtt1.ID {
						sawQueued = true
					}
				}
			}
		}
		cur, _ := e.m.Task(ctx, task.ID)
		if userMsgs >= 2 && sawFirst && sawQueued && cur.Status == protocol.TaskIdle {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for restored init+queue delivery: userMsgs=%d sawFirst=%v sawQueued=%v status=%s", userMsgs, sawFirst, sawQueued, cur.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Purge removes the entire attachments directory and DB rows.
	if err := e.m.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.opt.DataDir, "attachments")); !os.IsNotExist(err) {
		t.Fatalf("attachments dir still present after Purge: %v", err)
	}
	if _, err := e.st.Attachment(ctx, staged.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("attachment row still present after Purge: %v", err)
	}
}

func TestToolResultImagesStoredAsAttachments(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// 7 valid PNGs plus an SVG, an oversized PNG and broken base64: only the first 5 PNGs are kept.
	task := e.create(t, protocol.PermissionAuto, "[[image_result png,svg,big,bad,png,png,png,png,png,png]]")
	e.wait(t, task.ID, protocol.TaskIdle)

	results := find(e.events(t, task.ID), protocol.EventToolResult)
	if len(results) != 1 {
		t.Fatalf("tool results: %+v", results)
	}
	res := results[0]
	if res.Text != "截图" || res.Images != nil {
		t.Fatalf("result text %q images %d", res.Text, len(res.Images))
	}
	if len(res.Attachments) != MaxMessageAttachments {
		t.Fatalf("attachments = %+v", res.Attachments)
	}
	for i, a := range res.Attachments {
		if a.Kind != protocol.AttachmentImage || a.MIME != "image/png" || a.Name != fmt.Sprintf("image-%d.png", i+1) {
			t.Fatalf("attachment %d: %+v", i, a)
		}
		_, rc, err := e.m.OpenAttachment(ctx, task.ID, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		if len(b) != int(a.Size) || !bytes.HasPrefix(b, []byte("\x89PNG")) {
			t.Fatalf("attachment %d bytes: %d", i, len(b))
		}
	}
	// Another task cannot open these images.
	other := e.create(t, protocol.PermissionAuto, "hi")
	if _, _, err := e.m.OpenAttachment(ctx, other.ID, res.Attachments[0].ID); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("cross-task open: %v", err)
	}
	if ents, _ := os.ReadDir(e.workdir); len(ents) != 0 {
		t.Fatalf("workdir polluted: %v", ents)
	}
}

func TestToolResultWithoutValidImagesHasNoAttachments(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAuto, "[[image_result svg,bad]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	results := find(e.events(t, task.ID), protocol.EventToolResult)
	if len(results) != 1 || len(results[0].Attachments) != 0 || results[0].Text != "截图" {
		t.Fatalf("tool results: %+v", results)
	}
	if _, err := os.Stat(filepath.Join(e.opt.DataDir, "attachments", task.ID)); !os.IsNotExist(err) {
		t.Fatalf("attachment dir created: %v", err)
	}
}

func TestDetectAttachment(t *testing.T) {
	text := []byte("just some words")
	pdf := []byte("%PDF-1.4 not a real document")
	for _, tc := range []struct {
		name, hint, wantMIME string
		head                 []byte
		wantKind             protocol.AttachmentKind
	}{
		{"photo.bin", "", "image/png", testPNG, protocol.AttachmentImage},
		{"diagram.svg", "", "image/svg+xml", text, protocol.AttachmentImage},
		{"shot.dat", "image/heic", "image/heic", text, protocol.AttachmentImage},
		{"notes.pdf", "", "application/pdf", text, protocol.AttachmentFile},
		{"data.zzz", "application/x-thing", "application/x-thing", text, protocol.AttachmentFile},
		// An unknown type falls back to what the bytes look like, then to octet-stream.
		{"report.zzz", "application/octet-stream", "application/pdf", pdf, protocol.AttachmentFile},
		{"report.zzz", "", "application/pdf", pdf, protocol.AttachmentFile},
		{"blob", "", "text/plain", text, protocol.AttachmentFile},
		// Bytes that look like nothing known are stored as they are, as an unknown type.
		{"blob.bin", "", "application/octet-stream", []byte{0x00, 0x01, 0x02, 0xfe, 0xff}, protocol.AttachmentFile},
		// Rift's own answer wins over the system table, which calls this a video stream.
		{"types.ts", "", "text/typescript", text, protocol.AttachmentFile},
	} {
		mime, kind := detectAttachment(tc.name, tc.hint, tc.head)
		if mime != tc.wantMIME || kind != tc.wantKind {
			t.Errorf("detectAttachment(%q, %q) = (%q, %s), want (%q, %s)", tc.name, tc.hint, mime, kind, tc.wantMIME, tc.wantKind)
		}
	}
	// Extensions Rift does not list itself come from the operating system's MIME table, and what that
	// table knows differs between systems, so only check when it answers.
	if m := cleanMIME(mime.TypeByExtension(".epub")); m != "" {
		if got, _ := detectAttachment("book.epub", "", text); got != m {
			t.Errorf("detectAttachment(book.epub) = %q, want the system's %q", got, m)
		}
	}
}

func (e *env) stagedFile(t *testing.T, rec store.AttachmentRecord) string {
	t.Helper()
	return filepath.Join(e.opt.DataDir, "attachments", "_staging", rec.OwnerKey, rec.DiskName)
}

func (e *env) taskFile(t *testing.T, rec store.AttachmentRecord) string {
	t.Helper()
	return filepath.Join(e.opt.DataDir, "attachments", rec.TaskID, rec.DiskName)
}

func TestStagingClaimRollsBack(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		r, err := e.m.UploadStaging(ctx, Creator{}, name, "text/plain", strings.NewReader(name))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	exists := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.Mode().IsRegular()
	}
	mine := filepath.Join(e.opt.DataDir, "attachments", "t_mine")

	// Another task claims the first attachment between this request's check and its claim.
	recs, err := e.m.checkStagingAttachments(ctx, Creator{}, ids[:2])
	if err != nil || len(recs) != 2 {
		t.Fatalf("check: %v %d", err, len(recs))
	}
	if err := e.st.AssignAttachments(ctx, ids[:1], "t_other"); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	if _, err := e.m.claimStagingAttachments(ctx, recs, "t_mine"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "已被其他任务使用") {
		t.Fatalf("claim = %v", err)
	}
	for _, rec := range recs {
		if !exists(e.stagedFile(t, rec)) {
			t.Fatalf("%s was not put back into staging", rec.Name)
		}
	}
	if _, err := os.Stat(mine); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("task folder left behind: %v", err)
	}

	// A file that disappeared from staging stops the claim; the one moved before it goes back.
	recs, err = e.m.checkStagingAttachments(ctx, Creator{}, ids[1:])
	if err != nil || len(recs) != 2 {
		t.Fatalf("check: %v %d", err, len(recs))
	}
	if err := os.Remove(e.stagedFile(t, recs[1])); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.claimStagingAttachments(ctx, recs, "t_mine"); err == nil || errors.As(err, &ue) {
		t.Fatalf("claim with a missing file = %v, want an internal error", err)
	}
	if !exists(e.stagedFile(t, recs[0])) {
		t.Fatal("the attachment moved before the failure was not put back")
	}
	if _, err := os.Stat(mine); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("task folder left behind: %v", err)
	}
}

func TestAttachmentFilesGoneFromDisk(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	staged, err := e.m.UploadStaging(ctx, Creator{}, "staged.txt", "text/plain", strings.NewReader("staged"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.st.Attachment(ctx, staged.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(e.stagedFile(t, rec)); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	_, err = e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "gone", AttachmentIDs: []string{staged.ID}})
	if !errors.As(err, &ue) || !strings.Contains(ue.Msg, "附件文件已丢失") {
		t.Fatalf("create with a missing staged file = %v", err)
	}
	if tasks, _ := e.m.Tasks(ctx); len(tasks) != 0 {
		t.Fatalf("created %d tasks", len(tasks))
	}

	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	sent, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "sent.txt", "text/plain", strings.NewReader("sent"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err = e.st.Attachment(ctx, sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(e.taskFile(t, rec)); err != nil {
		t.Fatal(err)
	}
	_, err = e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "look", ClientMsgID: "m-gone", AttachmentIDs: []string{sent.ID}})
	if !errors.As(err, &ue) || !strings.Contains(ue.Msg, "附件文件已丢失") {
		t.Fatalf("send with a missing file = %v", err)
	}
	if n := len(find(e.events(t, task.ID), protocol.EventUserMessage)); n != 1 {
		t.Fatalf("%d user messages, want the first one only", n)
	}
}

func TestOpenAttachmentRefusesWhatIsNotTheUpload(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	a, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "notes.txt", "text/plain", strings.NewReader("mine"))
	if err != nil {
		t.Fatal(err)
	}
	ref, rc, err := e.m.OpenAttachment(ctx, task.ID, a.ID)
	if err != nil || ref.ID != a.ID {
		t.Fatalf("open: %+v %v", ref, err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "mine" {
		t.Fatalf("read %q", body)
	}

	rec, err := e.st.Attachment(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	file := e.taskFile(t, rec)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("not for the task"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The upload's name now points at a file somewhere else: reading it must not follow the link.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, file); err != nil {
		t.Fatal(err)
	}
	if _, rc, err := e.m.OpenAttachment(ctx, task.ID, a.ID); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("open through a swapped link = %v", err)
	}
	// A folder wearing the upload's name opens like a file but has nothing to read.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, rc, err := e.m.OpenAttachment(ctx, task.ID, a.ID); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("open a folder in place of the upload = %v", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, rc, err := e.m.OpenAttachment(ctx, task.ID, a.ID); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("open a deleted upload = %v", err)
	}
	for _, id := range []string{".hidden", "..", "a_/x"} {
		if _, rc, err := e.m.OpenAttachment(ctx, task.ID, id); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
			t.Fatalf("open %q = %v", id, err)
		}
	}
	if _, rc, err := e.m.OpenAttachment(ctx, ".hidden", a.ID); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("open in a task called .hidden = %v", err)
	}
}

func TestAgentMayReadOnlyItsOwnAttachments(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	a, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "notes.txt", "text/plain", strings.NewReader("mine"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.st.Attachment(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	file := e.taskFile(t, rec)
	dir := filepath.Dir(file)
	rel, err := filepath.Rel(e.workdir, file)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "nested.txt"), []byte("nested"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(e.workdir, "a.go")
	if err := os.WriteFile(outside, []byte("package a"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, task, p, base string
		want                bool
	}{
		{"absolute path", task.ID, file, e.workdir, true},
		{"relative to the project", task.ID, rel, e.workdir, true},
		{"relative to the attachments folder", task.ID, rec.DiskName, dir, true},
		{"relative but missing", task.ID, "missing.txt", dir, false},
		{"the folder itself", task.ID, "", dir, false},
		{"the folder by path", task.ID, dir, e.workdir, false},
		{"a file in a subfolder", task.ID, filepath.Join(sub, "nested.txt"), e.workdir, false},
		{"a project file", task.ID, outside, e.workdir, false},
		{"another task's attachment", "t_other", file, e.workdir, false},
		{"no task", "", file, e.workdir, false},
	} {
		if got := e.m.allowedTaskAttachment(tc.task, tc.p, tc.base); got != tc.want {
			t.Errorf("%s: allowedTaskAttachment = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCleanStagingSweepsAbandonedUploads(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	now := time.Now()
	e.m.now = func() time.Time { return now }
	staging := filepath.Join(e.opt.DataDir, "attachments", "_staging", "owner")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]time.Time{
		".tmp-abandoned": now.Add(-3 * time.Hour),
		".tmp-uploading": now.Add(-time.Minute),
		"a_1-kept.txt":   now.Add(-3 * time.Hour),
	}
	for name, at := range files {
		p := filepath.Join(staging, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	// A folder that is not an owner's, and a stray file next to the owners, are left alone even
	// when they look old or half-written.
	stray := filepath.Join(e.opt.DataDir, "attachments", "_staging")
	for name := range map[string]bool{".stray/.tmp-old": true, "stray.txt": true} {
		if err := os.MkdirAll(filepath.Join(stray, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(stray, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-3*time.Hour), now.Add(-3*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.m.CleanStaging(ctx); err != nil {
		t.Fatal(err)
	}
	for name := range files {
		_, err := os.Stat(filepath.Join(staging, name))
		if gone := errors.Is(err, os.ErrNotExist); gone != (name == ".tmp-abandoned") {
			t.Errorf("%s: gone = %v", name, gone)
		}
	}
	for name := range map[string]bool{".stray/.tmp-old": true, "stray.txt": true} {
		if _, err := os.Stat(filepath.Join(stray, name)); err != nil {
			t.Errorf("%s removed: %v", name, err)
		}
	}
}

func TestWithdrawingKeepsAttachmentsStillInUse(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	upload := func(name, body string) protocol.AttachmentRef {
		t.Helper()
		ref, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, name, "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	kept, dropped := upload("kept.txt", "kept"), upload("dropped.txt", "dropped")
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "first", ClientMsgID: "m1", AttachmentIDs: []string{kept.ID}}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	cases := []struct {
		name string
		qid  string
		ref  protocol.AttachmentRef
		keep bool
	}{{"still quoted by a message", "q_kept", kept, true}, {"only ever queued", "q_dropped", dropped, false}}
	paths := map[string]string{}
	for _, c := range cases {
		if _, err := e.st.Enqueue(ctx, task.ID, c.qid, "queued", c.ref); err != nil {
			t.Fatal(err)
		}
		rec, err := e.st.Attachment(ctx, c.ref.ID)
		if err != nil {
			t.Fatal(err)
		}
		paths[c.qid] = e.taskFile(t, rec)
		if _, err := os.Stat(paths[c.qid]); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range cases {
		if err := e.m.WithdrawQueued(ctx, task.ID, c.qid); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range cases {
		_, recErr := e.st.Attachment(ctx, c.ref.ID)
		_, fileErr := os.Stat(paths[c.qid])
		if got := recErr == nil; got != c.keep {
			t.Errorf("%s: record kept = %v", c.name, got)
		}
		if got := !errors.Is(fileErr, os.ErrNotExist); got != c.keep {
			t.Errorf("%s: file kept = %v", c.name, got)
		}
	}
}

func TestAttachmentBelongsToOneTask(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	first := e.create(t, protocol.PermissionAsk, "hi")
	second := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, first.ID, protocol.TaskIdle)
	e.wait(t, second.ID, protocol.TaskIdle)
	ref, err := e.m.UploadTaskAttachment(ctx, first.ID, Creator{}, "notes.txt", "text/plain", strings.NewReader("first task's notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, task, att string
	}{{"another task's attachment", second.ID, ref.ID}, {"no such attachment", first.ID, "a_missing"}} {
		_, err := e.m.Send(ctx, tc.task, protocol.SendMessageRequest{Text: "look", ClientMsgID: "m-" + tc.att, AttachmentIDs: []string{tc.att}})
		var ue *UserError
		if !errors.As(err, &ue) || ue.Msg != "附件不存在或不属于这个任务" {
			t.Errorf("%s: send = %v", tc.name, err)
		}
	}
	if n := len(find(e.events(t, second.ID), protocol.EventUserMessage)); n != 1 {
		t.Fatalf("%d user messages in the second task, want only its own prompt", n)
	}
}

// A failing database is not the same as a missing upload: the user must not be told to upload again.
func TestAttachmentDatabaseErrorsAreNotHidden(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if err := e.st.Close(); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	if _, err := e.m.checkStagingAttachments(ctx, Creator{}, []string{"a_x"}); err == nil || errors.As(err, &ue) {
		t.Fatalf("check staging = %v, want the database error", err)
	}
	if _, err := e.m.resolveTaskAttachments(ctx, "t_x", []string{"a_x"}); err == nil || errors.As(err, &ue) {
		t.Fatalf("resolve = %v, want the database error", err)
	}
	if _, rc, err := e.m.OpenAttachment(ctx, "t_x", "a_x"); err == nil || errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("open = %v, want the database error", err)
	}
}

func TestToolResultImageFailureDoesNotStopTheTask(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAll, "hi")
	// A file where the attachments folder belongs: nothing can be stored.
	if err := os.WriteFile(filepath.Join(e.opt.DataDir, "attachments"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	tk, err := e.m.get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refs := e.m.saveResultImages(context.Background(), tk, []protocol.InlineImage{{MIME: "image/png", Data: testPNG}}); len(refs) != 0 {
		t.Fatalf("stored %+v", refs)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestOwnerDirKeyKeepsEachUserStagingApart(t *testing.T) {
	for in, want := range map[string]string{
		"":          "owner",
		"u_amy-1":   "u_u_amy-1",
		"../escape": "u__2e_2e_2fescape",
		"a/b":       "u_a_2fb",
		"用户 1":      "u__7528_6237_201",
	} {
		if got := ownerDirKey(Creator{UserID: in}); got != want {
			t.Errorf("ownerDirKey(%q) = %q, want %q", in, got, want)
		}
	}
	// So an id with path separators in it cannot get its uploads out of the staging folder.
	e := setup(t)
	ctx := context.Background()
	by := Creator{UserID: "../../escape"}
	ref, err := e.m.UploadStaging(ctx, by, "x.txt", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.st.Attachment(ctx, ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	staging := realPath(t, filepath.Join(e.opt.DataDir, "attachments", "_staging"))
	if real := realPath(t, e.stagedFile(t, rec)); !strings.HasPrefix(real, staging+string(os.PathSeparator)) {
		t.Fatalf("the upload is at %s, outside %s", real, staging)
	}
}

func TestUploadStoppedByTheRequestBodyLimit(t *testing.T) {
	e := setup(t)
	// The limit can also come from the request body an upload is read through, when that one is tighter.
	png := append(append([]byte(nil), testPNG...), bytes.Repeat([]byte{0}, 1024)...)
	limited := http.MaxBytesReader(nil, io.NopCloser(bytes.NewReader(png)), 600)
	var te *TooLargeError
	if _, err := e.m.UploadStaging(context.Background(), Creator{}, "shot.png", "image/png", limited); !errors.As(err, &te) {
		t.Fatalf("upload through a limited body = %v, want TooLargeError", err)
	}
}

func TestUploadsNeedAnAttachmentsFolder(t *testing.T) {
	m := &Manager{opt: Options{}}
	_, err := m.UploadStaging(context.Background(), Creator{}, "a.txt", "text/plain", strings.NewReader("x"))
	if err == nil || err.Error() != "未配置附件存储目录" {
		t.Fatalf("upload without a data directory = %v", err)
	}
}

func TestOpenAttachmentOfAnotherTask(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	mine := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, mine.ID, protocol.TaskIdle)
	other := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, other.ID, protocol.TaskIdle)
	a, err := e.m.UploadTaskAttachment(ctx, mine.ID, Creator{}, "notes.txt", "text/plain", strings.NewReader("mine"))
	if err != nil {
		t.Fatal(err)
	}
	if _, rc, err := e.m.OpenAttachment(ctx, other.ID, a.ID); !errors.Is(err, ErrAttachmentNotFound) || rc != nil {
		t.Fatalf("read another task's attachment = %v", err)
	}
	// Nor can a message to the other task carry it.
	msgN++
	var ue *UserError
	_, err = e.m.Send(ctx, other.ID, protocol.SendMessageRequest{Text: "看看这个", AttachmentIDs: []string{a.ID}, ClientMsgID: fmt.Sprint("x", msgN)})
	if !errors.As(err, &ue) || ue.Msg != "附件不存在或不属于这个任务" {
		t.Fatalf("send another task's attachment = %v", err)
	}
	if evs := find(e.events(t, other.ID), protocol.EventUserMessage); len(evs) != 1 {
		t.Fatalf("messages of the other task: %+v", evs)
	}
}
