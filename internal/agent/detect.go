package agent

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

const defaultVersionTimeout = 5 * time.Second

// CLIVersion runs `<bin> --version` and returns the first version-looking field.
// The caller's deadline wins; without one it gives up after defaultVersionTimeout.
func CLIVersion(ctx context.Context, bin string) (string, bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", false
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultVersionTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, path, "--version")
	// Killing the CLI does not end the wait while a child it started still holds the output open.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", true
	}
	for _, f := range strings.Fields(string(out)) {
		if f != "" && f[0] >= '0' && f[0] <= '9' {
			return f, true
		}
	}
	return strings.TrimSpace(string(out)), true
}
