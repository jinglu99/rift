//go:build !rifttest

package main

import (
	"flag"

	"rift/internal/tailnet"
	"rift/internal/tailnet/ts"
)

func networkFlag(*flag.FlagSet) func(stateDir string) tailnet.Network {
	return func(state string) tailnet.Network { return ts.New(state) }
}
