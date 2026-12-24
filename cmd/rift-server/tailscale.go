//go:build !rifttest

package main

import (
	"log"
	"os"

	"rift/internal/server/tsapi"
)

// tailscale is nil: Tailscale is off until it is redesigned (decision 0157), even where credentials are still set.
func tailscale() *tsapi.Client {
	if os.Getenv("TS_OAUTH_CLIENT_ID") != "" {
		log.Printf("这个版本已停用 Tailscale，忽略 TS_OAUTH_CLIENT_ID 等配置，设备之间经服务端中转")
	}
	return nil
}
