package remoteagent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTunnelRequiresTokenAndRelaysReply(t *testing.T) {
	l, err := OpenEventLog(filepath.Join(t.TempDir(), "run.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	tn, err := StartTunnel(l)
	if err != nil {
		t.Fatal(err)
	}
	defer tn.Close()
	if !strings.HasPrefix(tn.URL(), "http://127.0.0.1:") {
		t.Fatalf("tunnel must be loopback only: %s", tn.URL())
	}
	var cfg struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(tn.MCPConfigJSON()), &cfg); err != nil {
		t.Fatal(err)
	}
	srv := cfg.MCPServers["rift_exec"]
	if srv.URL != tn.URL() || srv.Headers["Authorization"] != "Bearer "+tn.Token() || len(tn.Token()) != 64 {
		t.Fatalf("mcp config = %+v", srv)
	}

	post := func(authz string) (*http.Response, error) {
		req, _ := http.NewRequest(http.MethodPost, tn.URL(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		return http.DefaultClient.Do(req)
	}
	for _, authz := range []string{"", "Bearer wrong", "Bearer " + tn.Token() + "x", tn.Token()} {
		resp, err := post(authz)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("authz %q = %d, want 401", authz, resp.StatusCode)
		}
	}
	if got, _, _, _ := l.Read(context.Background(), 0, 0, 0); len(got) != 0 {
		t.Fatalf("rejected requests reached the eventlog: %+v", got)
	}

	type result struct {
		status int
		body   string
	}
	done := make(chan result, 1)
	go func() {
		resp, err := post("Bearer " + tn.Token())
		if err != nil {
			done <- result{}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		done <- result{resp.StatusCode, string(b)}
	}()
	entries, _, _, _ := l.Read(context.Background(), 0, 0, 5*time.Second)
	if len(entries) != 1 || entries[0].Kind != EntryMCPRequest || !strings.Contains(entries[0].MCPReq.Body, "tools/list") {
		t.Fatalf("eventlog = %+v", entries)
	}
	rid := entries[0].MCPReq.RequestID
	if err := tn.Deliver(rid, MCPHTTPResponse{Status: 200, ContentType: "application/json", Body: `{"ok":true}`}); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.status != 200 || r.body != `{"ok":true}` {
		t.Fatalf("relayed = %+v", r)
	}
	// A duplicate reply after a reconnect is ignored.
	if err := tn.Deliver(rid, MCPHTTPResponse{Body: "again"}); err != nil {
		t.Fatal(err)
	}
}

func TestTunnelCloseUnblocksPendingCall(t *testing.T) {
	l, err := OpenEventLog(filepath.Join(t.TempDir(), "run.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	tn, err := StartTunnel(l)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, tn.URL(), strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+tn.Token())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- -1
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	if got, _, _, _ := l.Read(context.Background(), 0, 0, 5*time.Second); len(got) != 1 {
		t.Fatalf("request not logged: %+v", got)
	}
	_ = tn.Close()
	select {
	case code := <-done:
		if code == http.StatusOK {
			t.Fatalf("closed tunnel answered 200")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending MCP call still blocked after close")
	}
}
