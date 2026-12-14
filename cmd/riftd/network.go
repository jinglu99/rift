//go:build !rifttest

package main

import (
	"flag"

	"rift/internal/tailnet"
)

// networkFlag returns no network until the tsnet implementation lands; riftd then runs local-only.
func networkFlag(*flag.FlagSet) func(stateDir string) tailnet.Network {
	return func(string) tailnet.Network { return nil }
}
