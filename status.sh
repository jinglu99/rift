#!/bin/bash
# status.sh <branch>... : where each is and how its last run stands
git fetch -q
for b in "$@"; do
  git rev-parse -q --verify "origin/$b" > ${TMPDIR:-/tmp}/s.head || echo "还没推" > ${TMPDIR:-/tmp}/s.head
  echo "$b $(cut -c1-8 ${TMPDIR:-/tmp}/s.head)"
  gh run list --branch "$b" --limit 1 --json databaseId --jq '.[].databaseId' > ${TMPDIR:-/tmp}/s.id
  while read -r id; do
    gh run view "$id" --json databaseId,headSha,status,conclusion,jobs --jq '"   \(.databaseId) \(.headSha[0:8]) \(.status) \(.conclusion)  没过: \([.jobs[]|select(.conclusion=="failure" or .conclusion=="cancelled")|.name]|join(", "))"' < /dev/null
  done < ${TMPDIR:-/tmp}/s.id
done
