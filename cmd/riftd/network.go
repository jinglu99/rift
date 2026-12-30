//go:build !rifttest

package main

import (
	"flag"
	"time"

	"rift/internal/agentinstall"

	"rift/internal/tailnet"
)

// networkFlag gives no tailnet: Tailscale is off until it is redesigned (decision 0157). To turn it back on, return
// ts.New from internal/tailnet/ts here, in mobile/native/riftbind and in cmd/rift-server/tailscale.go.
func networkFlag(*flag.FlagSet) func(stateDir string) tailnet.Network { return nil }

func refreshFlag(*flag.FlagSet) *time.Duration { return new(time.Duration) }

func readWaitFlag(*flag.FlagSet) *time.Duration { return new(time.Duration) }

func installFlag(*flag.FlagSet) func() agentinstall.Options {
	return func() agentinstall.Options {
		return agentinstall.Options{Scripts: agentinstall.Official, Redirects: agentinstall.OfficialRedirects, Commands: agentinstall.Commands, Unsupported: agentinstall.CPUProblem}
	}
}
