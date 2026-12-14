//go:build rifttest

package main

import (
	"flag"

	"rift/internal/tailnet"
	"rift/internal/tailnet/fake"
)

// networkFlag adds --fake-tailnet, available only in test builds (decision 0014).
func networkFlag(fs *flag.FlagSet) func(stateDir string) tailnet.Network {
	dir := fs.String("fake-tailnet", "", "shared directory of the fake tailnet (test builds only)")
	return func(state string) tailnet.Network {
		if *dir == "" {
			return nil
		}
		return fake.New(*dir, state)
	}
}
