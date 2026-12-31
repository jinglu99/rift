#!/bin/bash
# w.sh <branch> <commit>: waits and prints the log of the go job
export PATH=$HOME/.local/bin:/opt/homebrew/bin:$PATH
B=$1; C=$2; R=
for i in $(seq 60); do R=$(gh run list --branch "$B" --commit "$C" --limit 1 --json databaseId -q '.[0].databaseId' || true); [ -n "$R" ] && break; sleep 5; done
gh run watch "$R" --interval 15 --exit-status >/dev/null 2>&1 && echo "run $R PASS" || echo "run $R FAIL"
gh run view "$R" --log | perl -pe 's/^[^\t]*\t[^\t]*\t\S+ //; s/\e\[[0-9;]*m//g' > ~/.rift-test-backup/less/$(basename $B).log
grep -aE "SIZE|^\s*--- FAIL|^FAIL|panic:|^ok" ~/.rift-test-backup/less/$(basename $B).log | cut -c1-300 | head -80
