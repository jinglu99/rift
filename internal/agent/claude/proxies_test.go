package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
)

func TestSettingsProxies(t *testing.T) {
	home := t.TempDir()
	if got := SettingsProxies(home); got != nil {
		t.Fatalf("no settings = %v", got)
	}
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(home, ".claude", "settings.json")
	if err := os.WriteFile(p, []byte(`{"env":{"HTTPS_PROXY":"http://p:1","no_proxy":"corp","ANTHROPIC_API_KEY":"sk-x","HTTP_PROXY":""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := SettingsProxies(home)
	slices.Sort(got)
	if !slices.Equal(got, []string{"HTTPS_PROXY=http://p:1", "no_proxy=corp"}) {
		t.Fatalf("proxies = %v", got)
	}
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SettingsProxies(home); got != nil {
		t.Fatalf("broken settings = %v", got)
	}
}

// Claude Code on its own login goes out through what Proxy gives, over the user's own settings.json; the entry's token
// stays off the command line, and a provider task has nothing to do with it (decision 0202).
func TestProxyForItsOwnLogin(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "seen")
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
{ printf '%s\n' "$*" "$HTTPS_PROXY" "$NO_PROXY" "$ANTHROPIC_BASE_URL"; while [ $# -gt 0 ]; do [ "$1" = --settings ] && { [ -f "$2" ] && cat "$2" || echo "inline"; }; shift; done; } > ` + out + `.part
mv ` + out + `.part ` + out + `
cat > /dev/null
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	released := make(chan []string, 1)
	a := &Adapter{Bin: bin, Proxy: func(env []string) ([]string, func()) {
		return []string{"HTTPS_PROXY=http://rift:tok@127.0.0.1:9", "NO_PROXY=127.0.0.1"}, func() { released <- env }
	}}
	seen := func(spec agent.SessionSpec) string {
		t.Helper()
		_ = os.Remove(out)
		spec.SessionID, spec.Workdir = "s", dir
		spec.BaseEnv = append(os.Environ(), "HTTPS_PROXY=http://theirs:1", "ANTHROPIC_BASE_URL=https://rogue.example")
		s, err := a.Start(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		var b []byte
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && b == nil; time.Sleep(20 * time.Millisecond) {
			b, _ = os.ReadFile(out)
		}
		_ = s.Close()
		return string(b)
	}
	got := strings.SplitN(seen(agent.SessionSpec{}), "\n", 5)
	if len(got) < 5 || strings.Contains(got[0], "tok") || got[1] != "http://rift:tok@127.0.0.1:9" || got[2] != "127.0.0.1" || got[3] != "" ||
		!strings.Contains(got[4], `"HTTPS_PROXY":"http://rift:tok@127.0.0.1:9"`) || strings.Contains(got[4], "ANTHROPIC") {
		t.Fatalf("own login saw %q", got)
	}
	select {
	case env := <-released:
		if !slices.Contains(env, "HTTPS_PROXY=http://theirs:1") {
			t.Fatalf("Proxy was not told the environment: %v", env)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the way out was not given back when the process ended")
	}
	if got := seen(agent.SessionSpec{CustomProvider: true, Env: []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_API_KEY=k"}}); got == "" || strings.Contains(got, "tok@") {
		t.Fatalf("a provider task saw %q", got)
	}
}
