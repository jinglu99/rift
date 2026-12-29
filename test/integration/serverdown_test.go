package integration

import (
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/serverclient"
)

// TestStoppingTheServerRefusesNoLogin: devices that connect at the very moment rift-server stops may be turned away, but
// are not told that their login is no longer valid (decision 0253).
func TestStoppingTheServerRefusesNoLogin(t *testing.T) {
	bin := buildVersioned(t, "rift/cmd/rift-server", "rift-server")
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
	var cred string
	var answers [600]atomic.Int64
	for i := range 15 {
		cmd := exec.Command(bin, "serve", "--addr", addr, "--data-dir", data, "--public-url", base)
		cmd.Env = append(os.Environ(), testIters)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		eventually(t, "rift-server answers", func() bool {
			resp, err := http.Get(base + "/healthz")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return resp.StatusCode == 200
		})
		if cred == "" {
			key, err := peerlink.GenerateKey()
			if err != nil {
				t.Fatal(err)
			}
			saved, _, err := serverclient.Login(context.Background(), nil, base, protocol.LoginRequest{Login: adminLogin, Password: adminPassword,
				Device: protocol.LoginDevice{Name: "box", Kind: protocol.KindServer, Platform: "linux/amd64", Pubkey: peerlink.EncodePubkey(key.Public().(ed25519.PublicKey))}})
			if err != nil {
				t.Fatal(err)
			}
			cred = saved.DeviceCredential
		}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for range 30 {
			wg.Go(func() {
				hc := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
				for {
					select {
					case <-stop:
						return
					default:
					}
					req, _ := http.NewRequest("GET", base+"/v1/relay/listen", nil)
					req.Header.Set("Authorization", "Bearer "+cred)
					resp, err := hc.Do(req)
					if err != nil {
						continue
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					answers[resp.StatusCode].Add(1)
				}
			})
		}
		time.Sleep(time.Duration(100+i) * time.Millisecond)
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		close(stop)
		wg.Wait()
	}
	for code := range answers {
		if n := answers[code].Load(); n > 0 {
			t.Logf("%d: %d times", code, n)
		}
	}
	if n := answers[http.StatusUnauthorized].Load(); n > 0 {
		t.Errorf("a valid login was called invalid %d times", n)
	}
	if answers[http.StatusUpgradeRequired].Load() == 0 {
		t.Error("the login was never looked up")
	}
}

// TestWorkElsewhereIsNotLostWithoutTheServer: a boss whose device starts while rift-server is out of reach is not told
// that the device its work is on has left the account, and hears of the result later (decision 0253).
func TestWorkElsewhereIsNotLostWithoutTheServer(t *testing.T) {
	a := newEnvAccount(t)
	a.project(a.desk)
	a.project(a.box)
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	all := protocol.PermissionAll
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}, Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	eventually(t, "box knows the boss", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool {
			return c.BossTaskID == boss.ID && len(c.Matched) == 1 && c.Ways.WorkerMode == all
		})
	})
	a.desk.say(boss.ID, `[[rift start_task {"text":"look at it","project":"proj","device":"box","title":"look"}]]`)
	var child protocol.Task
	eventually(t, "box does the work", func() bool {
		var list []protocol.Task
		a.box.do("GET", "/v1/tasks", nil, &list)
		i := slices.IndexFunc(list, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
		if i >= 0 {
			child = list[i]
		}
		return i >= 0
	})
	heard := func(kind protocol.MessageKind) (n int) {
		for _, ev := range a.desk.events(boss.ID) {
			for _, f := range ev.From {
				if ev.Type == protocol.EventUserMessage && f.Kind == kind {
					n++
				}
			}
		}
		return n
	}
	eventually(t, "the boss hears of it", func() bool { return heard(protocol.MessageDone) == 1 })
	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.box.wait(child.ID, protocol.TaskIdle)
	a.box.say(child.ID, "[[slow 8000]]")
	a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+child.ID+`","text":"one more thing"}]]`)
	eventually(t, "it waits its turn on box", func() bool {
		return slices.ContainsFunc(a.box.events(child.ID), func(e protocol.Event) bool { return e.Type == protocol.EventQueue && len(e.Queue) == 1 })
	})
	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.desk.kill()

	file := accountFile(a.desk)
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Nobody listens there: to desk it is as if rift-server, or the network, was away.
	if err := os.WriteFile(file, []byte(strings.Replace(string(saved), a.base, "http://127.0.0.1:9", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	a.desk.start()
	time.Sleep(3 * time.Second)
	if heard(protocol.MessageGone) > 0 {
		t.Error("the boss is told that box has left the account")
	}
	a.desk.kill()
	if err := os.WriteFile(file, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	a.desk.start()
	eventually(t, "the result comes once rift-server is back", func() bool { return heard(protocol.MessageDone) == 2 })
	if heard(protocol.MessageGone) > 0 {
		t.Error("the boss was told that box has left the account")
	}
}
