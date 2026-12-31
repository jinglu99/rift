#!/bin/bash
# mutate.sh <name> <parts> : breaks each rule in turn on GitHub, in that many jobs
set -euo pipefail
W=$(mktemp); N=$2
cat > "$W" <<Y
name: ci
on:
  push:
    branches: ['tmp/**']
jobs:
  mutate:
    strategy: { fail-fast: false, matrix: { part: [$(seq -s, 0 $((N-1)) | sed 's/,$//')] } }
    runs-on: ubuntu-latest
    timeout-minutes: 60
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: { go-version-file: go.mod }
      - run: python3 mutate.py \${{ matrix.part }} $N ${*:3}
Y
export GIT_INDEX_FILE=$(mktemp -u); git read-tree HEAD
git update-index --add --cacheinfo "100644,$(git hash-object -w "$W"),.github/workflows/ci.yml" --cacheinfo "100644,$(git hash-object -w "$(dirname "$0")/mutate.py"),mutate.py"
C=$(git commit-tree "$(git write-tree)" -p HEAD -m "test: temporary, $1"); unset GIT_INDEX_FILE
git push -qf origin "$C:refs/heads/tmp/settle-$1" 2>/dev/null; echo "tmp/settle-$1 $C"
