//go:build rifttest

package main

import (
	"crypto/tls"
	"flag"
	"net/http"
	"os"
	"time"

	"rift/internal/agentinstall"
	"rift/internal/protocol"

	"rift/internal/tailnet"
	"rift/internal/tailnet/fake"
)

// networkFlag adds --fake-tailnet, available only in test builds (decision 0014).
func networkFlag(fs *flag.FlagSet) func(stateDir string) tailnet.Network {
	// The env var lets install.sh tests reach the fake tailnet without test-only arguments.
	dir := fs.String("fake-tailnet", os.Getenv("RIFT_FAKE_TAILNET"), "shared directory of the fake tailnet (test builds only)")
	return func(state string) tailnet.Network {
		if *dir == "" {
			return nil
		}
		return fake.New(*dir, state)
	}
}

// refreshFlag adds --trust-refresh so tests need not wait a minute for a share or removal to arrive.
func refreshFlag(fs *flag.FlagSet) *time.Duration {
	return fs.Duration("trust-refresh", 0, "how often to fetch the trust snapshot (test builds only)")
}

// readWaitFlag adds --read-wait so tests need not wait ten minutes for what was read to go from the board.
func readWaitFlag(fs *flag.FlagSet) *time.Duration {
	return fs.Duration("read-wait", 0, "how long after it was read a result goes from the board (test builds only)")
}

// installFlag adds --install-from so tests install from a local HTTPS server instead of the official scripts.
func installFlag(fs *flag.FlagSet) func() agentinstall.Options {
	base := fs.String("install-from", "", "base address of fake agent install scripts (test builds only)")
	return func() agentinstall.Options {
		opt := agentinstall.Options{Scripts: agentinstall.Official, Redirects: agentinstall.OfficialRedirects, Commands: agentinstall.Commands, Unsupported: agentinstall.CPUProblem}
		if *base != "" {
			opt.Scripts = map[protocol.AgentKind]string{
				protocol.AgentClaudeCode:  *base + "/claude.sh",
				protocol.AgentAntigravity: *base + "/agy.sh",
			}
			// The fake script server's certificate is self-signed.
			opt.HTTP = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		}
		return opt
	}
}
