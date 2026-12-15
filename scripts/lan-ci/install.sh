#!/usr/bin/env bash
# Installs or updates the e2e queue on the LAN test Mac (decision 0074): copies lan-ci.sh and runs its
# worker as a launchd agent in the logged-in GUI session, since the packaged app opens windows.
set -euo pipefail

host="${RIFT_E2E_HOST:-jinglu@192.168.2.6}"
key="${RIFT_E2E_KEY:-$HOME/.ssh/id_rsa}"
ssh_cmd=(ssh -i "$key" -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=10 "$host")
label="dev.rift.lan-ci"

"${ssh_cmd[@]}" 'mkdir -p ~/rift-e2e/ci/bin && cat > ~/rift-e2e/ci/bin/lan-ci.sh.new && chmod +x ~/rift-e2e/ci/bin/lan-ci.sh.new && mv ~/rift-e2e/ci/bin/lan-ci.sh.new ~/rift-e2e/ci/bin/lan-ci.sh' \
  <"$(dirname "$0")/lan-ci.sh"

"${ssh_cmd[@]}" "bash -s" <<EOF
set -euo pipefail
plist="\$HOME/Library/LaunchAgents/$label.plist"
cat > "\$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>$label</string>
	<key>ProgramArguments</key>
	<array><string>/bin/bash</string><string>\$HOME/rift-e2e/ci/bin/lan-ci.sh</string><string>worker</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
	<key>StandardOutPath</key><string>\$HOME/rift-e2e/ci/worker.log</string>
	<key>StandardErrorPath</key><string>\$HOME/rift-e2e/ci/worker.log</string>
</dict>
</plist>
PLIST
domain="gui/\$(id -u)"
# Restarting only between jobs is not possible here; a running job is marked failed by the new worker.
launchctl bootout "\$domain/$label" 2>/dev/null || true
launchctl bootstrap "\$domain" "\$plist"
launchctl print "\$domain/$label" | grep -E '^\s*state = '
EOF
echo "测试 Mac 上的 e2e 队列已安装：$host"
