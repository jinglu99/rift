package update

import (
	"testing"

	"rift/internal/protocol"
)

func TestAsset(t *testing.T) {
	for _, c := range []struct{ managedBy, goos, goarch, want string }{
		{protocol.ManagedByDesktop, "darwin", "arm64", "rift-0.1.5-macos-arm64.zip"},
		{protocol.ManagedByScript, "linux", "amd64", "riftd-linux-amd64"},
		{protocol.ManagedByScript, "linux", "arm64", "riftd-linux-arm64"},
		{protocol.ManagedByScript, "darwin", "arm64", "riftd-darwin-arm64"},
		{protocol.ManagedByScript, "darwin", "amd64", ""},
		{protocol.ManagedByDesktop, "linux", "amd64", ""},
		{protocol.ManagedByDesktop, "darwin", "amd64", ""},
		{protocol.ManagedByManual, "linux", "amd64", ""},
		{protocol.ManagedByManual, "darwin", "arm64", ""},
	} {
		if got := Asset(c.managedBy, c.goos, c.goarch, "0.1.5"); got != c.want {
			t.Errorf("Asset(%s, %s, %s) = %q, want %q", c.managedBy, c.goos, c.goarch, got, c.want)
		}
	}
}
