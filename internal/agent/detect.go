package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultVersionTimeout = 5 * time.Second

// CLIVersion runs `<bin> --version` and returns the first version-looking field.
// The caller's deadline wins; without one it gives up after defaultVersionTimeout.
func CLIVersion(ctx context.Context, bin string) (string, bool) {
	path, err := LookPath(bin)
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

// LookPath finds bin on PATH, then in ~/.local/bin: the service's PATH is fixed when it is registered and may lack
// the directory the official installers use (decision 0095).
func LookPath(bin string) (string, error) {
	path, err := exec.LookPath(bin)
	if err == nil || strings.ContainsRune(bin, os.PathSeparator) {
		return path, err
	}
	home := os.Getenv("HOME")
	if home == "" {
		return "", err
	}
	local := filepath.Join(home, ".local", "bin", bin)
	if st, serr := os.Stat(local); serr == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
		return local, nil
	}
	return "", errors.Join(err, errors.New(local+" not found"))
}
