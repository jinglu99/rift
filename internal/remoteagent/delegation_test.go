package remoteagent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/token"
)

type fakeServer struct {
	priv    ed25519.PrivateKey
	now     *time.Time
	fetches int
	user    string // overrides the signed user, as a confused or malicious server would
	refuse  error
	reached []protocol.AccessibleDevice
}

func (f *fakeServer) fetch(_ context.Context, user, agent string) (protocol.DelegationTokenResponse, error) {
	f.fetches++
	if f.refuse != nil {
		return protocol.DelegationTokenResponse{}, f.refuse
	}
	signed := user
	if f.user != "" {
		signed = f.user
	}
	tok := token.SignDelegation(f.priv, token.Delegation{User: signed, Exec: "d_E", ExecKey: "k", Agent: agent, IssuedAt: f.now.Unix(), Expires: f.now.Add(token.DelegationTTL).Unix()})
	return protocol.DelegationTokenResponse{Token: tok, Agent: protocol.AccessibleDevice{DeviceID: agent, Pubkey: "pk", NodeID: "nG", OwnerID: user}}, nil
}

func newDelegation(t *testing.T) (*Delegation, *fakeServer) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_800_000_000, 0)
	f := &fakeServer{priv: priv, now: &now}
	return &Delegation{User: "u_y", Agent: "d_G", ServerPubkey: pub, Fetch: f.fetch, Now: func() time.Time { return *f.now },
		Reach: func(d protocol.AccessibleDevice) error { f.reached = append(f.reached, d); return nil }}, f
}

func TestDelegationCachesAndRefreshesTokens(t *testing.T) {
	d, f := newDelegation(t)
	first, err := d.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := d.Token(context.Background()); again != first || f.fetches != 1 {
		t.Fatalf("cached token refetched: %d fetches", f.fetches)
	}
	if len(f.reached) != 1 || f.reached[0].DeviceID != "d_G" || f.reached[0].NodeID != "nG" {
		t.Fatalf("agent reach info = %+v", f.reached)
	}
	*f.now = f.now.Add(token.DelegationTTL - refreshBefore + time.Second)
	next, err := d.Token(context.Background())
	if err != nil || next == first || f.fetches != 2 {
		t.Fatalf("near expiry: fetches=%d same=%v err=%v", f.fetches, next == first, err)
	}
}

func TestDelegationRejectsWrongOrRefusedTokens(t *testing.T) {
	d, f := newDelegation(t)
	f.user = "u_x"
	if _, err := d.Token(context.Background()); err == nil || !strings.Contains(err.Error(), "不符") {
		t.Fatalf("token for another user accepted: %v", err)
	}
	if len(f.reached) != 0 {
		t.Fatal("dialed the agent device on a bad token")
	}
	d2, f2 := newDelegation(t)
	f2.refuse = errors.New("发起人没有授权")
	if _, err := d2.Token(context.Background()); err == nil || !strings.Contains(err.Error(), "发起人没有授权") {
		t.Fatalf("refusal = %v", err)
	}
}

func TestDelegatedControllerSendsTokenOnEveryRequest(t *testing.T) {
	d, _ := newDelegation(t)
	var (
		mu      sync.Mutex
		missing []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		if r.Header.Get(auth.DelegationHeader) == "" {
			mu.Lock()
			missing = append(missing, req.Op)
			mu.Unlock()
		}
		if req.Op == OpPoll {
			_ = json.NewEncoder(w).Encode(Response{OK: true, Closed: true, NextCursor: req.Cursor})
			return
		}
		_ = json.NewEncoder(w).Encode(Response{OK: true, RunID: req.RunID})
	}))
	defer srv.Close()
	sess, err := (&Adapter{Client: srv.Client(), Endpoint: srv.URL, Engine: protocol.AgentClaudeCode, Delegation: d}).Start(context.Background(), agentSpec(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Send(context.Background(), agent.UserInput{Text: "hi"})
	<-sess.Done()
	_ = sess.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(missing) != 0 {
		t.Fatalf("ops without delegation token: %v", missing)
	}
}
