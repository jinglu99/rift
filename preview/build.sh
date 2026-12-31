#!/bin/bash
# builds the web app, rift-server, riftd and the scripted agent from ROOT into out/. Needs `make setup-desktop` in ROOT.
set -e
H=$(cd "$(dirname "$0")" && pwd); . "$H/env.sh"; mkdir -p "$OUT/fakes"
make -C "$ROOT" web
(cd "$ROOT" && go build -tags rifttest -o "$OUT/" ./cmd/riftd ./cmd/rift-server)
F=$ROOT/bin/preview-agent; rm -rf "$F"; mkdir -p "$F"
python3 "$H/script-agent.py" "$ROOT/test/fake-agents/fakeclaude/main.go" "$F/main.go"
(cd "$ROOT" && go build -o "$OUT/fakes/claude" ./bin/preview-agent)
echo built
