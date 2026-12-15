package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// runLogin runs `riftd login` with r's environment and stdin, and returns its combined output.
func runLogin(t *testing.T, r *riftd, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(r.bin, append([]string{"login"}, args...)...)
	cmd.Env = r.env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func accountFile(r *riftd) string { return filepath.Join(r.home(), ".rift", "account.json") }

func TestLoginCLI(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	desk.start()
	login(t, desk, base)
	var lc protocol.LoginCodeResponse
	if code := desk.do("POST", "/v1/account/server/login-codes", nil, &lc); code != 200 || !strings.HasPrefix(lc.Link, base+"#") ||
		!strings.Contains(lc.Command, "--login '"+lc.Link+"'") {
		t.Fatalf("login code = %d %+v", code, lc)
	}

	stranger := prepareRiftd(t, b, nil)
	for _, c := range []struct {
		name, stdin string
		args        []string
		contains    string
	}{
		{"bad code", "", []string{base + "#not-a-code", "--fake-tailnet", tn}, "登录失败"},
		{"wrong password", adminLogin + "\nwrong\n", []string{base, "--fake-tailnet", tn}, "登录失败"},
		{"plain http to a remote server", "", []string{"http://example.com#abc", "--fake-tailnet", tn}, "https"},
	} {
		out, err := runLogin(t, stranger, c.stdin, c.args...)
		if err == nil || !strings.Contains(out, c.contains) || strings.Contains(out, "not-a-code") || strings.Contains(out, "wrong") {
			t.Fatalf("%s: = %v %s", c.name, err, out)
		}
		if _, err := os.Stat(accountFile(stranger)); !os.IsNotExist(err) {
			t.Fatalf("%s: failed login left an account: %v", c.name, err)
		}
	}

	// No riftd running: the login code logs the server in on its own, as the installer does.
	box := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	if out, err := runLogin(t, box, "", lc.Link, "--fake-tailnet", tn, "--name", "box"); err != nil || !strings.Contains(out, "已登录 "+adminLogin) {
		t.Fatalf("login with code: %v\n%s", err, out)
	}
	if out, err := runLogin(t, stranger, "", lc.Link, "--fake-tailnet", tn); err == nil {
		t.Fatalf("reused login code succeeded: %s", out)
	}
	box.start()
	var info protocol.Info
	if code := box.do("GET", "/v1/info", nil, &info); code != 200 || info.DeviceID == "" || info.Owner != adminLogin || info.Name != "box" || info.ServerURL != base {
		t.Fatalf("info after login = %d %+v", code, info)
	}
	var devs []protocol.AccountDevice
	if code := desk.do("GET", "/v1/account/server/devices", nil, &devs); code != 200 {
		t.Fatalf("devices = %d", code)
	}
	found := false
	for _, d := range devs {
		found = found || (d.Name == "box" && d.Kind == protocol.KindServer)
	}
	if !found {
		t.Fatalf("box is not listed as a server: %+v", devs)
	}

	// With riftd running, login goes through its socket, which refuses a second login.
	out, err := runLogin(t, box, adminLogin+"\n"+adminPassword+"\n", base, "--socket", box.socket, "--fake-tailnet", tn)
	if err == nil || !strings.Contains(out, "已经登录") || strings.Contains(out, adminPassword) {
		t.Fatalf("second login = %v %s", err, out)
	}
}

// postLogin calls POST /v1/login over r's socket; it is safe to use from several goroutines.
func postLogin(r *riftd, req protocol.LocalLoginRequest) (int, string, error) {
	b, _ := json.Marshal(req)
	resp, err := r.client.Post("http://riftd/v1/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

func TestLoginWhileRunning(t *testing.T) {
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
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)

	bd := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	bd.start()
	var st protocol.LocalAccount
	if code := bd.do("GET", "/v1/account", nil, &st); code != 200 || st.LoggedIn {
		t.Fatalf("account before login = %d %+v", code, st)
	}
	var info protocol.Info
	if bd.do("GET", "/v1/info", nil, &info); info.ServerURL != "" || info.DeviceID != "" {
		t.Fatalf("info before login = %+v", info)
	}
	var list []protocol.Device
	if code := bd.do("GET", "/v1/devices", nil, &list); code != 200 || len(list) != 1 || !list[0].Local {
		t.Fatalf("devices before login = %d %+v", code, list)
	}
	if code := bd.do("POST", "/v1/logout", nil, nil); code != 409 {
		t.Fatalf("logout before login = %d", code)
	}

	for _, c := range []struct {
		name     string
		req      protocol.LocalLoginRequest
		status   int
		contains string
	}{
		{"plain http", protocol.LocalLoginRequest{ServerURL: "http://example.com", Login: adminLogin, Password: adminPassword}, 400, "https"},
		{"no password", protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin}, 400, "请填写登录名和密码"},
		{"wrong password", protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: "wrong horse"}, 401, "登录名或密码不对"},
		{"unknown login", protocol.LocalLoginRequest{ServerURL: base, Login: "nobody", Password: "wrong horse"}, 401, "登录名或密码不对"},
		{"phone kind", protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword, Kind: protocol.KindPhone}, 400, "不认识的设备类型"},
		{"server down", protocol.LocalLoginRequest{ServerURL: "http://127.0.0.1:1", Login: adminLogin, Password: adminPassword}, 502, "连不上服务端"},
	} {
		code, body, err := postLogin(bd, c.req)
		if err != nil || code != c.status || !strings.Contains(body, c.contains) {
			t.Fatalf("%s: = %d %s %v, want %d %q", c.name, code, body, err, c.status, c.contains)
		}
		if strings.Contains(body, "horse") {
			t.Fatalf("%s: reply leaks the password: %s", c.name, body)
		}
		if _, err := os.Stat(accountFile(bd)); !os.IsNotExist(err) {
			t.Fatalf("%s: failed login left an account: %v", c.name, err)
		}
	}

	// Two logins at once: exactly one wins, the other is told the device is already logged in.
	type result struct {
		code int
		body string
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			code, body, err := postLogin(bd, protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword})
			if err != nil {
				body = err.Error()
			}
			results <- result{code, body}
		}()
	}
	r1, r2 := <-results, <-results
	if r1.code == 409 {
		r1, r2 = r2, r1
	}
	if r1.code != 200 || r2.code != 409 || !strings.Contains(r2.body, "已经登录") {
		t.Fatalf("concurrent logins = %d %s / %d %s", r1.code, r1.body, r2.code, r2.body)
	}
	if err := json.Unmarshal([]byte(r1.body), &st); err != nil || !st.LoggedIn || st.ServerURL != base || st.Account == nil || st.Account.Login != adminLogin {
		t.Fatalf("login reply = %s %v", r1.body, err)
	}
	if bd.do("GET", "/v1/info", nil, &info); info.ServerURL != base || info.DeviceID == "" {
		t.Fatalf("info after login = %+v", info)
	}
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online && d.Mine
	})
	eventually(t, "A sees B online over B's tailnet listener", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		return ok && d.Online
	})
	var viaB protocol.Info
	if code := bd.do("GET", "/v1/devices/"+aInfo.DeviceID+"/v1/info", nil, &viaB); code != 200 || viaB.Name != "desk" {
		t.Fatalf("forward to A = %d %+v", code, viaB)
	}
	// The server routes are an allowlist: the trust snapshot is the device's own business.
	if code := bd.do("GET", "/v1/account/server/trust", nil, nil); code != 404 {
		t.Fatalf("forward trust = %d, want 404", code)
	}

	// The login was saved: after a restart B is still logged in with the same device.
	bd.kill()
	bd.start()
	var again protocol.Info
	if bd.do("GET", "/v1/info", nil, &again); again.ServerURL != base || again.DeviceID != info.DeviceID {
		t.Fatalf("info after restart = %+v", again)
	}

	// Logging out keeps the local task history but leaves the tailnet.
	workdir := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "hi", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create task: %d", code)
	}
	bd.wait(task.ID, protocol.TaskIdle)
	if code := bd.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	if bd.do("GET", "/v1/account", nil, &st); st.LoggedIn {
		t.Fatalf("account after logout = %+v", st)
	}
	if _, err := os.Stat(accountFile(bd)); !os.IsNotExist(err) {
		t.Fatalf("logout left the account: %v", err)
	}
	var tasks []protocol.Task
	if code := bd.do("GET", "/v1/tasks", nil, &tasks); code != 200 || len(tasks) != 1 {
		t.Fatalf("tasks after logout = %d %+v", code, tasks)
	}
	eventually(t, "A no longer lists B", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		return !ok || !d.Online
	})
}
