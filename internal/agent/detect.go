package agent

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// CLIVersion runs `<bin> --version` and returns the first version-looking field.
func CLIVersion(ctx context.Context, bin string) (string, bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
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
