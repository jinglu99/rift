set -e
export GIT_INDEX_FILE=$(mktemp -u)
git read-tree HEAD; git add -A
put(){ git update-index --add --cacheinfo "100644,$(git hash-object -w "$1"),$2"; }
put /tmp/zzshot/ci.yml .github/workflows/ci.yml; put /tmp/zzshot/zz-shot.spec.ts desktop/e2e/zz-shot.spec.ts
C=$(git commit-tree "$(git write-tree)" -p HEAD -m "test: screenshots, temporary"); rm -f $GIT_INDEX_FILE
git push -qf origin "$C:refs/heads/tmp/cleanup-shots"; echo $C
