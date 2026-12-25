package agenttools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	return sessionWith(t, Tools{Publish: publish}, lines...)
}

func sessionWith(t *testing.T, tools Tools, lines ...string) []map[string]any {
	t.Helper()
	var out strings.Builder
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, tools); err != nil {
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
	if err := Serve(ctx, pr, io.Discard, Tools{}); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestToolNameMatchesPolicy(t *testing.T) {
	if "mcp__"+ServerName+"__"+ToolName != policy.SendImage || "mcp__"+ServerName+"__"+EnvToolName != policy.ListEnv || "mcp__"+ServerName+"__"+RequestEnvName != policy.RequestEnv {
		t.Fatalf("policy names %q %q", policy.SendImage, policy.ListEnv)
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
	err := Serve(context.Background(), strings.NewReader(huge+"\n"), &out, Tools{})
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
	err := Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), pw, Tools{})
	if err == nil || !strings.Contains(err.Error(), "write mcp response") {
		t.Fatalf("closed pipe = %v", err)
	}
}

func replyID(r map[string]any) float64 { return r["id"].(float64) }

func refs(vars ...protocol.EnvVarRef) EnvRefs {
	return func(context.Context) ([]protocol.EnvVarRef, error) { return vars, nil }
}

const (
	hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	list  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	names = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_env","arguments":{}}}`
	image = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_image","arguments":{"path":"a.png"}}}`
)

func toolNames(t *testing.T, reply map[string]any) (names []string, described map[string]string) {
	t.Helper()
	described = map[string]string{}
	for _, x := range reply["result"].(map[string]any)["tools"].([]any) {
		m := x.(map[string]any)
		names = append(names, m["name"].(string))
		described[m["name"].(string)] = m["description"].(string)
	}
	return names, described
}

func TestAgentsAreToldOfTheVariables(t *testing.T) {
	two := refs(protocol.EnvVarRef{Name: "TOKEN", Note: "查数用", HasValue: true}, protocol.EnvVarRef{Name: "AWAY", Devices: []string{"Work"}})
	r := sessionWith(t, Tools{EnvRefs: two}, hello, list, names)
	told, _ := r[0]["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{"rift-env 变量名 -- 命令", "sh -c '", "- TOKEN：查数用", "- AWAY（这台设备没有值，Work 上有）", "不要把凭证的值写进记忆", "不要先查看", "cat 文件 | rift-env --set"} {
		if !strings.Contains(told, want) {
			t.Errorf("the instructions lack %q:\n%s", want, told)
		}
	}
	if got, _ := toolNames(t, r[1]); strings.Join(got, " ") != "send_image list_env request_env" {
		t.Errorf("tools = %v", got)
	}
	text := r[2]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "TOKEN\t可以使用\t查数用") || !strings.Contains(text, "AWAY\t这台设备没有值，Work 上有") {
		t.Errorf("list_env = %q", text)
	}

	for name, tools := range map[string]Tools{"none yet": {EnvRefs: refs()}, "no variables here": {},
		"cannot be read": {EnvRefs: func(context.Context) ([]protocol.EnvVarRef, error) { return nil, errors.New("riftd 返回 500") }}} {
		res := sessionWith(t, tools, hello)[0]["result"].(map[string]any)
		if _, has := res["instructions"]; has || res["serverInfo"] == nil {
			t.Errorf("%s: initialize = %v", name, res)
		}
	}
	if got, _ := toolNames(t, sessionWith(t, Tools{}, list)[0]); strings.Join(got, " ") != "send_image" {
		t.Errorf("without variables the tools are %v", got)
	}
}

// Claude Code cuts a server's instructions off near 4000 characters; how to use the variables must survive that.
func TestInstructionsStayShort(t *testing.T) {
	var many []protocol.EnvVarRef
	for i := range 80 {
		many = append(many, protocol.EnvVarRef{Name: fmt.Sprintf("NAME_%02d", i), Note: strings.Repeat("说明", 60), HasValue: true})
	}
	told := sessionWith(t, Tools{EnvRefs: refs(many...)}, hello)[0]["result"].(map[string]any)["instructions"].(string)
	shown := strings.Count(told, "\n- NAME_")
	if n := len([]rune(told)); n > 3500 || shown < 10 || !strings.Contains(told, fmt.Sprintf("还有 %d 个", 80-shown)) || !strings.Contains(told, "list_env") {
		t.Errorf("%d characters, %d shown, ends %q", n, shown, told[len(told)-60:])
	}
}

// agy does not read a server's instructions, so its one tool says everything itself.
func TestOnlyOneTool(t *testing.T) {
	r := sessionWith(t, Tools{EnvRefs: refs(protocol.EnvVarRef{Name: "TOKEN", HasValue: true}), Only: EnvTools}, list, image, names)
	got, described := toolNames(t, r[0])
	if strings.Join(got, " ") != "list_env request_env" || !strings.Contains(described["list_env"], "rift-env 变量名 -- 命令") || !strings.Contains(described["list_env"], "- TOKEN") {
		t.Errorf("tools = %v %v", got, described)
	}
	if r[1]["error"] == nil || r[2]["error"] != nil {
		t.Errorf("send_image = %v, list_env = %v", r[1], r[2])
	}
}

func TestRequestEnvSaysWhatCameOfIt(t *testing.T) {
	ask := func(args string, r EnvRefs) (string, bool) {
		res := sessionWith(t, Tools{EnvRefs: r}, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"request_env","arguments":`+args+`}}`)[0]["result"].(map[string]any)
		return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"] == true
	}
	have := refs(protocol.EnvVarRef{Name: "NEW_KEY", HasValue: true}, protocol.EnvVarRef{Name: "AWAY", Devices: []string{"Work"}})
	if text, bad := ask(`{"name":"NEW_KEY","note":"部署博客"}`, have); bad || !strings.Contains(text, "rift-env NEW_KEY -- ") {
		t.Errorf("saved = %q %v", text, bad)
	}
	for _, args := range []string{`{"name":"AWAY"}`, `{"name":"NOPE"}`, `{}`} {
		if text, bad := ask(args, have); !bad || strings.Contains(text, "已保存") {
			t.Errorf("%s = %q %v", args, text, bad)
		}
	}
}

func TestAgentsAreToldPlainValues(t *testing.T) {
	plain := func(name, value, note string) protocol.EnvVarRef {
		return protocol.EnvVarRef{Name: name, Kind: protocol.EnvVarPlain, HasValue: true, Value: value, Note: note}
	}
	vars := refs(protocol.EnvVarRef{Name: "TOKEN", Note: "查数用", HasValue: true}, plain("DB_HOST", "db.example.com", "测试库"),
		plain("LONG", strings.Repeat("x", 201), ""), plain("LINES", "one\ntwo", ""),
		protocol.EnvVarRef{Name: "OLD", Kind: protocol.EnvVarPlain, HasValue: true, Value: "v1", Behind: true},
		protocol.EnvVarRef{Name: "FAR", Kind: protocol.EnvVarPlain, Devices: []string{"Work"}})
	r := sessionWith(t, Tools{EnvRefs: vars}, hello, names)
	told, _ := r[0]["result"].(map[string]any)["instructions"].(string)
	listed := r[1]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	for _, want := range []string{"直接写 $变量名", "- DB_HOST=db.example.com：测试库", "- LONG（值较长，用 $LONG 取）", "- LINES（值较长，用 $LINES 取）", "- FAR（这台设备没有值，Work 上有）", "- TOKEN：查数用", "- OLD=v1（可能是旧的，正在等最新的值）"} {
		if !strings.Contains(told, want) {
			t.Errorf("the instructions lack %q:\n%s", want, told)
		}
	}
	for _, want := range []string{"DB_HOST\t普通，值是 db.example.com\t测试库", "LINES\t普通，值较长，用 $LINES 取\t", "FAR\t这台设备没有值，Work 上有", "TOKEN\t可以使用", "OLD\t普通，值是 v1（可能是旧的，正在等最新的值）"} {
		if !strings.Contains(listed, want) {
			t.Errorf("list_env lacks %q:\n%s", want, listed)
		}
	}
	// Without a plain one there is nothing to say of them.
	told, _ = sessionWith(t, Tools{EnvRefs: refs(protocol.EnvVarRef{Name: "TOKEN", HasValue: true})}, hello)[0]["result"].(map[string]any)["instructions"].(string)
	if strings.Contains(told, "普通变量") {
		t.Errorf("the instructions go on about plain variables:\n%s", told)
	}
}
