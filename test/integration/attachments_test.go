package integration

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

var integrationPNG = []byte{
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

func uploadVia(t *testing.T, r *riftd, urlPath, filename string, data []byte) (int, protocol.AttachmentRef) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://riftd"+urlPath, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var ref protocol.AttachmentRef
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&ref); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, ref
}

func TestAttachmentsForwardedAcrossDevices(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	a := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	bd.start()
	login(t, bd, base)

	var aInfo, bInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	bd.do("GET", "/v1/info", nil, &bInfo)
	eventually(t, "A sees B online", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online
	})

	workdir := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir on B: %d", code)
	}

	viaA := "/v1/devices/" + bInfo.DeviceID
	stream, cancel := sse(t, a, viaA+"/v1/events")
	defer cancel()

	// Stage a PNG on B through A's forwarding proxy, then create an attachment-only task.
	code, imgRef := uploadVia(t, a, viaA+"/v1/attachments", "shot.png", integrationPNG)
	if code != 200 || imgRef.Kind != protocol.AttachmentImage {
		t.Fatalf("stage upload via A = %d %+v", code, imgRef)
	}

	var task protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{
		Workdir:        workdir,
		Agent:          protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto,
		Prompt:         "",
		ClientMsgID:    "att-int-1",
		AttachmentIDs:  []string{imgRef.ID},
	}, &task); code != 200 {
		t.Fatalf("create via A = %d", code)
	}
	waitLine(t, stream, `"attachments":[{`)
	bd.wait(task.ID, protocol.TaskIdle)

	// Download the PNG back through A's forwarding proxy and check headers/bytes.
	resp, err := a.client.Get("http://riftd" + viaA + "/v1/tasks/" + task.ID + "/attachments/" + imgRef.ID)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(gotBytes, integrationPNG) || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download via A = %d len=%d nosniff=%q", resp.StatusCode, len(gotBytes), resp.Header.Get("X-Content-Type-Options"))
	}

	// Upload a text log to the running task on B via A, then verify Read auto-allows and Write is denied.
	logBytes := []byte("ERROR boom\n")
	code, logRef := uploadVia(t, a, viaA+"/v1/tasks/"+task.ID+"/attachments", "error.log", logBytes)
	if code != 200 || logRef.Kind != protocol.AttachmentFile {
		t.Fatalf("task upload via A = %d %+v", code, logRef)
	}
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{
		Text: "[[read_attachment]]", ClientMsgID: "att-int-read", AttachmentIDs: []string{logRef.ID},
	}, nil); code != 202 {
		t.Fatalf("send read via A = %d", code)
	}
	bd.wait(task.ID, protocol.TaskIdle)

	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{
		Text: "[[write_attachment]]", ClientMsgID: "att-int-write", AttachmentIDs: []string{logRef.ID},
	}, nil); code != 202 {
		t.Fatalf("send write via A = %d", code)
	}
	bd.wait(task.ID, protocol.TaskIdle)

	var evs []protocol.Event
	if code := a.do("GET", viaA+"/v1/tasks/"+task.ID+"/events", nil, &evs); code != 200 {
		t.Fatalf("events = %d", code)
	}
	var sawImg, sawReadAllow, sawWriteDeny bool
	wantImg := fmt.Sprintf("[image:image/png:%dB]", len(integrationPNG))
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText && strings.Contains(ev.Text, wantImg) {
			sawImg = true
		}
		if ev.Type == protocol.EventPermissionResolved && ev.Decision == protocol.DecisionAllow && ev.Reason == protocol.ResolvedByPolicy {
			sawReadAllow = true
		}
		if ev.Type == protocol.EventPermissionResolved && ev.Decision == protocol.DecisionDeny && strings.Contains(ev.Text, "白名单") {
			sawWriteDeny = true
		}
	}
	if !sawImg || !sawReadAllow || !sawWriteDeny {
		t.Fatalf("sawImg=%v sawReadAllow=%v sawWriteDeny=%v", sawImg, sawReadAllow, sawWriteDeny)
	}

	// Unauthenticated tailnet call to B's attachment endpoint is rejected with 403.
	bPub := deviceKey(t, bd).Public().(ed25519.PublicKey)
	if code := rawRemoteTLS(t, tn, nodeIDOf(t, a, bInfo.DeviceID), bPub, nodeIDOf(t, a, aInfo.DeviceID), deviceKey(t, a), "GET", "/v1/tasks/"+task.ID+"/attachments/"+imgRef.ID, "", ""); code != 403 {
		t.Fatalf("unauthenticated remote get = %d, want 403", code)
	}
	// Workdir on B was never polluted.
	if ents, _ := os.ReadDir(workdir); len(ents) != 0 {
		t.Fatalf("workdir on B polluted: %v", ents)
	}
}

func TestToolResultImagesServedAsAttachments(t *testing.T) {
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
		PermissionMode: protocol.PermissionAuto, Prompt: "[[image_result png,svg]]", ClientMsgID: "img-1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)

	resp, err := r.client.Get("http://riftd/v1/tasks/" + task.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(raw), "iVBORw0KGgo") {
		t.Fatal("event log carries base64 image data")
	}
	var evs []protocol.Event
	if err := json.Unmarshal(raw, &evs); err != nil {
		t.Fatal(err)
	}
	var img protocol.AttachmentRef
	for _, ev := range evs {
		if ev.Type == protocol.EventToolResult {
			if len(ev.Attachments) != 1 {
				t.Fatalf("tool result attachments: %+v", ev.Attachments)
			}
			img = ev.Attachments[0]
		}
	}
	if img.Kind != protocol.AttachmentImage || img.MIME != "image/png" {
		t.Fatalf("image ref: %+v", img)
	}
	resp, err = r.client.Get("http://riftd/v1/tasks/" + task.ID + "/attachments/" + img.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || int64(len(body)) != img.Size || !bytes.HasPrefix(body, []byte("\x89PNG")) {
		t.Fatalf("download = %d %q %d bytes", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
	if ents, _ := os.ReadDir(workdir); len(ents) != 0 {
		t.Fatalf("workdir polluted: %v", ents)
	}
}

// The agent delivers an image through riftd's own MCP server (riftd mcp), without asking, and the reply's URL reads back the file.
func TestAgentSendsImageThroughMCP(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.MkdirAll(filepath.Join(workdir, "out"), 0o700); err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRfake")
	if err := os.WriteFile(filepath.Join(workdir, "out", "chart.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[send_image out/chart.png]]", ClientMsgID: "send-1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	reply := lastOf(r.events(task.ID), protocol.EventAssistantText).Text
	url := regexp.MustCompile(`rift-attachment://([A-Za-z0-9_]+)`).FindStringSubmatch(reply)
	if url == nil {
		t.Fatalf("reply = %q", reply)
	}
	resp, err := r.client.Get("http://riftd/v1/tasks/" + task.ID + "/attachments/" + url[1])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, png) {
		t.Fatalf("download = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}

	// A file outside the project is refused and the agent is told why.
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[send_image /etc/hosts]]", ClientMsgID: "send-2"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(lastOf(r.events(task.ID), protocol.EventAssistantText).Text, "没能交付图片") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if reply := lastOf(r.events(task.ID), protocol.EventAssistantText).Text; !strings.Contains(reply, "只能交付项目目录或临时目录里的图片") {
		t.Fatalf("refusal = %q", reply)
	}
}
