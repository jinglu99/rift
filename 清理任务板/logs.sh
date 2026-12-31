#!/bin/bash
# logs.sh <branch> <sha> <pattern> : waits for the run and prints the lines of all jobs that match
R=; until R=$(gh run list --branch "$1" --commit "$2" --workflow ci --limit 1 --json databaseId -q '.[0].databaseId') && [ -n "$R" ]; do sleep 5; done
echo "run $R"; gh run watch "$R" --interval 20 --exit-status >/dev/null 2>&1
gh run view "$R" --json url,conclusion,jobs -q '.url,.conclusion,(.jobs[]|.name+" "+.conclusion)'
gh run view "$R" --json jobs -q '.jobs[].databaseId' | while read -r j; do gh api --allow-escape-sequences "repos/{owner}/{repo}/actions/jobs/$j/logs" | perl -pe 's/^\S+ //; s/\e\[[0-9;]*m//g' | grep -aE "$3" | cut -c1-400; done
git push -q origin --delete "$1" || true
