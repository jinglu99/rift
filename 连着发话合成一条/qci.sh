#!/bin/bash
# qci.sh <name> <go cmd|-> <desktop cmd|-> <mobile cmd|-> : runs only these on GitHub, from the work tree as it is.
# OLD=1 puts back the code of origin/dev, so that only the tests are new.
set -euo pipefail
W=$(mktemp)
{
cat <<Y
name: ci
on:
  push:
    branches: ['tmp/**']
concurrency: { group: 'q-\${{ github.ref }}', cancel-in-progress: true }
jobs:
Y
[ "$2" = - ] || cat <<Y
  go:
    runs-on: ubuntu-latest
    timeout-minutes: 40
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with: { go-version-file: go.mod }
      - run: |
          $2
Y
[ "$3" = - ] || cat <<Y
  desktop:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with: { node-version-file: .nvmrc, cache: npm, cache-dependency-path: desktop/package-lock.json }
      - run: make setup-desktop
      - run: |
          cd desktop && $3
Y
[ "$4" = - ] || cat <<Y
  mobile:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with: { node-version-file: .nvmrc, cache: npm, cache-dependency-path: mobile/package-lock.json }
      - run: make setup-mobile
      - run: |
          cd mobile && $4
Y
} > "$W"
export GIT_INDEX_FILE=$(mktemp -u)
git read-tree HEAD; git add -A -- . ':!design'
BASE=${BASE:-$(git merge-base HEAD origin/dev)}
if [ -n "${OLD:-}" ]; then
  # Tests of what the old code has no words for.
  for f in ${WITHOUT:-}; do git update-index --force-remove "$f"; done
  git diff --cached --name-only $BASE -- '*.go' '*.ts' '*.tsx' | grep -vE '_test\.go$|\.test\.tsx?$' | while read -r f; do
    if git cat-file -e "$BASE:$f" 2>/dev/null; then git update-index --cacheinfo "$(git ls-tree $BASE "$f" | awk '{print $1","$3}'),$f"; else git update-index --force-remove "$f"; fi
  done
fi
git update-index --add --cacheinfo "100644,$(git hash-object -w "$W"),.github/workflows/ci.yml"
C=$(git commit-tree "$(git write-tree)" -p HEAD -m "test: temporary, $1")
rm -f "$GIT_INDEX_FILE"; unset GIT_INDEX_FILE
B=tmp/settle-$1
git push -qf origin "$C:refs/heads/$B"
R=
for i in $(seq 60); do R=$(gh run list --branch "$B" --commit "$C" --limit 1 --json databaseId -q '.[0].databaseId' || true); [ -n "$R" ] && break; sleep 5; done
echo "run $R"
gh run watch "$R" --interval 15 --exit-status >/dev/null 2>&1 && ok=0 || ok=1
[ $ok = 0 ] && echo PASS || { echo FAIL; gh run view "$R" --log-failed | perl -pe 's/^[^\t]*\t[^\t]*\t\S+ //; s/\e\[[0-9;]*m//g' | grep -aE -A6 "^\s*--- FAIL|^FAIL|panic:|●|AssertionError|✘|[0-9]+\) |rror:" | grep -av "^20../" | cut -c1-400 | head -${TAIL:-1500}; }
git push -q origin --delete "$B" || true
exit $ok
