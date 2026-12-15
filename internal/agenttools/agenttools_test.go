package agenttools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// session runs Serve over the given input lines and returns each reply line decoded.
func session(t *testing.T, publish Publisher, lines ...string) []map[string]any {
	t.Helper()
	var out strings.Builder
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, publish); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	sc := bufio.NewScanner(strings.NewReader(out.String()))
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("reply %q: %v", sc.Text(), err)
		}
		replies = append(replies, m)
	}
	return replies
}

func TestServeHandshakeAndList(t *testing.T) {
	r := session(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`not json`,
	)
	if len(r) != 5 {
		t.Fatalf("replies: %v", r)
	}
	init := r[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" || init["serverInfo"].(map[string]any)["name"] != ServerName {
		t.Fatalf("initialize: %v", init)
	}
	tools := r[1]["result"].(map[string]any)["tools"].([]any)
	tool := tools[0].(map[string]any)
	if len(tools) != 1 || tool["name"] != ToolName || !strings.Contains(tool["description"].(string), "rift-attachment://") {
		t.Fatalf("tools: %v", tools)
	}
	if r[2]["id"].(float64) != 3 || r[2]["result"] == nil {
		t.Fatalf("ping: %v", r[2])
	}
	if r[3]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method: %v", r[3])
	}
	if r[4]["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Fatalf("parse error: %v", r[4])
	}
}

func TestServeCall(t *testing.T) {
	publish := func(_ context.Context, p string) (protocol.PublishImageResponse, error) {
		if p == "bad.png" {
			return protocol.PublishImageResponse{}, errors.New("路径不在项目或临时目录里")
		}
		return protocol.PublishImageResponse{URL: "rift-attachment://a_1"}, nil
	}
	tests := []struct {
		name, args string
		isErr      bool
		want       string
	}{
		{"ok", `{"path":"out/a.png","alt":"图表"}`, false, "![图表](rift-attachment://a_1)"},
		{"default alt", `{"path":"out/a.png"}`, false, "![图片](rift-attachment://a_1)"},
		{"publish fails", `{"path":"bad.png"}`, true, "路径不在项目或临时目录里"},
		{"missing path", `{}`, true, "path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := session(t, publish, `{"jsonrpc":"2.0","id":"x","method":"tools/call","params":{"name":"send_image","arguments":`+tt.args+`}}`)
			res := r[0]["result"].(map[string]any)
			text := res["content"].([]any)[0].(map[string]any)["text"].(string)
			if (res["isError"] == true) != tt.isErr || !strings.Contains(text, tt.want) {
				t.Fatalf("result: %v", res)
			}
		})
	}
	r := session(t, publish, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"other","arguments":{}}}`)
	if r[0]["error"] == nil {
		t.Fatalf("unknown tool: %v", r[0])
	}
}

func TestServeStopsWithContext(t *testing.T) {
	pr, _ := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Serve(ctx, pr, io.Discard, nil); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestToolNameMatchesPolicy(t *testing.T) {
	if "mcp__"+ServerName+"__"+ToolName != policy.SendImage {
		t.Fatalf("policy name %q", policy.SendImage)
	}
}

func TestSocketPublisher(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.PublishImageRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case r.URL.Path != "/v1/agent/images" || r.Method != http.MethodPost:
			w.WriteHeader(http.StatusTeapot)
		case r.Header.Get("Authorization") != "Bearer tok":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: "任务已结束"})
		case req.Path == "big.png":
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		case req.Path == "garbage":
			_, _ = w.Write([]byte("not the answer"))
		default:
			_ = json.NewEncoder(w).Encode(protocol.PublishImageResponse{URL: "rift-attachment://a_" + req.Path})
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	ctx := context.Background()
	out, err := SocketPublisher(sock, "tok")(ctx, "x")
	if err != nil || out.URL != "rift-attachment://a_x" {
		t.Fatalf("ok: %v %v", out, err)
	}
	if _, err := SocketPublisher(sock, "bad")(ctx, "x"); err == nil || err.Error() != "任务已结束" {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := SocketPublisher(sock, "tok")(ctx, "big.png"); err == nil || !strings.Contains(err.Error(), "413") {
		t.Fatalf("too large: %v", err)
	}
	if _, err := SocketPublisher(filepath.Join(t.TempDir(), "none.sock"), "tok")(ctx, "x"); err == nil {
		t.Fatal("no socket: want error")
	}
	if _, err := SocketPublisher(sock, "tok")(ctx, "garbage"); err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("answer that is not a publish response: %v", err)
	}
}

// Lines that carry nothing, a handshake without a version and a publisher that is missing are answered, not ignored.
func TestServeAnswersWhatItCan(t *testing.T) {
	r := session(t, nil,
		"",
		"   ",
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"send_image","arguments":{"path":"a.png"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":"x"}`,
	)
	if len(r) != 4 {
		t.Fatalf("replies: %v", r)
	}
	if got := r[0]["result"].(map[string]any)["protocolVersion"]; got != "2025-06-18" {
		t.Fatalf("initialize without a version: %v", got)
	}
	res := r[1]["result"].(map[string]any)
	if res["isError"] != true || !strings.Contains(res["content"].([]any)[0].(map[string]any)["text"].(string), "Rift is not available") {
		t.Fatalf("no publisher: %v", res)
	}
	// A call whose parameters do not name the tool is refused as a bad request.
	for i, id := range []float64{3, 4} {
		if got := r[i+2]; replyID(got) != id || got["error"].(map[string]any)["code"].(float64) != -32602 {
			t.Fatalf("call %v without a usable tool name: %v", id, got)
		}
	}
}

// The agent's output is bounded: a line over the limit ends the session with an error instead of growing.
func TestServeBoundsWhatItReads(t *testing.T) {
	var out strings.Builder
	huge := strings.Repeat("a", 4<<20+1)
	err := Serve(context.Background(), strings.NewReader(huge+"\n"), &out, nil)
	if err == nil || !strings.Contains(err.Error(), "read mcp request") || out.Len() != 0 {
		t.Fatalf("oversized line = %v, answered %d bytes", err, out.Len())
	}
}

// When the agent's side of the pipe is gone, Serve says so instead of failing silently.
func TestServeReportsAWriteThatFails(t *testing.T) {
	pr, pw := io.Pipe()
	if err := pr.Close(); err != nil {
		t.Fatal(err)
	}
	defer pw.Close()
	err := Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), pw, nil)
	if err == nil || !strings.Contains(err.Error(), "write mcp response") {
		t.Fatalf("closed pipe = %v", err)
	}
}

func replyID(r map[string]any) float64 { return r["id"].(float64) }
