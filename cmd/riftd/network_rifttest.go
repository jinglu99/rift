//go:build rifttest

package main

import (
	"flag"
	"os"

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
