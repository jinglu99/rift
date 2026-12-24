//go:build rifttest

package main

import (
	"os"

	"rift/internal/server/tsapi"
)

// tailscale reads the OAuth client from the environment, in test builds only (decision 0157).
func tailscale() *tsapi.Client {
	id, secret := os.Getenv("TS_OAUTH_CLIENT_ID"), os.Getenv("TS_OAUTH_CLIENT_SECRET")
	if id == "" || secret == "" {
		return nil
	}
	base := os.Getenv("TS_API_URL")
	if base == "" {
		base = tsapi.DefaultBase
	}
	return tsapi.New(base, id, secret, nil)
}
