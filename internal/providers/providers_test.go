package providers

import (
	"strings"
	"testing"

	"rift/internal/protocol"
)

func valid() protocol.ProviderConfig {
	return protocol.ProviderConfig{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
		Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, HomeDeviceID: "dev_a"}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		edit func(*protocol.ProviderConfig)
		want string // substring of the error; empty means valid
	}{
		{"ok", func(*protocol.ProviderConfig) {}, ""},
		{"https path kept", func(c *protocol.ProviderConfig) { c.BaseURL = "https://gw.example.com/anthropic" }, ""},
		{"loopback http api", func(c *protocol.ProviderConfig) { c.BaseURL = "http://127.0.0.1:8080" }, ""},
		{"local ollama", func(c *protocol.ProviderConfig) {
			c.Kind = protocol.ProviderLocal
			c.BaseURL = "http://localhost:11434"
		}, ""},
		{"local ipv6", func(c *protocol.ProviderConfig) { c.Kind = protocol.ProviderLocal; c.BaseURL = "http://[::1]:11434" }, ""},
		{"empty name", func(c *protocol.ProviderConfig) { c.Name = "  " }, "名称"},
		{"bad kind", func(c *protocol.ProviderConfig) { c.Kind = "native_cli" }, "类型"},
		{"no models", func(c *protocol.ProviderConfig) { c.Models = nil }, "模型"},
		{"blank model", func(c *protocol.ProviderConfig) { c.Models = []protocol.ModelInfo{{ID: " "}} }, "模型"},
		{"dup model", func(c *protocol.ProviderConfig) { c.Models = []protocol.ModelInfo{{ID: "a"}, {ID: "a"}} }, "重复"},
		{"no home", func(c *protocol.ProviderConfig) { c.HomeDeviceID = "" }, "设备"},
		{"userinfo", func(c *protocol.ProviderConfig) { c.BaseURL = "https://user:sk-123@api.example.com" }, "密钥"},
		{"query", func(c *protocol.ProviderConfig) { c.BaseURL = "https://api.example.com?key=sk-123" }, "密钥"},
		{"fragment", func(c *protocol.ProviderConfig) { c.BaseURL = "https://api.example.com#x" }, "地址"},
		{"ftp", func(c *protocol.ProviderConfig) { c.BaseURL = "ftp://api.example.com" }, "http"},
		{"no host", func(c *protocol.ProviderConfig) { c.BaseURL = "https://" }, "地址"},
		{"plain http remote", func(c *protocol.ProviderConfig) { c.BaseURL = "http://api.example.com" }, "https"},
		{"local not loopback", func(c *protocol.ProviderConfig) {
			c.Kind = protocol.ProviderLocal
			c.BaseURL = "http://192.168.1.5:11434"
		}, "本机"},
		{"local hostname trick", func(c *protocol.ProviderConfig) {
			c.Kind = protocol.ProviderLocal
			c.BaseURL = "http://localhost.evil.com"
		}, "本机"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid()
			tc.edit(&c)
			err := Validate(c)
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("Validate: %v", err)
			case tc.want != "" && err == nil:
				t.Fatalf("Validate accepted %+v", c)
			case tc.want != "" && !strings.Contains(err.Error(), tc.want):
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "sk-123") {
				t.Fatalf("error echoes the secret: %v", err)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	p := valid()
	routes := []protocol.ProviderDeviceRoute{
		{ProviderID: "p_1", DeviceID: "dev_c", Mode: protocol.RouteOff},
		{ProviderID: "p_1", DeviceID: "dev_d", Mode: protocol.RouteVia, ViaDeviceID: "dev_c"},
		{ProviderID: "p_other", DeviceID: "dev_b", Mode: protocol.RouteOff},
		{ProviderID: "p_1", DeviceID: "dev_a", Mode: protocol.RouteDirect},
	}
	cases := []struct {
		device string
		want   protocol.ProviderDeviceState
	}{
		{"dev_a", protocol.ProviderDeviceState{DeviceID: "dev_a", Mode: protocol.RouteDirect, Explicit: true}},
		{"dev_b", protocol.ProviderDeviceState{DeviceID: "dev_b", Mode: protocol.RouteVia, ViaDeviceID: "dev_a"}},
		{"dev_c", protocol.ProviderDeviceState{DeviceID: "dev_c", Mode: protocol.RouteOff, Explicit: true}},
		{"dev_d", protocol.ProviderDeviceState{DeviceID: "dev_d", Mode: protocol.RouteVia, ViaDeviceID: "dev_c", Explicit: true}},
	}
	for _, tc := range cases {
		if got := Resolve(p, routes, tc.device); got != tc.want {
			t.Errorf("Resolve(%s) = %+v, want %+v", tc.device, got, tc.want)
		}
	}
	if got := Resolve(p, nil, "dev_a"); got.Mode != protocol.RouteDirect || got.Explicit {
		t.Errorf("home device derives direct, got %+v", got)
	}
}

func TestResolveDirectDefault(t *testing.T) {
	direct := protocol.ProviderDeviceState{DeviceID: "dev_b", Mode: protocol.RouteDirect}
	via := protocol.ProviderDeviceState{DeviceID: "dev_b", Mode: protocol.RouteVia, ViaDeviceID: "dev_a"}
	for _, tc := range []struct {
		name, url string
		on        bool
		want      protocol.ProviderDeviceState
	}{
		{"new", "https://api.example.com", true, direct},
		{"from before", "https://api.example.com", false, via},
		// Another device's own loopback is not where the provider runs.
		{"new on loopback", "http://127.0.0.1:18080", true, via},
		{"new on localhost", " http://localhost:11434", true, via},
	} {
		p := valid()
		p.BaseURL, p.DirectDefault = tc.url, tc.on
		if got := Resolve(p, nil, "dev_b"); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
		off := []protocol.ProviderDeviceRoute{{ProviderID: p.ID, DeviceID: "dev_b", Mode: protocol.RouteOff}}
		if got := Resolve(p, off, "dev_b"); got.Mode != protocol.RouteOff || !got.Explicit {
			t.Errorf("%s: a choice must win, got %+v", tc.name, got)
		}
	}
}

func TestDirectKey(t *testing.T) {
	svc, _, _ := twoDevices(t)
	a, err := svc.account()
	if err != nil {
		t.Fatal(err)
	}
	p := valid()
	if _, err := directKey(a, p); err == nil {
		t.Fatal("an API provider without a key on this device must not start")
	}
	if err := a.keys.Set(p.ID, Key{Value: "sk-abc", Revision: p.KeyRevision, BaseURL: p.BaseURL}); err != nil {
		t.Fatal(err)
	}
	if k, err := directKey(a, p); err != nil || k != "sk-abc" {
		t.Fatalf("key = %q %v", k, err)
	}
	// A local model needs none; its placeholder only satisfies servers that want to see one.
	local := valid()
	local.ID, local.Kind, local.BaseURL = "p_local", protocol.ProviderLocal, "http://127.0.0.1:11434"
	if k, err := directKey(a, local); err != nil || k != localPlaceholderKey {
		t.Fatalf("local key = %q %v", k, err)
	}
}
