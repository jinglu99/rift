#!/bin/bash
# rehearse16.sh <0.1.9 test zip> <folder with the fake claude> : the install script in a home of its own; launchctl and
# open are stand-ins. The new packages are in pkg/ next to this script.
[ -f "${1:-}" ] && [ -x "${2:-}/claude" ] || { echo "usage: $0 <0.1.9 test zip> <fakes folder>"; exit 1; }
OLD=$(cd "$(dirname "$1")" && pwd)/$(basename "$1"); FAKES=$(cd "$2" && pwd)
export LC_ALL=en_US.UTF-8
T=/tmp/rn0110b; K=$(cd "$(dirname "$0")" && pwd); export REAL=$T
rm -rf $T/home $T/apps $T/bin; mkdir -p $T/home/Library/LaunchAgents $T/apps $T/bin
ditto -x -k "$OLD" $T/apps || exit 1
A="$T/apps/Rift 测试版.app"; : > $T/home/Library/LaunchAgents/dev.rift.riftd.test.plist
cat > $T/bin/launchctl <<X
#!/bin/bash
echo "launchctl \$*" >> $T/calls
case \$1 in
bootout) pkill -f "$A/Contents/Resources/riftd up"; exit 0;;
bootstrap) env -i HOME=$T/home USER=t PATH=$FAKES:/usr/bin:/bin "$A/Contents/Resources/riftd" up >> $T/riftd.log 2>&1 < /dev/null & exit 0;;
esac
X
cat > $T/bin/open <<X
#!/bin/bash
echo "open \$*" >> $T/calls
bash -c 'exec -a "\$0" sleep 600' "$A/Contents/MacOS/Rift" > /dev/null 2>&1 < /dev/null &
X
chmod +x $T/bin/*; : > $T/calls
export HOME=$T/home PATH=$T/bin:/usr/bin:/bin:/usr/sbin:/sbin RIFT_APP_PATH="$A" RIFT_SETTLE=1
c() { curl -s -m 5 --unix-socket $T/home/.rift-test/riftd.sock "$@"; }
state() { printf '%s | 提交 %s | 任务 %s 个 | 数据库 %s\n' "$1" "$(strings - "$A/Contents/Resources/riftd" | grep -o 'vcs.revision=[0-9a-f]\{8\}' | head -1)" "$(c http://r/v1/tasks | grep -o '"id":"t_' | wc -l | tr -d ' ')" "$(sqlite3 "file:$T/home/.rift-test/riftd.db?mode=ro" 'PRAGMA user_version')"; }
talk() { c -X POST http://r/v1/tasks -H 'Content-Type: application/json' -d "{\"chat\":true,\"agent\":\"claude-code\",\"permission_mode\":\"ask\",\"prompt\":\"$1\",\"client_msg_id\":\"$1\"}" | cut -c1-90; echo; sleep 3; }
launchctl bootstrap; open; sleep 4; talk before; state 安装前
echo "--- 安装"; bash $K/install.sh; state 安装后; talk after; state 又聊一句
echo "--- 退回"; bash $K/install.sh 退回; state 退回后
echo "--- 再装"; bash $K/install.sh; talk after2; state 再装后
echo "--- 连数据退回"; bash $K/install.sh 连数据退回; state 连数据退回后
echo "--- 包坏了"; cp $K/pkg/rift-0.1.10-test-macos-arm64.zip $T/bad.zip; echo x >> $T/bad.zip; RIFT_ZIP=$T/bad.zip bash $K/install.sh; state 包坏了以后
pkill -f "$A/Contents"; sort $T/calls | uniq -c
