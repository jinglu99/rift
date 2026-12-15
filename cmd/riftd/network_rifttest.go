//go:build rifttest

package main

import (
	"flag"
	"os"
	"time"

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
