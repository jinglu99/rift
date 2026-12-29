package remoteagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func TestControllerExecutesReplayedMCPRequestOnce(t *testing.T) {
	var (
		mu      sync.Mutex
		replies []Request
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		replies = append(replies, req)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(Response{OK: true})
	}))
	defer srv.Close()
	var approvals atomic.Int32
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &Controller{client: srv.Client(), endpoint: srv.URL, runID: "run1", ctx: ctx, cancel: cancel,
		seenMCP: map[string]MCPHTTPResponse{}, inFlightMCP: map[string]bool{}}
	c.exec = &Executor{Workdir: t.TempDir(), Approve: func(context.Context, string, map[string]any) (protocol.Decision, string) {
		approvals.Add(1)
		<-release
		return protocol.DecisionAllow, ""
	}}
	req := MCPHTTPRequest{RequestID: "mcp_1", Method: "POST", Body: `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"Bash","arguments":{"command":"echo once"}}}`}

	c.handleMCPRequest(req)
	c.handleMCPRequest(req) // replayed by a poll that re-read the same entry while the first is still running
	close(release)
	waitReplies := func(n int) []Request {
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			got := append([]Request(nil), replies...)
			mu.Unlock()
			if len(got) >= n || time.Now().After(deadline) {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	got := waitReplies(1)
	c.handleMCPRequest(req) // replayed after it finished: the cached answer is sent again
	got = waitReplies(2)
	c.wg.Wait()
	if approvals.Load() != 1 {
		t.Fatalf("tool approved %d times", approvals.Load())
	}
	if len(got) != 2 {
		t.Fatalf("replies = %d", len(got))
	}
	for _, r := range got {
		if r.Op != OpReply || r.RequestID != "mcp_1" || !strings.Contains(r.Body, "once") {
			t.Fatalf("reply = %+v", r)
		}
	}
	if got[0].Body != got[1].Body {
		t.Fatalf("replayed answer differs: %q vs %q", got[0].Body, got[1].Body)
	}
}

func TestControllerEndsWhenHostedRunIsGone(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Op == OpOpen {
			_ = json.NewEncoder(w).Encode(Response{OK: true, RunID: req.RunID})
			return
		}
		polls.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(Response{Error: "找不到这个远端 Agent 会话"})
	}))
	defer srv.Close()
	sess, err := (&Adapter{Client: srv.Client(), Endpoint: srv.URL, Engine: protocol.AgentClaudeCode}).Start(context.Background(),
		agentSpec(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	var evs []protocol.Event
	timeout := time.After(5 * time.Second)
	for done := false; !done; {
		select {
		case ev, ok := <-sess.Events():
			if !ok {
				done = true
				break
			}
			evs = append(evs, ev)
		case <-timeout:
			t.Fatal("controller kept polling a run that is gone")
		}
	}
	if len(evs) != 1 || evs[0].Type != protocol.EventError || !strings.Contains(evs[0].Text, "找不到这个远端 Agent 会话") {
		t.Fatalf("events = %+v", evs)
	}
	if polls.Load() != 1 {
		t.Fatalf("polled %d times after a 404", polls.Load())
	}
	if err := sess.Send(context.Background(), agent.UserInput{Text: "hi"}); err == nil {
		t.Fatal("send to a gone run succeeded")
	}
}

// A connection that broke unnoticed is back within a minute. The task goes on after that instead of ending with the first
// few polls that fail, and only gives up when the agent device stays away (decision 0244).
func TestControllerOutlastsALostConnection(t *testing.T) {
	const failing = 6
	for _, tc := range []struct {
		name      string
		goneAfter time.Duration
		survives  bool
	}{{"back in time", time.Minute, true}, {"stays away", time.Millisecond, false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var polls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req Request
				_ = json.NewDecoder(r.Body).Decode(&req)
				if req.Op == OpPoll && polls.Add(1) <= failing {
					panic(http.ErrAbortHandler)
				}
				resp := Response{OK: true, RunID: req.RunID}
				if req.Op == OpPoll {
					resp.Closed = true
					resp.Entries = []LogEntry{{Kind: EntryEvent, Event: &protocol.Event{Type: protocol.EventAssistantText, Text: "still here"}}}
				}
				_ = json.NewEncoder(w).Encode(resp)
			}))
			defer srv.Close()
			sess, err := StartRemote(context.Background(), RemoteOptions{Client: srv.Client(), Endpoint: srv.URL,
				Agent: protocol.AgentClaudeCode, Spec: agentSpec(t.TempDir()), GoneAfter: tc.goneAfter})
			if err != nil {
				t.Fatal(err)
			}
			var evs []protocol.Event
			timeout := time.After(20 * time.Second)
			for done := false; !done; {
				select {
				case ev, ok := <-sess.Events():
					if done = !ok; ok {
						evs = append(evs, ev)
					}
				case <-timeout:
					t.Fatal("the session neither went on nor ended")
				}
			}
			if len(evs) != 1 {
				t.Fatalf("events = %+v", evs)
			}
			if tc.survives && evs[0].Text != "still here" {
				t.Fatalf("the task ended with %q", evs[0].Text)
			}
			if !tc.survives && evs[0].Broke != protocol.BrokeLink {
				t.Fatalf("the task did not say that the connection was lost: %+v", evs[0])
			}
		})
	}
}

func agentSpec(workdir string) agent.SessionSpec {
	return agent.SessionSpec{SessionID: "sess1", Workdir: workdir}
}
