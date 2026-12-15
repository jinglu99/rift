//go:build android

package riftbind

// Android denies netlink, /proc/net and /etc/resolv.conf to apps; this supplies interfaces, DNS and CA roots.
import _ "tailscale.com/feature/androidbin"
