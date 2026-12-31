export PATH=$HOME/Library/Android/sdk/platform-tools:$PATH
# helpers for an emulator of your own: SERIAL is which, APK the test package it has
H=${H:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)}; . "$H/env.sh"
A="adb -s ${SERIAL:?}"; P=wang.jinglu.rift.test; O=${SHOTS:-$OUT/shots-phone}; mkdir -p $O
shot(){ $A exec-out screencap -p > $O/$1.png; }
ui(){ r=$($A shell uiautomator dump /sdcard/u.xml 2>&1); case "$r" in *dumped*) ;; *) echo "0 0 STALE - $r"; return;; esac; $A exec-out cat /sdcard/u.xml | python3 -c "
import re,sys
for m in re.finditer(r'<node [^>]*>',sys.stdin.read()):
    n=m.group(0); g=lambda k:(re.search(k+'=\"([^\"]*)\"',n) or [0,''])[1]
    t=g('text') or g('content-desc')
    if t or 'EditText' in g('class'):
        x1,y1,x2,y2=map(int,re.findall(r'-?\d+',g('bounds'))); print((x1+x2)//2,(y1+y2)//2,g('class').split('.')[-1],y2-y1,t[:120])"; }
tap(){ xy=$(ui | grep -m1 -- "$1" | cut -d' ' -f1,2); [ -n "$xy" ] && $A shell input tap $xy || echo "no: $1"; }
mine(){ [ "$($A shell "md5sum \$(pm path $P | cut -d: -f2)" | cut -c1-32)" = "$((md5 -q "$APK" 2>/dev/null || md5sum "$APK" | cut -c1-32))" ] && echo "mine ok" || echo "NOT MY APK"; }
fld(){ xy=$(ui | grep EditText | sed -n "$1p" | cut -d' ' -f1,2); $A shell input tap $xy; sleep 1; $A shell input text "$2"; sleep 1; }
start(){ $A shell am force-stop $P; $A shell monkey -p $P -c android.intent.category.LAUNCHER 1 >/dev/null 2>&1; sleep 8; }
link(){ $A shell "am start -a android.intent.action.VIEW -d 'rift-test:///$1' $P" >/dev/null 2>&1; sleep 4; }
signin(){ $A reverse tcp:$PREVIEW_PORT tcp:$PREVIEW_PORT >/dev/null; start; fld 1 $U; fld 2 tester; fld 3 'correct%shorse'; $A shell input keyevent 111; sleep 1; tap 'Button.*登录$'; sleep 10; }
boss(){ link "task/$(c http://x/v1/info | python3 -c "import json,sys;print(json.load(sys.stdin)['device_id'])")/$(python3 -c "import json;print(json.load(open('$D/boss.json')))")"; sleep 3; }
