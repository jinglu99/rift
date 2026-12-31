//go:build realtime

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// Temporary: what boss-batch-12b brought, beside earlier releases.

// TestMixEmptyTalk: a talk and a boss nobody spoke in go on after the update, also when they were broken by a restart
// before it, whoever writes in them from where; an earlier Rift goes on with them, too.
func TestMixEmptyTalk(t *testing.T) {
	for _, old := range three {
		for _, broken := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_broken_%v", old, broken), func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, today, old, old)
				var boss, chat protocol.Task
				if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("boss = %d", code)
				}
				if code := a.desk.do("POST", "/v1/categories/work/chats", struct{}{}, &chat); code != 200 {
					t.Fatalf("talk = %d", code)
				}
				swap := func(ver string) {
					t.Helper()
					a.desk.kill()
					a.desk.bin = mixBin(t, ver, "riftd")
					a.desk.start()
					within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
				}
				if broken {
					swap(old)
					for _, id := range []string{boss.ID, chat.ID} {
						a.desk.say(id, "lost-word")
						a.desk.wait(id, protocol.TaskError)
					}
				}
				from := mixVersion(t, a.desk)
				swap(today)
				for _, id := range []string{boss.ID, chat.ID} {
					// Written from the other device, which is still the earlier one.
					body := protocol.SendMessageRequest{Text: "first-word", ClientMsgID: "f-" + id}
					if code := a.box.do("POST", "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"+id+"/messages", body, nil); code/100 != 2 {
						t.Fatalf("write from the other = %d", code)
					}
					a.desk.says(id, "it answers", "first-word")
					a.desk.wait(id, protocol.TaskIdle)
					a.desk.say(id, "[[history]]")
					a.desk.says(id, "it knows what was said", "历史", "first-word")
					a.desk.wait(id, protocol.TaskIdle)
					got := lastOf(a.desk.events(id), protocol.EventAssistantText).Text
					if n := strings.Count(got, "lost-word"); broken != (n == 1) {
						t.Errorf("what never got there was said %d times: %q", n, got)
					}
					if n := holding(a.desk.events(id), "first-word"); n != 1 {
						t.Errorf("shown %d times", n)
					}
				}
				to := mixVersion(t, a.desk)
				back := []string{old, today}
				if from != to {
					// It refuses data of a newer schema, as TestMixUpgrade has it.
					back = []string{today}
				}
				t.Logf("NOTE schema %d -> %d, goes on with %v", from, to, back)
				for i, ver := range back {
					swap(ver)
					for _, id := range []string{boss.ID, chat.ID} {
						word := fmt.Sprintf("after-%d", i)
						a.desk.say(id, word)
						a.desk.says(id, "it goes on with "+ver, word)
						a.desk.wait(id, protocol.TaskIdle)
						a.desk.say(id, "[[history]]")
						a.desk.says(id, "nothing is forgotten with "+ver, "历史", "first-word", word)
						a.desk.wait(id, protocol.TaskIdle)
					}
				}
			})
		}
	}
}

// leaves sends and hangs up after d; code is 0 when it did not wait for the answer.
func (r *riftd) leaves(d time.Duration, path string, body any) (code int) {
	r.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "http://rift"+path, bytes.NewReader(b))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", r.socket)
	}}}
	resp, err := c.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestMixHangUp: who writes or approves and is gone the next moment, here or on another device of any version, has it
// done once, and nothing waits for good; asked again with the same number, it is not done twice.
func TestMixHangUp(t *testing.T) {
	const rounds = 120
	for _, old := range three {
		for _, c := range []struct {
			name     string
			box      string
			far      bool
			approves bool
		}{
			{"here", old, false, false}, {"from_the_earlier", old, true, false},
			{"approves_here", old, false, true}, {"approves_from_the_earlier", old, true, true},
		} {
			t.Run(old+"_"+c.name, func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, today, today, c.box)
				from, via := a.desk, "/v1/tasks/"
				if c.far {
					from, via = a.box, "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"
				}
				var task protocol.Task
				if code := a.desk.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[a.desk], Agent: protocol.AgentClaudeCode,
					PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "m0"}, &task); code != 200 {
					t.Fatalf("create = %d", code)
				}
				a.desk.wait(task.ID, protocol.TaskIdle)
				// As long as such a request takes here at most, so that it is left at every point of its way.
				longest := time.Hour
				for i := range 5 {
					word := fmt.Sprintf("time-%d", i)
					began := time.Now()
					if code := from.do("POST", via+task.ID+"/messages", protocol.SendMessageRequest{Text: word, ClientMsgID: word}, nil); code/100 != 2 {
						t.Fatalf("write = %d", code)
					}
					longest = min(longest, time.Since(began))
					a.desk.says(task.ID, word+" is answered", "收到："+word)
					a.desk.wait(task.ID, protocol.TaskIdle)
				}
				left := 0
				for i := range rounds {
					d := time.Duration(rand.Int64N(int64(longest)))
					word := fmt.Sprintf("word-%03d.", i)
					if !c.approves {
						body := protocol.SendMessageRequest{Text: word, ClientMsgID: word}
						if from.leaves(d, via+task.ID+"/messages", body) == 0 {
							left++
						}
						if code := from.do("POST", via+task.ID+"/messages", body, nil); code/100 != 2 {
							t.Fatalf("%s once more = %d", word, code)
						}
						a.desk.says(task.ID, word+" is answered", "收到："+word)
						a.desk.wait(task.ID, protocol.TaskIdle)
						if n := holding(a.desk.events(task.ID), word); n != 1 {
							t.Fatalf("%s was said %d times", word, n)
						}
						continue
					}
					a.desk.say(task.ID, "[[bash make "+word+"]]")
					a.desk.wait(task.ID, protocol.TaskWaiting)
					rid := lastOf(a.desk.events(task.ID), protocol.EventPermissionRequest).RequestID
					yes := protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}
					if from.leaves(d, via+task.ID+"/permissions/"+rid, yes) == 0 {
						left++
					}
					// Refused when the first one got there.
					from.do("POST", via+task.ID+"/permissions/"+rid, yes, nil)
					a.desk.wait(task.ID, protocol.TaskIdle)
					n := 0
					for _, e := range a.desk.events(task.ID) {
						if e.Type == protocol.EventToolResult && strings.Contains(e.Text, word) {
							n++
						}
					}
					if n != 1 {
						t.Fatalf("%s was run %d times", word, n)
					}
				}
				t.Logf("NOTE %d of %d were gone before the answer, within %v", left, rounds, longest)
				if left < rounds/3 {
					t.Error("hardly anyone left")
				}
			})
		}
	}
}
