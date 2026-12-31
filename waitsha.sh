#!/bin/bash
# waitsha.sh branch sha : waits for the run of just that commit
for i in $(seq 40); do id=$(gh run list --workflow ci --branch "$1" --limit 5 --json databaseId,headSha --jq "[.[]|select(.headSha==\"$2\")][0].databaseId"); [ -n "$id" ] && break; sleep 5; done
echo "run $id"; until [ "$(gh run view "$id" --json status --jq .status 2>/dev/null)" = completed ]; do sleep 20; done
gh run view "$id" --json headSha,conclusion,jobs --jq '.headSha[0:8]+" "+.conclusion,(.jobs[]|"\(.conclusion) \(.name) \(.databaseId)")'
