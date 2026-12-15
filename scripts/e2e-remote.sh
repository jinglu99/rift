#!/usr/bin/env bash
# Runs `make e2e` on another Mac so the Electron windows don't take over this one.
# The remote needs Go and Node in ~/rift-e2e/tools (see docs/design/testing.md).
set -euo pipefail

host="${RIFT_E2E_HOST:-jinglu@192.168.2.6}"
key="${RIFT_E2E_KEY:-$HOME/.ssh/id_rsa}"
name="$(basename "$(pwd)")"
dir="rift-e2e/src/$name"
ssh_cmd=(ssh -i "$key" -o IdentitiesOnly=yes -o BatchMode=yes "$host")

"${ssh_cmd[@]}" "mkdir -p ~/$dir"
# node_modules stays on the remote between runs; deps are reinstalled only when the lockfile changes.
rsync -a --delete \
  --exclude .git --exclude node_modules --exclude /bin --exclude /desktop/out \
  --exclude /mobile --exclude .cindy-worktrees --exclude .claude --exclude .artideck \
  -e "ssh -i $key -o IdentitiesOnly=yes -o BatchMode=yes" ./ "$host:$dir/"

"${ssh_cmd[@]}" "bash -lc '
  set -euo pipefail
  export PATH=\$HOME/rift-e2e/tools/go/bin:\$HOME/rift-e2e/tools/node/bin:\$PATH
  cd ~/$dir
  sum=\$(shasum desktop/package-lock.json | cut -d\" \" -f1)
  if [ ! -d desktop/node_modules ] || [ \"\$(cat desktop/node_modules/.lock-sum 2>/dev/null)\" != \"\$sum\" ]; then
    (cd desktop && npm ci --registry https://registry.npmjs.org)
    echo \$sum > desktop/node_modules/.lock-sum
  fi
  make e2e
'"
