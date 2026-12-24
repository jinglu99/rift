package update

import "rift/internal/protocol"

// Asset names the package of a release that replaces the riftd installed as managedBy says; "" when none does.
func Asset(managedBy, goos, goarch, version string) string {
	platform := goos + "-" + goarch
	switch managedBy {
	case protocol.ManagedByDesktop:
		if platform == "darwin-arm64" {
			return "rift-" + version + "-macos-arm64.zip"
		}
	case protocol.ManagedByScript:
		switch platform {
		case "linux-amd64", "linux-arm64", "darwin-arm64":
			return "riftd-" + platform
		}
	}
	return ""
}

// PhoneAsset names the Android app of a release.
func PhoneAsset(version string) string { return "rift-" + version + "-android-arm64.apk" }
