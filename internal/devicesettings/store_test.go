package devicesettings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func ptr(b bool) *bool { return &b }

func TestStartsAtTheDefaults(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "device-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Nothing was ever changed: forwarding and terminals are allowed, what the agents installed here is not loaded.
	if !s.RelayAllowed("p_1") || !s.RemoteTerminal() || s.HostAllowed(protocol.AgentClaudeCode) {
		t.Fatal("a device with no settings file must start at the defaults")
	}
	got := s.Get()
	if got.HostExtensions == nil || *got.HostExtensions || got.RelayProviders != nil || got.RemoteTerminal != nil {
		t.Fatalf("Get = %+v", got)
	}
}

// Each settings section sends only its own field; the others must survive it (decision 0116).
func TestUpdateChangesOnlyWhatItNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	s.Changed = func() { changes++ }
	file := func(want string) {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Fatalf("file = %s %v, want %s", b, err, want)
		}
	}
	if _, err := s.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_1": false, "p_2": true}, RemoteTerminal: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	file(`{"relay_providers":{"p_1":false},"remote_terminal":false}`)
	got, err := s.Update(protocol.DeviceSettings{HostExtensions: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if !s.HostAllowed(protocol.AgentClaudeCode) || s.RelayAllowed("p_1") || s.RemoteTerminal() || !*got.HostExtensions || got.RelayProviders["p_1"] {
		t.Fatalf("turning on the host's extensions changed the other switches: %+v", got)
	}
	file(`{"host_extensions":true,"host_extensions_agents":{"agy":true,"claude-code":true},"relay_providers":{"p_1":false},"remote_terminal":false}`)
	if _, err := s.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_3": false}}); err != nil {
		t.Fatal(err)
	}
	if s.RelayAllowed("p_1") || s.RelayAllowed("p_3") || !s.HostAllowed(protocol.AgentClaudeCode) {
		t.Fatal("switching off another provider turned p_1 back on or the host's extensions off")
	}
	if _, err := s.Update(protocol.DeviceSettings{}); err != nil {
		t.Fatal(err)
	}
	if s.RelayAllowed("p_1") || s.RemoteTerminal() || !s.HostAllowed(protocol.AgentClaudeCode) {
		t.Fatal("an empty change changed something")
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.RelayAllowed("p_1") || again.RelayAllowed("p_3") || again.RemoteTerminal() || !again.HostAllowed(protocol.AgentClaudeCode) {
		t.Fatal("a restart forgot the settings")
	}
	if _, err := again.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_1": true, "p_3": true}, RemoteTerminal: ptr(true), HostExtensions: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if !again.RelayAllowed("p_1") || !again.RemoteTerminal() || again.HostAllowed(protocol.AgentClaudeCode) {
		t.Fatal("turning everything back to the defaults did not")
	}
	// The defaults are not written down.
	file(`{}`)
	if changes != 4 {
		t.Fatalf("Changed ran %d times, want 4", changes)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("file mode: %v %v", fi, err)
		}
	}
}

// A file that cannot be read must not silently turn back on what the owner switched off here.
func TestRefusals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	for _, body := range []string{`{"remote_terminal": "no"}`, `{"relay_providers": {"p_1": "no"}}`, `{"relay_providers": [false]}`, `{"host_extensions": "yes"}`, `{`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path); err == nil {
			t.Fatalf("%s was accepted", body)
		}
	}
	fresh := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(fresh)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	s.Changed = func() { called = true }
	many := map[string]bool{}
	for i := 0; i < 201; i++ {
		many[fmt.Sprintf("p_%d", i)] = false
	}
	for name, d := range map[string]protocol.DeviceSettings{
		"an endless provider id":                   {RelayProviders: map[string]bool{strings.Repeat("p", 65): false}},
		"more entries than there can be providers": {RelayProviders: many},
	} {
		var ve *ValidationError
		if _, err := s.Update(d); err == nil || !errors.As(err, &ve) {
			t.Fatalf("%s = %v, want a ValidationError", name, err)
		}
	}
	// Many changes that each fit still cannot add up to more than there can be providers.
	for i := 0; i < 200; i++ {
		if _, err := s.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{fmt.Sprintf("p_%d", i): false}}); err != nil {
			t.Fatal(err)
		}
	}
	called = false
	if _, err := s.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_200": false}}); err == nil {
		t.Fatal("the 201st switched-off provider was accepted")
	}
	if called || !s.RelayAllowed("p_200") {
		t.Fatal("a refused change was applied")
	}
}

// A directory that will not take the file is an error, not a silent in-memory change.
func TestWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not stop this user")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "sub", "device-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemoteTerminal: ptr(false)}); err == nil {
		t.Fatal("a file that could not be written was accepted")
	}
	if !s.RemoteTerminal() {
		t.Fatal("a change that was not saved took effect")
	}
}

// A file this user cannot read is an error: going on as if nothing was ever turned off would switch it back on.
func TestUnreadableFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not stop this user")
	}
	path := filepath.Join(t.TempDir(), "device-settings.json")
	if err := os.WriteFile(path, []byte(`{"remote_terminal":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("an unreadable file was taken for one where nothing is turned off")
	}
}

func TestHostSwitchPerAgent(t *testing.T) {
	cc, ag := protocol.AgentClaudeCode, protocol.AgentAntigravity
	path := filepath.Join(t.TempDir(), "device-settings.json")
	// A file from before decision 0123 had one switch for both agents.
	if err := os.WriteFile(path, []byte(`{"host_extensions":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.HostAllowed(cc) || !s.HostAllowed(ag) {
		t.Fatal("the old switch must stay on for both agents")
	}
	got, err := s.Update(protocol.DeviceSettings{HostExtensionsAgents: map[protocol.AgentKind]bool{ag: false}})
	if err != nil {
		t.Fatal(err)
	}
	if !s.HostAllowed(cc) || s.HostAllowed(ag) || !got.HostExtensionsAgents[cc] || got.HostExtensionsAgents[ag] || !*got.HostExtensions {
		t.Fatalf("after turning agy off: %+v", got)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.HostAllowed(cc) || again.HostAllowed(ag) {
		t.Fatal("per-agent switch not kept")
	}
	// An older client's single switch sets every agent.
	if _, err := again.Update(protocol.DeviceSettings{HostExtensions: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if again.HostAllowed(cc) || again.HostAllowed(ag) || *again.Get().HostExtensions {
		t.Fatalf("old switch off: %+v", again.Get())
	}
	if _, err := again.Update(protocol.DeviceSettings{HostExtensionsAgents: map[protocol.AgentKind]bool{"codex": true}}); err == nil {
		t.Fatal("unknown agent accepted")
	}
}

func TestRemotePortsSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil || !s.RemotePorts() {
		t.Fatalf("default: %v", err)
	}
	// Whoever is told of a change reads the settings to see what it was.
	var told []bool
	s.Changed = func() { told = append(told, s.RemotePorts()) }
	defer func() {
		if len(told) != 3 || told[0] || told[1] || !told[2] {
			t.Errorf("told %v", told)
		}
	}()
	if got, err := s.Update(protocol.DeviceSettings{RemotePorts: ptr(false)}); err != nil || got.RemotePorts == nil || *got.RemotePorts {
		t.Fatalf("off = %+v %v", got, err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemoteTerminal: ptr(false)}); err != nil || s.RemotePorts() {
		t.Fatalf("another switch turned it back on: %v", err)
	}
	if again, err := Open(path); err != nil || again.RemotePorts() || again.RemoteTerminal() {
		t.Fatalf("a restart forgot it: %v", err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemotePorts: ptr(true)}); err != nil || !s.RemotePorts() || s.RemoteTerminal() {
		t.Fatalf("on again: %v", err)
	}
}

func TestAutoUpdateSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil || !s.AutoUpdate() {
		t.Fatalf("default: %v", err)
	}
	if got, err := s.Update(protocol.DeviceSettings{AutoUpdate: ptr(false)}); err != nil || got.AutoUpdate == nil || *got.AutoUpdate {
		t.Fatalf("off = %+v %v", got, err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemoteTerminal: ptr(false)}); err != nil || s.AutoUpdate() {
		t.Fatalf("another switch turned it back on: %v", err)
	}
	if again, err := Open(path); err != nil || again.AutoUpdate() {
		t.Fatalf("a restart forgot it: %v", err)
	}
	if _, err := s.Update(protocol.DeviceSettings{AutoUpdate: ptr(true)}); err != nil || !s.AutoUpdate() {
		t.Fatalf("on again: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "auto_update") {
		t.Fatalf("the default is written down: %s %v", b, err)
	}
}

func TestMemoryDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil || len(s.MemoryDevices()) != 0 {
		t.Fatalf("default %v, %v", s.MemoryDevices(), err)
	}
	set := func(ids ...string) error {
		_, err := s.Update(protocol.DeviceSettings{MemoryDevices: &ids})
		return err
	}
	if err := set("d_1", "d_2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(protocol.DeviceSettings{Memory: ptr(false)}); err != nil || len(s.MemoryDevices()) != 2 {
		t.Errorf("another change dropped them: %v, %v", s.MemoryDevices(), err)
	}
	if err := set(""); err == nil {
		t.Error("took a device without an id")
	}
	if again, err := Open(path); err != nil || len(again.MemoryDevices()) != 2 {
		t.Errorf("a restart forgot them: %v", err)
	}
	if err := set(); err != nil || len(s.MemoryDevices()) != 0 {
		t.Errorf("none = %v, %v", s.MemoryDevices(), err)
	}
}

func TestMemorySwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil || !s.Memory() {
		t.Fatalf("default: %v", err)
	}
	if got, err := s.Update(protocol.DeviceSettings{Memory: ptr(false)}); err != nil || got.Memory == nil || *got.Memory || s.Memory() {
		t.Fatalf("off = %+v %v", got, err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemotePorts: ptr(false)}); err != nil || s.Memory() {
		t.Fatalf("another switch turned it back on: %v", err)
	}
	if again, err := Open(path); err != nil || again.Memory() {
		t.Fatalf("a restart forgot it: %v", err)
	}
	if _, err := s.Update(protocol.DeviceSettings{Memory: ptr(true)}); err != nil || !s.Memory() || s.RemotePorts() {
		t.Fatalf("on again: %v", err)
	}
}

func TestProxiesPerSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	custom := func(u string) protocol.ProxySetting {
		return protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: u}
	}
	put := func(source string, p protocol.ProxySetting) protocol.DeviceSettings {
		t.Helper()
		got, err := s.Update(protocol.DeviceSettings{Proxies: map[string]protocol.ProxySetting{source: p}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := s.Get(); got.Proxies == nil || len(got.Proxies) != 0 {
		t.Fatalf("a riftd that has proxies says so before there are any: %+v", got.Proxies)
	}
	put("p_1", custom("socks5://me:s3cret@10.0.0.2:1080"))
	put("agent:agy", protocol.ProxySetting{Mode: protocol.ProxyNone})
	got := put("agent:claude-code", custom("127.0.0.1:7890"))
	want := map[string]protocol.ProxySetting{
		"p_1":               {Mode: protocol.ProxyCustom, URL: "socks5://me@10.0.0.2:1080", HasPassword: true},
		"agent:agy":         {Mode: protocol.ProxyNone},
		"agent:claude-code": {Mode: protocol.ProxyCustom, URL: "http://127.0.0.1:7890"},
	}
	if fmt.Sprint(got.Proxies) != fmt.Sprint(want) {
		t.Fatalf("read back %+v, want %+v", got.Proxies, want)
	}
	// Another setting leaves them be, and so does starting again.
	if _, err := s.Update(protocol.DeviceSettings{RemoteTerminal: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if u := s.Proxy("p_1").URL; u != "socks5://me:s3cret@10.0.0.2:1080" {
		t.Fatalf("kept %q", u)
	}
	// The form knows no password: the same address keeps it, another one must not get it.
	put("p_1", custom("socks5://me@10.0.0.2:1080"))
	if u := s.Proxy("p_1").URL; u != "socks5://me:s3cret@10.0.0.2:1080" {
		t.Fatalf("saving the same address lost the password: %q", u)
	}
	if d, err := s.DraftProxy("p_1", custom("socks5://me@10.0.0.2:1080")); err != nil || d.URL != "socks5://me:s3cret@10.0.0.2:1080" {
		t.Fatalf("draft = %+v %v", d, err)
	}
	put("p_1", custom("socks5://me@10.0.0.3:1080"))
	if u := s.Proxy("p_1").URL; u != "socks5://me@10.0.0.3:1080" {
		t.Fatalf("another address: %q", u)
	}
	if err := s.MoveProxy("p_1", "p_2"); err != nil || s.Proxy("p_1").Mode != "" || s.Proxy("p_2").URL == "" {
		t.Fatalf("moved: %v %+v", err, s.Get().Proxies)
	}
	if err := s.MoveProxy("p_2", ""); err != nil {
		t.Fatal(err)
	}
	put("agent:agy", protocol.ProxySetting{Mode: protocol.ProxyFollow})
	if got := s.Get().Proxies; len(got) != 1 {
		t.Fatalf("following the environment is the default, not kept: %+v", got)
	}
	for source, p := range map[string]protocol.ProxySetting{
		"agent:nobody": {Mode: protocol.ProxyNone}, "../x": {Mode: protocol.ProxyNone}, "p_1": {Mode: "maybe"}, "p_3": custom("ftp://u:s3cret@h:1"),
	} {
		_, err := s.Update(protocol.DeviceSettings{Proxies: map[string]protocol.ProxySetting{source: p}})
		var ve *ValidationError
		if !errors.As(err, &ve) || strings.Contains(ve.Msg, "s3cret") {
			t.Errorf("%s %+v: %v", source, p, err)
		}
	}
}

func TestOwnTools(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	set := func(ts ...protocol.OwnTool) error {
		_, err := s.Update(protocol.DeviceSettings{Tools: &ts})
		return err
	}
	if err := set(protocol.OwnTool{Name: "  公司  内网 ", Note: "在公司"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(protocol.DeviceSettings{}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(p)
	if err != nil || len(again.OwnTools()) != 1 || again.OwnTools()[0] != (protocol.OwnTool{Name: "公司 内网", Note: "在公司"}) {
		t.Fatalf("%+v %v", again.OwnTools(), err)
	}
	for _, bad := range [][]protocol.OwnTool{{{Name: " "}}, {{Name: strings.Repeat("长", 41)}}, {{Name: "a", Note: strings.Repeat("长", 201)}}, {{Name: "a"}, {Name: "A"}}, make([]protocol.OwnTool, 51)} {
		if err := set(bad...); err == nil {
			t.Errorf("took %+v", bad)
		}
	}
	if err := set(); err != nil || s.OwnTools() != nil {
		t.Errorf("%v %v", err, s.OwnTools())
	}
}

func TestKeepAwakeSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	open := func() *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.CanKeepAwake = true
		return s
	}
	s := open()
	if got := s.Get().KeepAwake; s.KeepAwake() || got == nil || *got {
		t.Fatalf("default = %v", got)
	}
	if got, err := s.Update(protocol.DeviceSettings{KeepAwake: ptr(true)}); err != nil || got.KeepAwake == nil || !*got.KeepAwake || !s.KeepAwake() {
		t.Fatalf("on = %+v %v", got, err)
	}
	if _, err := s.Update(protocol.DeviceSettings{RemotePorts: ptr(false)}); err != nil || !s.KeepAwake() {
		t.Fatalf("another switch turned it off: %v", err)
	}
	if !open().KeepAwake() {
		t.Fatal("a restart forgot it")
	}
	if got, err := s.Update(protocol.DeviceSettings{KeepAwake: ptr(false)}); err != nil || got.KeepAwake == nil || *got.KeepAwake || s.KeepAwake() {
		t.Fatalf("off again = %+v %v", got, err)
	}
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "keep_awake") {
		t.Fatalf("the default is written down: %s %v", b, err)
	}
}

func TestKeepAwakeWhereItCannot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	if err := os.WriteFile(path, []byte(`{"keep_awake":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get().KeepAwake; got != nil || s.KeepAwake() {
		t.Fatalf("offered where it cannot be: %v", *got)
	}
	var refused *ValidationError
	if _, err := s.Update(protocol.DeviceSettings{KeepAwake: ptr(true)}); !errors.As(err, &refused) {
		t.Fatalf("on = %v", err)
	}
}
