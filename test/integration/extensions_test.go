package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestImportedSkillReachesClaude(t *testing.T) {
	r := newRiftd(t)
	skill := filepath.Join(r.home(), ".claude", "skills", "feishu")
	if err := os.MkdirAll(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: feishu\ndescription: 飞书文档\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}

	var scan protocol.ScanExtensionsResponse
	if code := r.do("GET", "/v1/extensions/scan", nil, &scan); code != 200 || len(scan.Found) != 1 || scan.Found[0].Name != "feishu" {
		t.Fatalf("scan: %d %+v", code, scan)
	}
	var imp protocol.ExtensionsResponse
	if code := r.do("POST", "/v1/extensions/import", protocol.ImportExtensionsRequest{IDs: []string{scan.Found[0].ID}}, &imp); code != 200 || len(imp.Items) != 1 {
		t.Fatalf("import: %d %+v", code, imp)
	}
	if code := r.do("POST", "/v1/extensions/import", protocol.ImportExtensionsRequest{IDs: []string{scan.Found[0].ID}}, nil); code != 409 {
		t.Fatalf("second import: %d", code)
	}
	if code := r.do("GET", "/v1/extensions/"+imp.Items[0].ID+"/export", nil, nil); code != 404 && code != 405 {
		t.Fatalf("export on the local socket: %d", code)
	}

	run := func(cid string) string {
		t.Helper()
		_ = os.Remove(filepath.Join(r.home(), ".fakeclaude", "argv.log"))
		var task protocol.Task
		if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: cid}, &task); code != 200 {
			t.Fatalf("create: %d", code)
		}
		r.wait(task.ID, protocol.TaskIdle)
		argv, _ := os.ReadFile(filepath.Join(r.home(), ".fakeclaude", "argv.log"))
		return string(argv)
	}
	if argv := run("x1"); !strings.Contains(argv, "--plugin-dir") || !strings.Contains(argv, "--strict-mcp-config") ||
		!strings.Contains(argv, `"skillOverrides":{"feishu":"off"}`) {
		t.Fatalf("argv with the host hidden:\n%s", argv)
	}

	if code := r.do("PUT", "/v1/device-settings", protocol.DeviceSettings{HostExtensions: true}, nil); code != 200 {
		t.Fatalf("switch on: %d", code)
	}
	var got protocol.DeviceSettings
	if r.do("GET", "/v1/device-settings", nil, &got); !got.HostExtensions {
		t.Fatalf("settings %+v", got)
	}
	if argv := run("x2"); !strings.Contains(argv, "--plugin-dir") || strings.Contains(argv, "--strict-mcp-config") || strings.Contains(argv, "skillOverrides") {
		t.Fatalf("argv with the host allowed:\n%s", argv)
	}
}
