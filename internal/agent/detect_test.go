package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLIVersion(t *testing.T) {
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
