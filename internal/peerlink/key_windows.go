//go:build windows

package peerlink

import "os"

func checkKeyPermissions(os.FileInfo) error { return nil }
