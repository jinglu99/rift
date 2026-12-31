#!/bin/bash
# tour.sh: the conversation on the phone in every look (LOOKS="light dark ...")
. "$(cd "$(dirname "$0")" && pwd)/a.sh"
look(){ $A shell "wm size reset; wm density reset; cmd uimode night no; settings put system font_scale 1.0; settings put system accelerometer_rotation 0; settings put system user_rotation 0" >/dev/null 2>&1
case $1 in light) ;; dark) $A shell cmd uimode night yes;; big) $A shell settings put system font_scale 1.3;; huge) $A shell "cmd uimode night yes; settings put system font_scale 2.0";;
tiny) $A shell "wm size 720x1280; wm density 360";; fold) $A shell "wm size 1768x2208; wm density 320";; folddarkbig) $A shell "wm size 1768x2208; wm density 320; cmd uimode night yes; settings put system font_scale 1.3";;
land) $A shell settings put system user_rotation 1;; esac >/dev/null 2>&1; sleep 3; }
up(){ s=$($A shell wm size | tail -1 | grep -oE '[0-9]+x[0-9]+'); w=${s%x*}; h=${s#*x}; [ "$1" = land ] && { t=$w; w=$h; h=$t; }; x=$((w*7/10)); for k in 1 2 3 4 5 6 7 8; do $A shell input swipe $x $((h*35/100)) $x $((h*75/100)) 120; done; sleep 2; }
for L in ${LOOKS:-light dark big huge tiny fold folddarkbig land}; do look $L; start >/dev/null; boss; shot $L-1end; ui > $O/$L-1end.txt
up $L; shot $L-2top; tap 'Button.*进展，5 条'; sleep 1.5; shot $L-3open; tap 'Button.*登录页白屏的原因找到了'; sleep 1.5; shot $L-4whole; ui > $O/$L-4whole.txt; echo "$L done"; done; look light
