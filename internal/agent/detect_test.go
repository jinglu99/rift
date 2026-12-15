package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLIVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if tc.script != "" {
				if err := os.WriteFile(filepath.Join(dir, "fakecli"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			v, found := CLIVersion(ctx, filepath.Join(dir, "fakecli"))
			if v != tc.wantVersion || found != tc.wantFound {
				t.Fatalf("got (%q, %v), want (%q, %v)", v, found, tc.wantVersion, tc.wantFound)
			}
		})
	}
}

// A killed CLI can leave a child that still holds the output open; waiting for it would defeat the limit.
func TestCLIVersionDoesNotWaitForTheCLIsChildren(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fakecli"), []byte("#!/bin/sh\nsleep 30; echo 3.0.1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	v, found := CLIVersion(context.Background(), filepath.Join(dir, "fakecli"))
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
