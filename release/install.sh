#!/bin/bash
# 在这台 Mac 上安装“Rift 测试版”（release-0.1.10）。只动测试版，不碰正式版 Rift。
#   bash 脚本            安装：先备份程序和数据，失败自动换回
#   bash 脚本 退回        换回安装前的程序，数据留着（这一版没有升级数据库，旧程序照样能用）
#   bash 脚本 连数据退回   程序和数据都换回安装前的，装完后新聊的不在里面
# 有任务在跑时会停下；加 FORCE=1 可以照样装，正在跑的任务会被打断。
set -u
export LC_ALL=en_US.UTF-8
COMMIT=填最终提交的40位编号
SHA256=填macos包的校验和
DB=27
ZIP=${RIFT_ZIP:-$(cd "$(dirname "$0")" && pwd)/pkg/rift-0.1.10-test-macos-arm64.zip}
APP=${RIFT_APP_PATH:-/Applications/Rift 测试版.app}
DATA=$HOME/.rift-test
KEEP=$HOME/.rift-test-backup
LABEL=dev.rift.riftd.test
PLIST=$HOME/Library/LaunchAgents/$LABEL.plist
SOCK=$DATA/riftd.sock
ME=gui/$(id -u)

say() { printf '%s\n' "$*"; }
call() { curl -s -m 5 --unix-socket "$SOCK" "http://r$1"; }
app_pid() { ps -Axo pid=,command= | grep -F "$APP/Contents/MacOS/" | grep -v grep | awk '{print $1}' | head -1; }
riftd_pid() { ps -Axo pid=,command= | grep -F "$APP/Contents/Resources/riftd up" | grep -v grep | awk '{print $1}' | head -1; }
gone() { for _ in $(seq 60); do [ -z "$($1)" ] && return 0; sleep 0.5; done; return 1; }

stop() {
  local p
  p=$(app_pid)
  if [ -n "$p" ]; then
    kill -TERM "$p" 2>/dev/null
    gone app_pid || { say "测试版应用没能退出"; return 1; }
  fi
  launchctl bootout "$ME/$LABEL" 2>/dev/null
  gone riftd_pid || { say "测试版后台没能停下"; return 1; }
  rm -f "$SOCK"
}

start() {
  local i
  for i in $(seq 10); do
    launchctl bootstrap "$ME" "$PLIST" 2>/dev/null && break
    [ "$i" = 10 ] && { say "测试版后台没能启动"; return 1; }
    sleep 1
  done
  for i in $(seq 60); do
    call /v1/info | grep -q '"riftd_version"' && return 0
    sleep 0.5
  done
  say "测试版后台启动后没有应答"
  return 1
}

# 把 $1 里备份的程序放回去，$2 不是“只换程序”时数据也放回去；现在的先挪到 $1/换下来的。
put_back() {
  local from=$1 only=${2:-} aside
  [ -d "$from/data" ] && [ -d "$from/app/Contents" ] || { say "备份不完整：$from"; return 1; }
  aside=$from/换下来的-$(date +%H%M%S)
  stop || return 1
  mkdir -p "$aside" || return 1
  [ ! -e "$APP" ] || mv "$APP" "$aside/app" || return 1
  if [ "$only" != 只换程序 ]; then
    [ ! -e "$DATA" ] || mv "$DATA" "$aside/data" || return 1
    ditto "$from/data" "$DATA" || { say "放回数据时出错，备份还在：$from"; return 1; }
  fi
  ditto "$from/app" "$APP" || { say "放回备份时出错，备份还在：$from"; return 1; }
  start || return 1
  open "$APP"
}

case "${1:-}" in
"") ;;
退回|连数据退回)
  last=$(ls -d "$KEEP"/release0110-*/ 2>/dev/null | sort | tail -1)
  last=${last%/}
  [ -n "$last" ] || { say "没找到这次安装前的备份，什么都没动。"; exit 1; }
  say "退回到安装前：$last"
  if [ "$1" = 退回 ]; then
    put_back "$last" 只换程序 && { say "已换回安装前的程序，数据没动。"; exit 0; }
  else
    put_back "$last" && { say "已退回。安装之后产生的新数据没删，在 $last/换下来的-…"; exit 0; }
  fi
  say "没能退回，备份还在：$last"
  exit 1
  ;;
*) say "只认“退回”和“连数据退回”，什么都没动。"; exit 1 ;;
esac

[ -d "$APP" ] && [ -d "$DATA" ] && [ -f "$PLIST" ] || { say "没找到测试版的程序、数据或后台，什么都没动。"; exit 1; }
if [ -z "${FORCE:-}" ]; then
  busy=$(call /v1/tasks | grep -oE '"status":"(running|waiting)"' | wc -l | tr -d ' ')
  [ "$busy" = 0 ] || { say "测试版里有 $busy 个任务在跑或在等你，先让它们结束再装，什么都没动。"; exit 1; }
fi

tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
say "1/4 核对安装包…"
[ -f "$ZIP" ] || { say "没找到安装包 $ZIP ，什么都没动。"; exit 1; }
[ "$(shasum -a 256 "$ZIP" | cut -d' ' -f1)" = "$SHA256" ] || { say "安装包和核对过的不一样，什么都没动。"; exit 1; }
ditto -x -k "$ZIP" "$tmp/new" || { say "安装包解不开，什么都没动。"; exit 1; }
new=$(ls -d "$tmp"/new/*.app | head -1)
grep -aq "$COMMIT" "$new/Contents/Resources/riftd" && codesign --verify --deep "$new" 2>/dev/null || { say "安装包里的程序不对，什么都没动。"; exit 1; }

back=$KEEP/release0110-$(date +%Y%m%d%H%M%S)
say "2/4 停下测试版，备份到 $back …"
if ! stop; then
  start; open "$APP"
  say "没能停下测试版，没有安装。"
  exit 1
fi
if ! { mkdir -p "$back" && chmod 700 "$back" && ditto "$DATA" "$back/data" && ditto "$APP" "$back/app" && diff -rq "$DATA" "$back/data" >/dev/null; }; then
  start; open "$APP"
  say "备份没做成，没有安装，测试版照旧。"
  exit 1
fi

say "3/4 换上新程序…"
ok=
if rm -rf "$APP" && ditto "$new" "$APP" && start; then
  v=$(sqlite3 "file:$DATA/riftd.db?mode=ro" 'PRAGMA user_version' 2>/dev/null)
  [ "$v" = "$DB" ] && ok=1 || say "数据没有升级到应有的版本（是 ${v:-读不到}，应为 ${DB}）"
fi
if [ -n "$ok" ]; then
  say "4/4 打开应用…"
  open "$APP"
  for _ in $(seq 30); do [ -n "$(app_pid)" ] && break; sleep 0.5; done
  sleep "${RIFT_SETTLE:-5}"
  [ -n "$(app_pid)" ] && [ -n "$(riftd_pid)" ] && call /v1/tasks | grep -q '^\[' || { ok=; say "装上后没能正常运行"; }
fi
if [ -z "$ok" ]; then
  say "没装成，正在换回原来的程序和数据…"
  if put_back "$back"; then say "已换回，测试版和安装前一样。"; else say "自动换回也没成功，备份在 ${back}，请把这段输出发给我。"; fi
  exit 1
fi
say "装好了：Rift 测试版 ${COMMIT:0:8}。"
say "备份在 ${back}。要退回，运行：bash \"$0\" 退回"
