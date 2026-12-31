#!/bin/bash
# base.sh <name> <yml> <file>...: pushes the code of origin/dev with only these files of the work tree added
set -euo pipefail
N=$1 Y=$2; shift 2
export GIT_INDEX_FILE=$(mktemp -u)
git read-tree 3178a390
for f in "$@"; do git update-index --add --cacheinfo "100644,$(git hash-object -w "$f"),$f"; done
git update-index --add --cacheinfo "100644,$(git hash-object -w "$Y"),.github/workflows/ci.yml"
C=$(git commit-tree "$(git write-tree)" -p 3178a390 -m "test: temporary, $N")
rm -f "$GIT_INDEX_FILE"; unset GIT_INDEX_FILE
git push -qf origin "$C:refs/heads/tmp/less-$N"; echo "tmp/less-$N $C"
