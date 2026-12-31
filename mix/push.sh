#!/bin/bash
# usage: push.sh <branch> ; pushes the work tree plus the mixed-version tests next to this script to tmp/<branch>
set -euo pipefail
K=$(cd "$(dirname "$0")" && pwd); I=$(mktemp -u); export GIT_INDEX_FILE=$I
git read-tree HEAD; git add -A -- . ':!design'
put(){ b=$(git hash-object -w "$1"); git update-index --add --cacheinfo 100644,"$b","$2"; }
# what is taken away by itself (decision 0271) needs a tree that has it
has0271(){ grep -q SettledBySeen internal/protocol/*.go; }
put $K/ci.yml .github/workflows/ci.yml; for f in $K/*_test.go.txt; do [ $(basename $f) = mix_settled_test.go.txt ] && ! has0271 && continue; put $f test/integration/$(basename $f .txt); done
if has0271; then put $K/mix-oldclient.mjs mix-oldclient.mjs; fi
put $K/mix-oldpassing.mjs mix-oldpassing.mjs; put $K/mix-refer-oldclient.mjs mix-refer-oldclient.mjs
C=$(git commit-tree "$(git write-tree)" -p HEAD -m "test: mixed versions, temporary"); rm -f $I; unset GIT_INDEX_FILE
git push -qf origin "$C:refs/heads/tmp/$1"; echo $C
