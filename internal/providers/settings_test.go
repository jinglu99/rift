package providers

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestSettingsStartAllowedAndKeepWhatWasTurnedOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := OpenSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing was ever turned off: this device forwards for the others and lets them open terminals (decision 0111).
	if !s.RelayAllowed("p_1") || !s.RemoteTerminal() {
		t.Fatal("a device with no settings file must be allowed everything")
	}
	off := false
	err = s.Set(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_1": false, "p_2": true}, RemoteTerminal: &off})
	if err != nil {
		t.Fatal(err)
	}
	if s.RelayAllowed("p_1") || !s.RelayAllowed("p_2") || !s.RelayAllowed("p_3") || s.RemoteTerminal() {
		t.Fatalf("after turning off: p_1=%v p_2=%v p_3=%v terminal=%v", s.RelayAllowed("p_1"), s.RelayAllowed("p_2"), s.RelayAllowed("p_3"), s.RemoteTerminal())
	}
	// Being allowed is the default and is not written down.
	b, err := os.ReadFile(path)
	if err != nil || string(b) != `{"relay_providers":{"p_1":false},"remote_terminal":false}` {
		t.Fatalf("file = %s %v", b, err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("file mode: %v %v", fi, err)
		}
	}
	again, err := OpenSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Get(); err != nil || len(got.RelayProviders) != 1 || got.RelayProviders["p_1"] || got.RemoteTerminal == nil || *got.RemoteTerminal {
		t.Fatalf("reopened = %+v %v", got, err)
	}
	if again.RelayAllowed("p_1") || again.RemoteTerminal() {
		t.Fatal("a restart forgot what was turned off")
	}
	if err := again.Set(protocol.DeviceSettings{}); err != nil {
		t.Fatal(err)
	}
	if !again.RelayAllowed("p_1") || !again.RemoteTerminal() {
		t.Fatal("saving nothing turned on did not turn everything back on")
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != "{}" {
		t.Fatalf("file after turning everything back on = %s", b)
	}
	// Saying "on" in as many words changes nothing and is not kept either.
	on := true
	if err := again.Set(protocol.DeviceSettings{RelayProviders: map[string]bool{"p_1": true}, RemoteTerminal: &on}); err != nil {
		t.Fatal(err)
	}
	if !again.RelayAllowed("p_1") || !again.RemoteTerminal() {
		t.Fatal("saying on turned something off")
	}
	if b, _ := os.ReadFile(path); string(b) != "{}" {
		t.Fatalf("file after saying on = %s", b)
	}
}

// A file that cannot be read must not silently turn back on what the owner switched off here.
func TestSettingsRefusals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device-settings.json")
	for _, body := range []string{`{"remote_terminal": "no"}`, `{"relay_providers": {"p_1": "no"}}`, `{"relay_providers": [false]}`, `{`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenSettings(path); err == nil {
			t.Fatalf("%s was accepted", body)
		}
	}
	fresh := filepath.Join(t.TempDir(), "device-settings.json")
	s, err := OpenSettings(fresh)
	if err != nil {
		t.Fatal(err)
	}
	many := map[string]bool{}
	for i := 0; i < 201; i++ {
		many[fmt.Sprintf("p_%d", i)] = false
	}
	for name, d := range map[string]protocol.DeviceSettings{
		"an endless provider id":                   {RelayProviders: map[string]bool{strings.Repeat("p", 65): false}},
		"more entries than there can be providers": {RelayProviders: many},
	} {
		if err := s.Set(d); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("a refused save left a file: %v", err)
	}
}

// A directory that will not take the file is an error, not a silent in-memory change.
func TestSettingsWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not stop this user")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSettings(filepath.Join(dir, "sub", "device-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(protocol.DeviceSettings{}); err == nil {
		t.Fatal("a file that could not be written was accepted")
	}
}

// A file this user cannot read is an error: going on as if nothing was ever turned off would switch it back on.
func TestSettingsUnreadableFile(t *testing.T) {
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
	if _, err := OpenSettings(path); err == nil {
		t.Fatal("an unreadable file was taken for one where nothing is turned off")
	}
}
