#!/bin/bash
# wait.sh <branch> <commit>: waits for the run of that commit, says what failed, and deletes the branch.
B=$1; C=$2; R=
for i in $(seq 60); do R=$(gh run list --branch "$B" --commit "$C" --limit 1 --json databaseId -q '.[0].databaseId' || true); [ -n "$R" ] && break; sleep 5; done
echo "run $R"
gh run watch "$R" --interval 15 --exit-status >/dev/null 2>&1 && ok=0 || ok=1
[ $ok = 0 ] && echo PASS || { echo FAIL; gh run view "$R" --log-failed | perl -pe 's/^[^\t]*\t[^\t]*\t\S+ //; s/\e\[[0-9;]*m//g' | grep -aE -A6 "^\s*--- FAIL|^FAIL|panic:|●|AssertionError|✘|[0-9]+\) |rror:|error TS" | grep -av "^20../" | cut -c1-400 | head -${TAIL:-200}; }
git push -q origin --delete "$B" || true
exit $ok
