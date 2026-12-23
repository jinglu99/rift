package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLIVersion(t *testing.T) {
	cases := []struct {
		name, script string
		wantVersion  string
		wantFound    bool
	}{
		{"version after name", "echo 'claude 2.1.336 (Claude Code)'", "2.1.336", true},
		{"bare version", "echo 1.5.30", "1.5.30", true},
		{"no numeric field", "echo dev-build", "dev-build", true},
		{"version command fails", "exit 1", "", true},
		{"not installed", "", "", false},
		// macOS scans each new executable on first exec; under a loaded test run that exceeds the default timeout.
		{"slow start within caller deadline", "sleep 6; echo 3.0.1", "3.0.1", true},
	}
	bins := make([]string, len(cases))
	for i, tc := range cases {
		bins[i] = fakeCLI(t, tc.script)
	}
	t.Parallel()
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			v, found := CLIVersion(ctx, bins[i])
			if v != tc.wantVersion || found != tc.wantFound {
				t.Fatalf("got (%q, %v), want (%q, %v)", v, found, tc.wantVersion, tc.wantFound)
			}
		})
	}
}

// fakeCLI writes a script running body, or nothing when body is empty, and returns its path. Call it
// before t.Parallel: Linux refuses to run a file that a process forked meanwhile still holds open for
// writing ("text file busy", golang/go#22315), and parallel tests here start processes.
func fakeCLI(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fakecli")
	if body != "" {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

// A killed CLI can leave a child that still holds the output open; waiting for it would defeat the limit.
func TestCLIVersionDoesNotWaitForTheCLIsChildren(t *testing.T) {
	bin := fakeCLI(t, "sleep 30; echo 3.0.1")
	t.Parallel()
	start := time.Now()
	v, found := CLIVersion(context.Background(), bin)
	if v != "" || !found {
		t.Fatalf("got (%q, %v), want (\"\", true)", v, found)
	}
	if took := time.Since(start); took > defaultVersionTimeout+10*time.Second {
		t.Fatalf("gave up after %v, the limit is %v", took, defaultVersionTimeout)
	}
}

func TestRefusedErrorCarriesTheAgentsReason(t *testing.T) {
	if got := (&RefusedError{Msg: "unknown request"}).Error(); got != "unknown request" {
		t.Fatalf("RefusedError.Error() = %q", got)
	}
}

func TestLookPathFallsBackToLocalBin(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rift-fake-cli"), []byte("#!/bin/sh\necho 9.1.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rift-not-exec"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", home)

	got, err := LookPath("rift-fake-cli")
	if err != nil || got != filepath.Join(bin, "rift-fake-cli") {
		t.Fatalf("LookPath = %q, %v", got, err)
	}
	// macOS scans each new executable on first exec; under a loaded test run that exceeds the default timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if v, ok := CLIVersion(ctx, "rift-fake-cli"); !ok || v != "9.1.0" {
		t.Fatalf("CLIVersion = %q, %v", v, ok)
	}
	if _, err := LookPath("rift-not-exec"); err == nil {
		t.Fatal("a file that cannot run was found")
	}
	if _, err := LookPath("rift-missing"); err == nil {
		t.Fatal("a missing command was found")
	}
	t.Setenv("HOME", "")
	if _, err := LookPath("rift-fake-cli"); err == nil {
		t.Fatal("found without a home directory")
	}
}
