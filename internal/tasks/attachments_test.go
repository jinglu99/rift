package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
		{strings.Repeat("a", 150) + ".png", strings.Repeat("a", 116) + ".png"},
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
