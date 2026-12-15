package remoteagent

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	maxMCPBodyBytes = 4 << 20
	// mcpReplyTimeout allows a human on device A plenty of time to approve a permission prompt.
	mcpReplyTimeout = 10 * time.Minute
)

// Tunnel listens on 127.0.0.1:0 with a per-run random bearer token and bridges local MCP HTTP
// requests from the hosted CLI into the run's EventLog, waiting for execution device A's reply.
type Tunnel struct {
	addr  string
	token string
	log   *EventLog
	srv   *http.Server
	ln    net.Listener

	mu      sync.Mutex
	closed  bool
	pending map[string]chan MCPHTTPResponse
	done    chan struct{}
}

// StartTunnel binds a loopback-only HTTP server with a 256-bit random bearer token.
func StartTunnel(evlog *EventLog) (*Tunnel, error) {
	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, fmt.Errorf("generate tunnel token: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen loopback tunnel: %w", err)
	}
	t := &Tunnel{
		addr:    ln.Addr().String(),
		token:   hex.EncodeToString(tokBytes),
		log:     evlog,
		ln:      ln,
		pending: map[string]chan MCPHTTPResponse{},
		done:    make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/rift_exec", t.handleMCP)
	t.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = t.srv.Serve(ln) }()
	return t, nil
}

// URL returns the loopback MCP endpoint URL.
func (t *Tunnel) URL() string { return "http://" + t.addr + "/mcp/rift_exec" }

// Token returns the random bearer token required in Authorization headers.
func (t *Tunnel) Token() string { return t.token }

// MCPConfigJSON formats the --mcp-config JSON string for Claude Code.
func (t *Tunnel) MCPConfigJSON() string {
	b, _ := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"rift_exec": map[string]any{
				"type": "http",
				"url":  t.URL(),
				"headers": map[string]string{
					"Authorization": "Bearer " + t.token,
				},
			},
		},
	})
	return string(b)
}

func (t *Tunnel) handleMCP(w http.ResponseWriter, r *http.Request) {
	want := []byte("Bearer " + t.token)
	got := []byte(r.Header.Get("Authorization"))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxMCPBodyBytes+1))
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}
	if len(body) > maxMCPBodyBytes {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	reqID := "mcp_" + randHex(12)
	ch := make(chan MCPHTTPResponse, 1)

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		http.Error(w, "tunnel closed", http.StatusServiceUnavailable)
		return
	}
	t.pending[reqID] = ch
	t.mu.Unlock()

	defer func() {
		t.mu.Lock()
		delete(t.pending, reqID)
		t.mu.Unlock()
	}()

	if _, err := t.log.Append(LogEntry{
		Kind: EntryMCPRequest,
		MCPReq: &MCPHTTPRequest{
			RequestID: reqID,
			Method:    r.Method,
			Body:      string(body),
		},
	}); err != nil {
		http.Error(w, "log append failed", http.StatusInternalServerError)
		return
	}

	timer := time.NewTimer(mcpReplyTimeout)
	defer timer.Stop()
	select {
	case resp := <-ch:
		ct := resp.ContentType
		if ct == "" {
			ct = "application/json"
		}
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, resp.Body)
	case <-timer.C:
		http.Error(w, "execution device timed out", http.StatusGatewayTimeout)
	case <-r.Context().Done():
		return
	case <-t.done:
		http.Error(w, "tunnel closed", http.StatusServiceUnavailable)
	}
}

// Deliver settles one pending loopback MCP request with execution device A's HTTP response.
// Delivering an already-settled or unknown requestID is idempotent and returns nil.
func (t *Tunnel) Deliver(requestID string, resp MCPHTTPResponse) error {
	if requestID == "" {
		return errors.New("missing request_id")
	}
	t.mu.Lock()
	ch := t.pending[requestID]
	delete(t.pending, requestID)
	t.mu.Unlock()
	if ch != nil {
		select {
		case ch <- resp:
		default:
		}
	}
	return nil
}

// Close shuts down the loopback server and unblocks all waiting MCP calls.
func (t *Tunnel) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	close(t.done)
	t.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return t.srv.Shutdown(ctx)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
