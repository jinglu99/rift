//go:build !rifttest

package main

import (
	"flag"
	"time"

	"rift/internal/agentinstall"

	"rift/internal/tailnet"
	"rift/internal/tailnet/ts"
)

func networkFlag(*flag.FlagSet) func(stateDir string) tailnet.Network {
	return func(state string) tailnet.Network { return ts.New(state) }
}

func refreshFlag(*flag.FlagSet) *time.Duration { return new(time.Duration) }

func installFlag(*flag.FlagSet) func() agentinstall.Options {
	return func() agentinstall.Options {
		return agentinstall.Options{Scripts: agentinstall.Official, Redirects: agentinstall.OfficialRedirects, Commands: agentinstall.Commands, Unsupported: agentinstall.CPUProblem}
	}
}
