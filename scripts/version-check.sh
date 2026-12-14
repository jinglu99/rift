#!/bin/sh
# VERSION is the single source; every package manifest must match it (decision 0012).
want=$(cat VERSION)
status=0
for f in desktop/package.json desktop/package-lock.json mobile/package.json mobile/package-lock.json mobile/app.json; do
  got=$(node -p "const j=require('./$f'); (j.expo || j).version")
  if [ "$got" != "$want" ]; then
    echo "$f version $got != VERSION $want"
    status=1
  fi
done
exit $status
