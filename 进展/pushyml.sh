#!/bin/bash
# pushyml.sh <name> <workflow file>: pushes the work tree as it is with only that workflow; prints branch and commit.
set -euo pipefail
export GIT_INDEX_FILE=$(mktemp -u)
git read-tree HEAD
git add -A -- . ':!design'
git update-index --add --cacheinfo "100644,$(git hash-object -w "$2"),.github/workflows/ci.yml"
T=$(git write-tree)
C=$(git commit-tree "$T" -p HEAD -m "test: temporary, $1")
rm -f "$GIT_INDEX_FILE"
unset GIT_INDEX_FILE
B=tmp/fewer-$1
git push -qf origin "$C:refs/heads/$B" 2>/dev/null
echo "$B $C"
