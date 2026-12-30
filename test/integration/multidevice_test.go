package integration

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/serverclient"
)

const (
	adminLogin    = "jinglu"
	adminPassword = "correct horse"
	testIters     = "RIFT_TEST_PASSWORD_ITERATIONS=1000"
)

// startRiftServer runs init and serve against a fake Tailscale API and returns the base URL.
func startRiftServer(t *testing.T) string {
	t.Helper()
	bin := buildVersioned(t, "rift/cmd/rift-server", "rift-server", "rifttest")
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	data := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	base := "http://" + addr

	initCmd := exec.Command(bin, "init", "--admin", adminLogin, "--data-dir", data, "--public-url", base)
	initCmd.Stdin = strings.NewReader(adminPassword + "\n" + adminPassword + "\n")
	initCmd.Env = append(os.Environ(), testIters)
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "serve", "--addr", addr, "--data-dir", data, "--public-url", base)
	cmd.Env = append(os.Environ(), testIters, "TS_OAUTH_CLIENT_ID="+tsapitest.ClientID, "TS_OAUTH_CLIENT_SECRET="+tsapitest.ClientSecret, "TS_API_URL="+ts.URL)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	eventually(t, "rift-server answers", func() bool {
		resp, err := http.Get(base + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	return base
}

// login logs a running riftd in as the admin over its local socket.
func login(t *testing.T, r *riftd, base string) protocol.LocalAccount {
	t.Helper()
	var st protocol.LocalAccount
	if code := r.do("POST", "/v1/login", protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword}, &st); code != 200 || !st.LoggedIn {
		t.Fatalf("login = %d %+v", code, st)
	}
	return st
}

// savedToken reads r's saved account and asks the server for an identity token with it.
func savedToken(t *testing.T, r *riftd) string {
	t.Helper()
	var s serverclient.Saved
	if err := serverclient.LoadJSON(filepath.Join(r.home(), ".rift", "account.json"), &s); err != nil {
		t.Fatal(err)
	}
	tok, err := serverclient.New(s, nil).Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
	}
}

// deviceKey reads r's saved Ed25519 device private key.
func deviceKey(t *testing.T, r *riftd) ed25519.PrivateKey {
	t.Helper()
	k, err := peerlink.LoadKey(filepath.Join(r.home(), ".rift", "device.key"))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// nodeIDOf asks rift-server (via r) for targetDeviceID's registered tailnet node ID.
func nodeIDOf(t *testing.T, r *riftd, targetDeviceID string) string {
	t.Helper()
	var devs []protocol.AccountDevice
	if code := r.do("GET", "/v1/account/server/devices", nil, &devs); code != 200 {
		t.Fatalf("list devices = %d", code)
	}
	for _, d := range devs {
		if d.DeviceID == targetDeviceID {
			return d.NodeID
		}
	}
	t.Fatalf("device %s not found in %+v", targetDeviceID, devs)
	return ""
}

// rawRemoteTLS speaks mutual TLS 1.3 to a device's fake-tailnet port directly.
func rawRemoteTLS(t *testing.T, tailnetDir, toNodeID string, toPub ed25519.PublicKey, fromNodeID string, fromKey ed25519.PrivateKey, method, path, authz, body string) int {
	t.Helper()
	raw, err := net.Dial("unix", filepath.Join(tailnetDir, toNodeID+".sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(raw, "%s\n", fromNodeID); err != nil {
		t.Fatal(err)
	}
	c := tls.Client(raw, peerlink.ClientTLS(fromKey, toPub, nil))
	if err := c.Handshake(); err != nil {
		t.Fatalf("raw TLS %s: %v", path, err)
	}
	fmt.Fprintf(c, "%s %s HTTP/1.1\r\nHost: riftd\r\nConnection: close\r\nContent-Length: %d\r\n", method, path, len(body))
	if authz != "" {
		fmt.Fprintf(c, "Authorization: %s\r\n", authz)
	}
	fmt.Fprint(c, "\r\n"+body)
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("raw %s: %v", path, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func device(list []protocol.Device, id string) (protocol.Device, bool) {
	for _, d := range list {
		if d.Info.DeviceID == id {
			return d, true
		}
	}
	return protocol.Device{}, false
}

func TestTwoDevicesOverFakeTailnet(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	// Short path: the fake tailnet puts unix sockets in here.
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
	if aInfo.DeviceID == "" || bInfo.DeviceID == "" || aInfo.Owner != "jinglu" {
		t.Fatalf("info a=%+v b=%+v", aInfo, bInfo)
	}

	eventually(t, "A sees B online", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		self, _ := device(list, aInfo.DeviceID)
		return ok && d.Online && !d.Local && d.Info.Name == "box" && self.Local
	})

	// The owner may add a project from another device (decision 0105).
	workdir := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	viaA := "/v1/devices/" + bInfo.DeviceID
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir on B: %d", code)
	}

	stream, cancel := sse(t, a, viaA+"/v1/events")
	defer cancel()

	var task protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[bash go test ./...]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create via A: %d", code)
	}
	bd.wait(task.ID, protocol.TaskWaiting)
	// Removing it from another device waits until the task in it is over (decision 0111).
	var busy protocol.ErrorResponse
	if code := a.do("DELETE", viaA+"/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, &busy); code != 409 || busy.Error == "" {
		t.Fatalf("remove a project with a task waiting in it = %d %+v, want 409", code, busy)
	}
	var evs []protocol.Event
	if code := a.do("GET", viaA+"/v1/tasks/"+task.ID+"/events", nil, &evs); code != 200 {
		t.Fatalf("events via A: %d", code)
	}
	rid := lastOf(evs, protocol.EventPermissionRequest).RequestID
	var queued protocol.SendMessageResponse
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "排队", ClientMsgID: "q1", Mode: protocol.SendQueue}, &queued); code != 202 || queued.Queued == nil {
		t.Fatalf("queue via A: %d %+v", code, queued)
	}
	qpath := viaA + "/v1/tasks/" + task.ID + "/queue/" + queued.Queued.ID
	if code := a.do("PUT", qpath, protocol.EditQueuedRequest{Text: "远程排队"}, nil); code != 200 {
		t.Fatalf("edit queued via A: %d", code)
	}
	// Withdrawing goes through A as well (decision 0037: the whole queue works over the forward).
	var second protocol.SendMessageResponse
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "撤回我", ClientMsgID: "q2", Mode: protocol.SendQueue}, &second); code != 202 || second.Queued == nil {
		t.Fatalf("queue a second message via A: %d %+v", code, second)
	}
	if code := a.do("DELETE", viaA+"/v1/tasks/"+task.ID+"/queue/"+second.Queued.ID, nil, nil); code != 200 {
		t.Fatalf("withdraw queued via A: %d", code)
	}
	if code := a.do("PUT", viaA+"/v1/tasks/"+task.ID+"/queue/"+second.Queued.ID, protocol.EditQueuedRequest{Text: "太晚了"}, nil); code != 409 {
		t.Fatalf("edit a withdrawn message via A: %d", code)
	}
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve via A: %d", code)
	}
	waitLine(t, stream, `"type":"user_message","text":"远程排队"`)
	bd.wait(task.ID, protocol.TaskIdle)
	if code := a.do("PUT", qpath, protocol.EditQueuedRequest{Text: "太晚了"}, nil); code != 409 {
		t.Fatalf("edit sent message via A: %d", code)
	}
	var renamed protocol.Task
	if code := a.do("PUT", viaA+"/v1/tasks/"+task.ID+"/title", protocol.SetTitleRequest{Title: "远程改名"}, &renamed); code != 200 || renamed.Title != "远程改名" {
		t.Fatalf("rename via A: %d %+v", code, renamed)
	}
	waitLine(t, stream, `"type":"title"`)
	var archived protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/archive", nil, &archived); code != 200 || !archived.Archived {
		t.Fatalf("archive via A: %d %+v", code, archived)
	}
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/unarchive", nil, &archived); code != 200 || archived.Archived {
		t.Fatalf("unarchive via A: %d %+v", code, archived)
	}
	var bulk protocol.ArchiveTasksResponse
	if code := a.do("POST", viaA+"/v1/tasks/archive", protocol.ArchiveTasksRequest{Workdir: workdir}, &bulk); code != 200 || !slices.Contains(bulk.TaskIDs, task.ID) {
		t.Fatalf("archive project via A: %d %+v", code, bulk)
	}
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/unarchive", nil, nil); code != 200 {
		t.Fatalf("unarchive again via A: %d", code)
	}
	// Search runs on B against B's own conversation; only the results cross to A.
	searchOn := func(q string) string { return "/v1/tasks/search?" + url.Values{"q": {q}}.Encode() }
	var hits []protocol.TaskSearchHit
	if code := a.do("GET", viaA+searchOn("远程排队"), nil, &hits); code != 200 || len(hits) != 1 || hits[0].Task.ID != task.ID ||
		hits[0].Seq == 0 || hits[0].Snippet != "远程排队" {
		t.Fatalf("search via A: %d %+v", code, hits)
	}
	if code := a.do("GET", viaA+searchOn("远程排队")+"&workdir=/elsewhere", nil, &hits); code != 200 || len(hits) != 0 {
		t.Fatalf("search another project via A: %d %+v", code, hits)
	}
	cmdsOn := func(dir string) string {
		return "/v1/commands?" + url.Values{"agent": {"claude-code"}, "workdir": {dir}}.Encode()
	}
	var cmds []protocol.SlashCommand
	if code := a.do("GET", viaA+cmdsOn(workdir), nil, &cmds); code != 200 || len(cmds) == 0 || cmds[0].Name != "compact" {
		t.Fatalf("commands via A: %d %+v", code, cmds)
	}
	// The owner edits B's project from A; B keeps the settings.
	var proj protocol.Project
	if code := a.do("PUT", viaA+"/v1/projects", protocol.UpdateProjectRequest{Path: workdir, Name: "盒子上的项目", InitScript: "echo hi"}, &proj); code != 200 || proj.Name != "盒子上的项目" {
		t.Fatalf("update project via A: %d %+v", code, proj)
	}
	var projs []protocol.Project
	if code := bd.do("GET", "/v1/projects", nil, &projs); code != 200 || len(projs) != 1 || projs[0].InitScript != "echo hi" {
		t.Fatalf("projects on B: %d %+v", code, projs)
	}
	if code := a.do("GET", viaA+"/v1/projects", nil, &projs); code != 200 || projs[0].Name != "盒子上的项目" {
		t.Fatalf("projects via A: %d %+v", code, projs)
	}
	// So do the rules of a project group; what was changed on B meanwhile stays (decision 0283).
	group := bd.addGroup("旧")
	var rules protocol.ProjectRules
	if code := a.do("GET", viaA+rulesAt(group), nil, &rules); code != 200 || rules.Agents.Text != "旧" {
		t.Fatalf("rules via A: %d %+v", code, rules)
	}
	save := protocol.SaveRulesRequest{Path: group, File: protocol.RulesAgents, Text: "从 A 写的", Version: rules.Agents.Version}
	if code := a.do("PUT", viaA+"/v1/project-rules", save, &rules); code != 200 || rules.Agents.Text != "从 A 写的" {
		t.Fatalf("save rules via A: %d %+v", code, rules)
	}
	save.Version, save.Text = rules.Agents.Version, "又从 A 写的"
	if err := os.WriteFile(filepath.Join(group, "AGENTS.md"), []byte("在 B 上改的"), 0o600); err != nil {
		t.Fatal(err)
	}
	var refused protocol.ErrorResponse
	if code := a.do("PUT", viaA+"/v1/project-rules", save, &refused); code != 409 || refused.Code != protocol.ErrorRulesChanged {
		t.Fatalf("save over a change on B: %d %+v", code, refused)
	}
	if b, err := os.ReadFile(filepath.Join(group, "AGENTS.md")); err != nil || string(b) != "在 B 上改的" {
		t.Fatalf("AGENTS.md on B = %q %v", b, err)
	}
	if code := bd.do("DELETE", "/v1/workdirs", protocol.WorkdirRequest{Path: group}, nil); code != 200 {
		t.Fatalf("remove the group: %d", code)
	}
	// B checks the directory against its own whitelist, not A's.
	aDir := filepath.Join(a.home(), "proj")
	if err := os.Mkdir(aDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := a.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: aDir}, nil); code != 200 {
		t.Fatalf("add workdir on A: %d", code)
	}
	if code := a.do("GET", viaA+cmdsOn(aDir), nil, nil); code != 400 {
		t.Fatalf("commands via A for A's dir: %d, want 400", code)
	}

	// Stopping one step goes through the forward like every task route.
	var long protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAll, Prompt: "[[longtask bash 10000]]", ClientMsgID: "c-long"}, &long); code != 200 {
		t.Fatalf("create long task via A: %d", code)
	}
	var started protocol.Event
	eventually(t, "the long step starts", func() bool {
		var evs []protocol.Event
		a.do("GET", viaA+"/v1/tasks/"+long.ID+"/events", nil, &evs)
		started = lastOf(evs, protocol.EventTaskStarted)
		return started.ToolUseID != ""
	})
	stepPath := viaA + "/v1/tasks/" + long.ID + "/steps/" + started.ToolUseID
	if code := a.do("POST", stepPath+"/stop", nil, nil); code != 200 {
		t.Fatalf("stop step via A: %d", code)
	}
	bd.wait(long.ID, protocol.TaskIdle)
	eventually(t, "the stopped step reports 409", func() bool {
		return a.do("POST", stepPath+"/stop", nil, nil) == http.StatusConflict
	})
	if code := a.do("POST", viaA+"/v1/tasks/"+long.ID+"/steps/toolu_nope/background", nil, nil); code != 404 {
		t.Fatalf("background unknown step via A: %d", code)
	}

	// The owner pins and deletes B's task from A, and A's stream of B says so.
	var pinned protocol.Task
	if code := a.do("PUT", viaA+"/v1/tasks/"+long.ID+"/pinned", protocol.SetPinnedRequest{Pinned: true}, &pinned); code != 200 || pinned.PinnedAt == "" {
		t.Fatalf("pin via A: %d %+v", code, pinned)
	}
	// What was looked at on A is told by B to every client.
	var seen protocol.Task
	if code := a.do("PUT", viaA+"/v1/tasks/"+long.ID+"/seen", protocol.SetSeenRequest{SeenAt: pinned.UpdatedAt}, &seen); code != 200 || seen.SeenAt != pinned.UpdatedAt {
		t.Fatalf("seen via A: %d %+v", code, seen)
	}
	waitLine(t, stream, `"seen_at":"`+seen.SeenAt+`"`)
	if code := a.do("DELETE", viaA+"/v1/tasks/"+long.ID, nil, nil); code != 200 {
		t.Fatalf("delete via A: %d", code)
	}
	waitLine(t, stream, `data: {"id":"`+long.ID+`"}`)
	if code := bd.do("GET", "/v1/tasks/"+long.ID, nil, nil); code != 404 {
		t.Fatalf("deleted task on B: %d", code)
	}

	// Background output and side questions go through the forward too.
	var bgTask protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAll, Prompt: "[[longtask bash 10000 bg]]", ClientMsgID: "c-bg"}, &bgTask); code != 200 {
		t.Fatalf("create background task via A: %d", code)
	}
	var bgStep protocol.Event
	eventually(t, "the background step starts", func() bool {
		var evs []protocol.Event
		a.do("GET", viaA+"/v1/tasks/"+bgTask.ID+"/events", nil, &evs)
		bgStep = lastOf(evs, protocol.EventTaskStarted)
		return bgStep.ToolUseID != ""
	})
	var out protocol.StepOutput
	if code := a.do("GET", viaA+"/v1/tasks/"+bgTask.ID+"/steps/"+bgStep.ToolUseID+"/output", nil, &out); code != 200 || !strings.HasPrefix(out.Output, "第 1 行") {
		t.Fatalf("output via A: %d %+v", code, out)
	}
	sidePath := viaA + "/v1/tasks/" + bgTask.ID + "/side-questions"
	var sq protocol.SideQuestion
	if code := a.do("POST", sidePath, protocol.AskSideQuestionRequest{Question: "远程追问"}, &sq); code != 202 {
		t.Fatalf("side question via A: %d", code)
	}
	eventually(t, "the side question is answered", func() bool {
		var list []protocol.SideQuestion
		a.do("GET", sidePath, nil, &list)
		return len(list) == 1 && list[0].Answer == "侧边回答：远程追问（带着 0 条历史）"
	})

	// Project files go through the forward, still confined to B's project.
	if err := os.WriteFile(filepath.Join(workdir, "notes.md"), []byte("# 盒子上的笔记\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	filesPath := "/v1/tasks/" + bgTask.ID + "/files"
	var listing protocol.DirListing
	if code := a.do("GET", viaA+filesPath+"?path=", nil, &listing); code != 200 || !slices.ContainsFunc(listing.Entries, func(e protocol.FileEntry) bool { return e.Name == "notes.md" }) {
		t.Fatalf("list files via A: %d %+v", code, listing)
	}
	var note protocol.FileContent
	if code := a.do("GET", viaA+filesPath+"/content?path=notes.md", nil, &note); code != 200 || note.Text != "# 盒子上的笔记\n" {
		t.Fatalf("read file via A: %d %+v", code, note)
	}
	if code := a.do("GET", viaA+filesPath+"/content?path=..%2F..%2Fetc%2Fhosts", nil, nil); code != 403 {
		t.Fatalf("climb out via A: %d, want 403", code)
	}

	// Tailnet callers need mutual TLS 1.3 and a valid identity token for their own key and node.
	tok := savedToken(t, a)
	aKey := deviceKey(t, a)
	bPub := deviceKey(t, bd).Public().(ed25519.PublicKey)
	aNode := nodeIDOf(t, a, aInfo.DeviceID)
	bNode := nodeIDOf(t, a, bInfo.DeviceID)
	// Plaintext HTTP on the remote port must never be accepted.
	if rawPlain, err := net.Dial("unix", filepath.Join(tn, bNode+".sock")); err == nil {
		_ = rawPlain.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = fmt.Fprintf(rawPlain, "%s\nGET /v1/info HTTP/1.1\r\nHost: riftd\r\nAuthorization: Rift %s\r\n\r\n", aNode, tok)
		if resp, rerr := http.ReadResponse(bufio.NewReader(rawPlain), nil); rerr == nil && resp.StatusCode == 200 {
			t.Fatal("plaintext HTTP accepted on remote port")
		}
		_ = rawPlain.Close()
	}
	for _, c := range []struct {
		name, from, method, path, authz string
		want                            int
	}{
		{"A with its token", aNode, "GET", "/v1/info", "Rift " + tok, 200},
		{"A without a token", aNode, "GET", "/v1/info", "", 403},
		{"unknown node with A's token", "nstranger", "GET", "/v1/info", "Rift " + tok, 403},
		// Owner-only routes do not exist on the tailnet port, even for the owner's own devices.
		{"rename with its token", aNode, "PUT", "/v1/tasks/" + task.ID + "/title", "Rift " + tok, 200},
		{"rename without a token", aNode, "PUT", "/v1/tasks/" + task.ID + "/title", "", 403},
		{"rename from unknown node", "nstranger", "PUT", "/v1/tasks/" + task.ID + "/title", "Rift " + tok, 403},
		{"unarchive with its token", aNode, "POST", "/v1/tasks/" + task.ID + "/unarchive", "Rift " + tok, 200},
		{"archive without a token", aNode, "POST", "/v1/tasks/" + task.ID + "/archive", "", 403},
		{"archive from unknown node", "nstranger", "POST", "/v1/tasks/" + task.ID + "/archive", "Rift " + tok, 403},
		{"unarchive without a token", aNode, "POST", "/v1/tasks/" + task.ID + "/unarchive", "", 403},
		{"archive project with its token", aNode, "POST", "/v1/tasks/archive", "Rift " + tok, 400},
		{"archive project without a token", aNode, "POST", "/v1/tasks/archive", "", 403},
		{"archive project from unknown node", "nstranger", "POST", "/v1/tasks/archive", "Rift " + tok, 403},
		{"commands with its token", aNode, "GET", cmdsOn(workdir), "Rift " + tok, 200},
		{"commands without a token", aNode, "GET", cmdsOn(workdir), "", 403},
		{"commands from unknown node", "nstranger", "GET", cmdsOn(workdir), "Rift " + tok, 403},
		{"withdraw queued with its token", aNode, "DELETE", "/v1/tasks/" + task.ID + "/queue/q_x", "Rift " + tok, 409},
		{"withdraw queued without a token", aNode, "DELETE", "/v1/tasks/" + task.ID + "/queue/q_x", "", 403},
		{"queue from unknown node", "nstranger", "POST", "/v1/tasks/" + task.ID + "/queue/resume", "Rift " + tok, 403},
		{"stop a step with its token", aNode, "POST", "/v1/tasks/" + task.ID + "/steps/toolu_nope/stop", "Rift " + tok, 404},
		{"stop a step without a token", aNode, "POST", "/v1/tasks/" + task.ID + "/steps/toolu_nope/stop", "", 403},
		{"projects with its token", aNode, "GET", "/v1/projects", "Rift " + tok, 200},
		{"projects without a token", aNode, "GET", "/v1/projects", "", 403},
		{"projects from unknown node", "nstranger", "GET", "/v1/projects", "Rift " + tok, 403},
		{"project edit without a token", aNode, "PUT", "/v1/projects", "", 403},
		{"retry without a token", aNode, "POST", "/v1/tasks/" + task.ID + "/init-script/retry", "", 403},
		{"read output with its token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/steps/" + bgStep.ToolUseID + "/output", "Rift " + tok, 200},
		{"read output without a token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/steps/" + bgStep.ToolUseID + "/output", "", 403},
		{"output from unknown node", "nstranger", "GET", "/v1/tasks/" + bgTask.ID + "/steps/" + bgStep.ToolUseID + "/output", "Rift " + tok, 403},
		{"side questions with its token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/side-questions", "Rift " + tok, 200},
		{"side questions without a token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/side-questions", "", 403},
		{"ask aside without a token", aNode, "POST", "/v1/tasks/" + bgTask.ID + "/side-questions", "", 403},
		{"files with its token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/files/content?path=notes.md", "Rift " + tok, 200},
		{"files without a token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/files?path=", "", 403},
		{"file content without a token", aNode, "GET", "/v1/tasks/" + bgTask.ID + "/files/content?path=notes.md", "", 403},
		{"files from unknown node", "nstranger", "GET", "/v1/tasks/" + bgTask.ID + "/files?path=", "Rift " + tok, 403},
		{"files of an unknown task", aNode, "GET", "/v1/tasks/t_nope/files?path=", "Rift " + tok, 404},
		{"search with its token", aNode, "GET", searchOn("远程"), "Rift " + tok, 200},
		{"search without a token", aNode, "GET", searchOn("远程"), "", 403},
		{"search from unknown node", "nstranger", "GET", searchOn("远程"), "Rift " + tok, 403},
		{"remote workdir remove with its token", aNode, "DELETE", "/v1/workdirs", "Rift " + tok, 200},
		{"remote workdir remove without a token", aNode, "DELETE", "/v1/workdirs", "", 403},
		{"remote device list", aNode, "GET", "/v1/devices", "Rift " + tok, 404},
	} {
		body := ""
		switch c.method {
		case "POST":
			body = `{"path":"/"}`
		case "PUT":
			body = `{"title":"直接改名"}`
		case "DELETE":
			body = `{"path":"/"}`
		}
		if got := rawRemoteTLS(t, tn, bNode, bPub, c.from, aKey, c.method, c.path, c.authz, body); got != c.want && !(c.want == 404 && got == 405) {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}

	// Logging in again on a logged-in device is refused; logging out keeps the tasks.
	if code := bd.do("POST", "/v1/login", protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword}, nil); code != 409 {
		t.Fatalf("second login = %d, want 409", code)
	}

	bd.kill()
	eventually(t, "A sees B offline", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && !d.Online
	})
	if code := a.do("GET", viaA+"/v1/tasks", nil, nil); code != http.StatusBadGateway {
		t.Fatalf("proxy to offline device = %d", code)
	}

	// B comes back logged in with its saved account.
	bd.start()
	eventually(t, "A sees B online again", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online
	})
	var tasks []protocol.Task
	if code := a.do("GET", viaA+"/v1/tasks", nil, &tasks); code != 200 || len(tasks) != 2 || !slices.ContainsFunc(tasks, func(x protocol.Task) bool { return x.ID == task.ID }) {
		t.Fatalf("tasks via A after restart = %d %+v", code, tasks)
	}
}

func sse(t *testing.T, r *riftd, path string) (*bufio.Reader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://riftd"+path, nil)
	resp, err := r.client.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("sse: %v", err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		cancel()
		t.Fatalf("sse = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

func waitLine(t *testing.T, r *bufio.Reader, substr string) {
	t.Helper()
	found := make(chan bool, 1)
	go func() {
		for {
			line, err := r.ReadString('\n')
			if strings.Contains(line, substr) {
				found <- true
				return
			}
			if err != nil {
				found <- false
				return
			}
		}
	}()
	select {
	case ok := <-found:
		if !ok {
			t.Fatalf("event stream ended before %q", substr)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("no event mentioning %q", substr)
	}
}
