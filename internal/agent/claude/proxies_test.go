package claude

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
