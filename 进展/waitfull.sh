#!/bin/bash
# waitfull.sh <commit>: the full check of the branch
sleep 30; R=$(gh run list --branch feat/fewer-boss-reports --commit "$1" --limit 1 --json databaseId -q '.[0].databaseId'); echo "run $R"
gh run watch "$R" --interval 30 >/dev/null 2>&1
gh run view "$R" --json conclusion,jobs -q '.conclusion, (.jobs[] | .conclusion+"  "+.name)'
gh run view "$R" --log-failed | grep -aE "\-\-\- FAIL|_test.go:[0-9]+:|panic:|✘|●|AssertionError" | cut -c1-300 | head -60
