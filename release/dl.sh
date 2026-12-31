#!/bin/bash
# dl.sh <dir> : every asset of the dev-build page in pieces, checked against GitHub's digests
D=$1; T=$(mktemp -d); mkdir -p "$D"; rm -f "$D"/*
gh release view dev-build --json assets --jq '.assets[]|.name+" "+(.size|tostring)+" "+.digest[7:]+" "+.url' > $T/list
while read -r name size digest url; do
  n=$(( size/8000000 + 1 )); step=$(( size/n + 1 ))
  for i in $(seq 0 $((n-1))); do a=$((i*step)); b=$((a+step-1)); [ $b -lt $size ] || b=$((size-1)); echo "$name.$(printf %03d $i) $a-$b $url"; done
done < $T/list > $T/parts
export T; xargs -P 12 -L 1 bash -c 'for k in 1 2 3 4 5 6; do curl -sfL --connect-timeout 20 --speed-limit 5000 --speed-time 40 -r "$1" -o "$T/$0" "$2" && exit 0; sleep 2; done; echo "failed $0"' < $T/parts
while read -r name size digest url; do cat $T/$name.??? > "$D/$name"; [ "$(shasum -a 256 "$D/$name" | cut -c1-64)" = "$digest" ] && echo "ok $name" || echo "BAD $name"; done < $T/list
rm -rf $T
