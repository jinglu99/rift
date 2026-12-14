package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.script != "" {
				if err := os.WriteFile(filepath.Join(dir, "fakecli"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", dir)
			v, found := CLIVersion(context.Background(), "fakecli")
			if v != tc.wantVersion || found != tc.wantFound {
				t.Fatalf("got (%q, %v), want (%q, %v)", v, found, tc.wantVersion, tc.wantFound)
			}
		})
	}
}
