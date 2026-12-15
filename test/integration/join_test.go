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

// runJoin runs `riftd join` with r's environment and returns its combined output.
func runJoin(t *testing.T, r *riftd, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(r.bin, append([]string{"join"}, args...)...)
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestJoinThenUp(t *testing.T) {
	base, join := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	stranger := prepareRiftd(t, b, nil)
	if out, err := runJoin(t, stranger, base+"#not-a-code", "--fake-tailnet", tn); err == nil {
		t.Fatalf("join with a bad code succeeded: %s", out)
	}
	if _, err := os.Stat(filepath.Join(stranger.home(), ".rift", "identity.json")); !os.IsNotExist(err) {
		t.Fatalf("failed join left an identity: %v", err)
	}

	r := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	if out, err := runJoin(t, r, join, "--fake-tailnet", tn, "--name", "box"); err != nil {
		t.Fatalf("join: %v\n%s", err, out)
	}
	r.start()
	var info protocol.Info
	if code := r.do("GET", "/v1/info", nil, &info); code != 200 || info.DeviceID == "" || info.Owner != "jinglu" || info.Name != "box" {
		t.Fatalf("info after join = %d %+v", code, info)
	}

	var jc protocol.JoinCommandResponse
	r.do("POST", "/v1/devices/join-command", nil, &jc)
	r.kill()
	out, err := runJoin(t, r, joinArg(t, jc.Command), "--fake-tailnet", tn)
	if err == nil || !strings.Contains(out, "已经加入过") {
		t.Fatalf("second join = %v %s, want refused", err, out)
	}
}

// postJoin calls POST /v1/join over r's socket; it is safe to use from several goroutines.
func postJoin(r *riftd, link string) (int, string, error) {
	b, _ := json.Marshal(protocol.JoinServerRequest{Link: link})
	resp, err := r.client.Post("http://riftd/v1/join", "application/json", bytes.NewReader(b))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

func TestJoinWhileRunning(t *testing.T) {
	base, join := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	a := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk", "--join", join})
	a.start()
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	var jc protocol.JoinCommandResponse
	if code := a.do("POST", "/v1/devices/join-command", nil, &jc); code != 200 {
		t.Fatalf("join-command on A = %d", code)
	}
	joinB := joinArg(t, jc.Command)
	_, codeB, _ := strings.Cut(joinB, "#")

	bd := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	bd.start()
	var info protocol.Info
	if bd.do("GET", "/v1/info", nil, &info); info.ServerURL != "" || info.DeviceID != "" {
		t.Fatalf("info before joining = %+v", info)
	}
	if code := bd.do("POST", "/v1/devices/join-command", nil, nil); code != 409 {
		t.Fatalf("join-command before joining = %d", code)
	}

	idPath := filepath.Join(bd.home(), ".rift", "identity.json")
	for _, c := range []struct {
		name, link string
		status     int
		contains   string
	}{
		{"bad format", "not a link", 400, "格式不对"},
		{"bad code", base + "#not-a-code", 422, "加入码无效或已过期"},
		{"server down", "http://127.0.0.1:1#" + codeB, 502, "连不上服务端"},
	} {
		code, body, err := postJoin(bd, c.link)
		if err != nil || code != c.status || !strings.Contains(body, c.contains) {
			t.Fatalf("%s: = %d %s %v, want %d %q", c.name, code, body, err, c.status, c.contains)
		}
		if strings.Contains(body, "not-a-code") || strings.Contains(body, codeB) {
			t.Fatalf("%s: reply leaks the join code: %s", c.name, body)
		}
		if _, err := os.Stat(idPath); !os.IsNotExist(err) {
			t.Fatalf("%s: failed join left an identity: %v", c.name, err)
		}
	}

	// Two joins at once: exactly one wins, the other is told the device has already joined.
	type result struct {
		code int
		body string
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			code, body, err := postJoin(bd, joinB)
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
	if r1.code != 200 || r2.code != 409 || !strings.Contains(r2.body, "这台设备已经加入过 "+base) {
		t.Fatalf("concurrent joins = %d %s / %d %s", r1.code, r1.body, r2.code, r2.body)
	}
	var joined protocol.Info
	if err := json.Unmarshal([]byte(r1.body), &joined); err != nil || joined.ServerURL != base || joined.DeviceID == "" || joined.Owner != "jinglu" {
		t.Fatalf("join reply = %s %v", r1.body, err)
	}
	if bd.do("GET", "/v1/info", nil, &info); info.ServerURL != base || info.DeviceID != joined.DeviceID {
		t.Fatalf("info after joining = %+v", info)
	}
	if code := bd.do("POST", "/v1/devices/join-command", nil, &jc); code != 200 || !strings.HasPrefix(joinArg(t, jc.Command), base+"#") {
		t.Fatalf("join-command after joining = %d %+v", code, jc)
	}
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})
	eventually(t, "A sees B online over B's tailnet listener", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, joined.DeviceID)
		return ok && d.Online
	})
	var viaB protocol.Info
	if code := bd.do("GET", "/v1/devices/"+aInfo.DeviceID+"/v1/info", nil, &viaB); code != 200 || viaB.Name != "desk" {
		t.Fatalf("forward to A = %d %+v", code, viaB)
	}
	if code, body, _ := postJoin(bd, joinArg(t, jc.Command)); code != 409 || !strings.Contains(body, "已经加入过") {
		t.Fatalf("join again = %d %s", code, body)
	}

	// The identity was saved: after a restart without --join, B is still joined.
	bd.kill()
	bd.start()
	if bd.do("GET", "/v1/info", nil, &info); info.ServerURL != base || info.DeviceID != joined.DeviceID {
		t.Fatalf("info after restart = %+v", info)
	}
}
