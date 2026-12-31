# where things are; every script here reads it. ROOT is the Rift source tree whose code is looked at.
H=${H:?}; ROOT=${ROOT:-$(git -C "$H" rev-parse --show-toplevel)}; OUT=$H/out
export PREVIEW_DATA=${PREVIEW_DATA:-/tmp/rift-preview} PREVIEW_PORT=${PREVIEW_PORT:-18991}
D=$PREVIEW_DATA; U=http://127.0.0.1:$PREVIEW_PORT
c(){ curl -s --unix-socket "$D/desk/riftd.sock" -H 'Content-Type: application/json' "$@"; }
riftd_up(){
nohup env -i PATH="$OUT/fakes:/usr/bin:/bin" HOME="$D/desk" USER=tester PREVIEW_DATA="$D" "$OUT/riftd" up --socket "$D/desk/riftd.sock" --data-dir "$D/desk/data" --no-tailnet --trust-refresh=200ms --name 书房电脑 >> "$D/desk.log" 2>&1 < /dev/null &
echo $! > "$D/riftd.pid"
for i in $(seq 50); do c http://x/v1/workdirs >/dev/null && break; sleep .3; done; }
