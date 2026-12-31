#!/bin/bash
# waitmix.sh <branch> <commit>: how each group of a matrix went
sleep 20; R=$(gh run list --branch "$1" --commit "$2" --limit 1 --json databaseId -q '.[0].databaseId'); echo "run $R"
gh run watch "$R" --interval 30 >/dev/null 2>&1
gh run view "$R" --json conclusion,jobs -q '.conclusion, (.jobs[] | .conclusion+"  "+.name)'
gh run view "$R" --log-failed | perl -pe 's/^([^\t]*)\t[^\t]*\t\S+ /$1: /' | grep -aE "\-\-\- FAIL|_test.go:[0-9]+:|panic:|FAIL  *v" | cut -c1-300 | head -60
git push -q origin --delete "$1"
