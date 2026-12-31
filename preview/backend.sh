#!/bin/bash
# a throwaway rift-server and riftd, signed in as tester: backend.sh | backend.sh down. Deletes PREVIEW_DATA each time.
H=$(cd "$(dirname "$0")" && pwd); . "$H/env.sh"
for p in "$D"/*.pid; do [ -f "$p" ] && kill "$(cat "$p")" 2>/dev/null; done; sleep 1; rm -rf "$D"; [ "$1" = down ] && exit
mkdir -p "$D/desk/code/shop" "$D/gate"; export RIFT_TEST_PASSWORD_ITERATIONS=1000
printf 'correct horse\ncorrect horse\n' | "$OUT/rift-server" init --admin tester --data-dir "$D/server" --public-url "$U" >/dev/null
nohup "$OUT/rift-server" serve --addr "127.0.0.1:$PREVIEW_PORT" --data-dir "$D/server" --public-url "$U" > "$D/server.log" 2>&1 < /dev/null & echo $! > "$D/server.pid"
for i in $(seq 50); do curl -sf "$U/healthz" >/dev/null && break; sleep .3; done
riftd_up
c -X POST http://x/v1/login -d "{\"server_url\":\"$U\",\"login\":\"tester\",\"password\":\"correct horse\"}" >/dev/null
git -C "$D/desk/code/shop" init -q; git -C "$D/desk/code/shop" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m init
c -X POST http://x/v1/workdirs -d "{\"path\":\"$D/desk/code/shop\"}" >/dev/null
echo "$U  tester / correct horse"
