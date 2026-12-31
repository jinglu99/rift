#!/bin/bash
# push.sh <name> <test pattern>: the work tree with a CI that runs only that, to tmp/<name>
set -euo pipefail
I=$(mktemp -u); export GIT_INDEX_FILE=$I
git read-tree HEAD; git add -A
sed "s~RUN'~$2'~" "$(dirname "$0")/unit.yml" > ${TMPDIR:-/tmp}/ci.yml
b=$(git hash-object -w ${TMPDIR:-/tmp}/ci.yml); git update-index --add --cacheinfo 100644,"$b",.github/workflows/ci.yml
C=$(git commit-tree "$(git write-tree)" -p HEAD -m "test: temporary"); rm -f "$I"; unset GIT_INDEX_FILE
git push -qf origin "$C:refs/heads/tmp/$1"; echo "$C"
