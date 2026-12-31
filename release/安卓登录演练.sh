#!/bin/bash
# usage: 安卓登录演练.sh <旧 apk> <新 apk> ; signs in on the old one with a throwaway account, installs the new one over it, looks whether it is still signed in
set -u
K=$(cd "$(dirname "$0")" && pwd); OLD=$1; NEW=$2; D=/tmp/rn0110a; PORT=18991; U=http://127.0.0.1:$PORT; E=5586; O=$D/shots
S=${ANDROID_HOME:-$HOME/Library/Android/sdk}; P=wang.jinglu.rift.test; A="$S/platform-tools/adb -s emulator-$E"
rm -rf $D; mkdir -p $O; cp $K/pkg/rift-server-darwin-arm64 $D/server.bin; chmod +x $D/*.bin
end(){ $A emu kill >/dev/null 2>&1; [ -f $D/pids ] && kill $(cat $D/pids) 2>/dev/null; }
trap end EXIT
printf 'correct horse\ncorrect horse\n' | $D/server.bin init --admin tester --data-dir $D/server --public-url $U >/dev/null || exit 1
$D/server.bin serve --addr 127.0.0.1:$PORT --data-dir $D/server --public-url $U > $D/server.log 2>&1 & echo $! > $D/pids
for i in $(seq 50); do curl -sf $U/healthz >/dev/null && break; sleep .3; done
$S/emulator/emulator -avd riftlab -read-only -port $E -no-window -no-audio -no-boot-anim -no-snapshot-save > $D/emu.log 2>&1 &
for i in $(seq 120); do [ "$($A shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && break; sleep 2; done
$A reverse tcp:$PORT tcp:$PORT >/dev/null; $A uninstall $P >/dev/null 2>&1
ui(){ $A shell uiautomator dump /sdcard/u.xml >/dev/null 2>&1; $A exec-out cat /sdcard/u.xml | python3 -c "
import re,sys
for m in re.finditer(r'<node [^>]*>',sys.stdin.read()):
    n=m.group(0); g=lambda k:(re.search(k+'=\"([^\"]*)\"',n) or [0,''])[1]
    t=g('text') or g('content-desc')
    if t or 'EditText' in g('class'):
        x1,y1,x2,y2=map(int,re.findall(r'-?\d+',g('bounds'))); print((x1+x2)//2,(y1+y2)//2,g('class').split('.')[-1],t[:70])"; }
fld(){ xy=$(ui | grep EditText | sed -n "$1p" | cut -d' ' -f1,2); $A shell input tap $xy; sleep 1; $A shell input text "$2"; sleep 1; $A shell input keyevent 111; sleep 1; }
app(){ $A shell am force-stop $P; $A shell monkey -p $P -c android.intent.category.LAUNCHER 1 >/dev/null 2>&1; sleep 12; }
ver(){ $A shell dumpsys package $P | grep -m1 versionName | tr -d ' \r'; }
$A install "$OLD" >/dev/null && ver; app; $A exec-out screencap -p > $O/1-旧版登录页.png
fld 1 "$U"; fld 2 tester; fld 3 'correct%shorse'; xy=$(ui | grep -E 'Button.*登录$' | tail -1 | cut -d' ' -f1,2); $A shell input tap $xy; sleep 15
$A shell input keyevent 4 >/dev/null 2>&1; sleep 2; $A exec-out screencap -p > $O/2-旧版登录后.png; ui > $O/2.txt
echo "旧版登录后：登录页输入框 $(grep -c EditText $O/2.txt) 个，看得到首页 $(grep -c '任务' $O/2.txt)"
$A install -r "$NEW" >/dev/null && ver; app; $A exec-out screencap -p > $O/3-新版盖装后.png; ui > $O/3.txt
if grep -q '服务端地址' $O/3.txt; then echo "没过：盖装后回到了登录页"; else echo "过：盖装后还登录着"; fi
echo "崩溃：$($A logcat -d | grep -c "AndroidRuntime: Process: $P")"
