package agenttools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestViewImage(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nxyz")
	view := func(_ context.Context, address string) (string, []byte, error) {
		switch address {
		case "rift-attachment://a_png":
			return "image/png", png, nil
		case "rift-attachment://a_svg":
			return "image/svg+xml", []byte("<svg><text>甲</text></svg>"), nil
		case "rift-attachment://a_big":
			return "image/svg+xml", bytes.Repeat([]byte("x"), maxDrawing+1), nil
		}
		return "", nil, errors.New("图在「box」上，现在连不上那台设备")
	}
	call := func(tools Tools, args string) string {
		t.Helper()
		var out bytes.Buffer
		in := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"view_image","arguments":%s}}`+"\n", args)
		if err := Serve(context.Background(), strings.NewReader(in), &out, tools); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	tools := Tools{View: view, HubTools: ListTasksName + "," + ViewImageName}
	var res struct {
		Result struct {
			Content []struct{ Type, Data, MimeType, Text string }
			IsError bool
		}
	}
	lines := strings.Split(call(tools, `{"image":"rift-attachment://a_png"}`), "\n")
	if err := json.Unmarshal([]byte(lines[1]), &res); err != nil || !strings.Contains(lines[0], `"name":"view_image"`) {
		t.Fatal(err, lines[0])
	}
	if c := res.Result.Content; len(c) != 1 || c[0].Type != "image" || c[0].MimeType != "image/png" || c[0].Data != base64.StdEncoding.EncodeToString(png) || res.Result.IsError {
		t.Errorf("%+v", res)
	}
	for args, want := range map[string]string{
		`{"image":"rift-attachment://a_svg"}`: "甲", `{"image":"rift-attachment://a_big"}`: "太大了", `{}`: "请写图片的地址",
		`{"image":"x"}`: "你不知道它是什么样的：图在「box」上，现在连不上那台设备",
	} {
		if got := call(tools, args); !strings.Contains(got, want) || strings.Contains(got, `"isError":true`) == (want == "甲") {
			t.Errorf("%s: %s", args, got)
		}
	}
	for what, tools := range map[string]Tools{"not given it": {View: view, HubTools: ListTasksName}, "no riftd": {HubTools: ViewImageName}} {
		if got := call(tools, `{"image":"rift-attachment://a_png"}`); strings.Contains(got, `"name":"view_image"`) || !strings.Contains(got, "unknown tool") {
			t.Errorf("%s: %s", what, got)
		}
	}
}
