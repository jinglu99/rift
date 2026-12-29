//go:build realtime

package integration

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/relay/relaytest"
)

// asks tells whether a request through riftd's socket is answered with 200 within limit.
func (r *riftd) asks(path string, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://riftd"+path, nil)
	resp, err := r.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// The released programs with their real times: every connection of one device to rift-server stays open but carries
// nothing any more, as happened for a quarter of an hour (decision 0244). Run it with -v to see how long each step took.
func TestRealtimeBrokenConnectionsAreBackWithinAMinute(t *testing.T) {
	base := startRelayOnlyServer(t)
	addr := strings.TrimPrefix(base, "http://")
	boxPath, deskPath := relaytest.New(t, addr), relaytest.New(t, addr)
	b := buildRiftd(t, "")
	box := prepareRiftd(t, b, []string{"--name", "box"})
	box.start()
	boxID := login(t, box, boxPath.URL).DeviceID
	desk := prepareRiftd(t, b, []string{"--name", "desk"})
	desk.start()
	login(t, desk, deskPath.URL)
	via := "/v1/devices/" + boxID
	eventually(t, "desk reaches box", func() bool { return desk.asks(via+"/v1/info", 5*time.Second) })

	dir := filepath.Join(box.home(), "proj")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := box.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		t.Fatalf("add project = %d", code)
	}
	create := func(prompt, id string) protocol.Task {
		var task protocol.Task
		if code := desk.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: id}, &task); code != 200 {
			t.Fatalf("create task on box = %d", code)
		}
		return task
	}
	running := create("[[bash make deploy]]", "h1")
	box.wait(running.ID, protocol.TaskWaiting)

	for _, tc := range []struct {
		name string
		path *relaytest.Path
	}{{"box", boxPath}, {"desk", deskPath}} {
		events, stop := sse(t, desk, via+"/v1/events")
		ended := make(chan time.Time, 1)
		go func() {
			_, _ = io.Copy(io.Discard, events)
			ended <- time.Now()
		}()
		time.Sleep(3 * time.Second)

		broken := tc.path.Break()
		began := time.Now()
		usable := make(chan time.Time, 1)
		go func() {
			for !desk.asks(via+"/v1/info", 2*time.Second) && time.Since(began) < 2*time.Minute {
				time.Sleep(100 * time.Millisecond)
			}
			usable <- time.Now()
		}()
		var end, use, gone, back time.Duration
		for time.Since(began) < 90*time.Second && (end == 0 || use == 0 || back == 0) {
			select {
			case at := <-ended:
				end = at.Sub(began)
			case at := <-usable:
				use = at.Sub(began)
			case <-time.After(100 * time.Millisecond):
			}
			var list []protocol.Device
			desk.do("GET", "/v1/devices", nil, &list)
			d, _ := device(list, boxID)
			switch {
			case !d.Online && gone == 0:
				gone = time.Since(began)
			case d.Online && back == 0 && use != 0 && end != 0:
				back = time.Since(began)
			}
		}
		stop()
		t.Logf("%s: broke %d connections; event stream ended after %.1fs, box usable from desk again after %.1fs, shown offline after %.1fs (0 = never), online again by %.1fs",
			tc.name, broken, end.Seconds(), use.Seconds(), gone.Seconds(), back.Seconds())
		if end == 0 || end > time.Minute {
			t.Errorf("%s: the event stream ended after %s", tc.name, end)
		}
		if use == 0 || use > time.Minute {
			t.Errorf("%s: box was usable again after %s", tc.name, use)
		}
		if back == 0 {
			t.Errorf("%s: box is still shown offline after %s", tc.name, time.Since(began))
		}
		if st := box.wait(running.ID, protocol.TaskWaiting); st.ID != running.ID {
			t.Fatalf("task = %+v", st)
		}
		box.wait(create("hello", "after-"+tc.name).ID, protocol.TaskIdle)
	}

	rid := lastOf(box.events(running.ID), protocol.EventPermissionRequest).RequestID
	if code := desk.do("POST", via+"/v1/tasks/"+running.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve = %d", code)
	}
	box.wait(running.ID, protocol.TaskIdle)
}
