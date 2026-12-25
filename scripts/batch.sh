#!/usr/bin/env bash
# Puts several branches on top of dev one after another, runs CI once for all of them and pushes the result to dev
# (decision 0205). It works in a worktree of its own that goes away at the end: the branches and their worktrees stay as
# they are. dev is only pushed to when the whole batch passed.
# RIFT_LAND_FIX=1 pushes although the last CI on dev failed, as in land.sh.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"

stop() {
  printf '%s\n' "$@" >&2
  exit 1
}

[ $# -gt 0 ] || stop "写明要一起合并的分支：make batch BRANCHES=\"fix-a feat-b\""
branches=("$@")

# in_batch runs git in the batch's own worktree.
in_batch() { git -C "$work" "$@"; }

common="$(cd "$(git rev-parse --git-common-dir)" && pwd)"
lock="$common/rift-batch.lock"
tmp="$(mktemp -d)"
work="$tmp/batch"
locked=""
finish() {
  git worktree remove --force "$work" >/dev/null 2>&1 || true
  rm -rf "$tmp"
  [ -z "$locked" ] || rm -f "$lock"
}
trap finish EXIT

take_lock() { (set -o noclobber && printf '%s\n%s\n%s\n' "$$" "$work" "${branches[*]}" >"$lock") 2>/dev/null; }
if ! take_lock; then
  holder="$(sed -n 1p "$lock")"
  if [ -z "$holder" ] || ps -p "$holder" -o command= 2>/dev/null | grep -q batch.sh; then
    stop "另一批正在合并和检查：$(sed -n 3p "$lock")" "等它结束再来，或者把这几个分支放进下一批"
  fi
  # Whoever held it was killed.
  git worktree remove --force "$(sed -n 2p "$lock")" >/dev/null 2>&1 || true
  rm -f "$lock"
  take_lock || stop "另一批刚刚开始合并，等它结束再来"
fi
locked=1

git fetch -q origin +refs/heads/dev:refs/remotes/origin/dev
commits=()
for b in "${branches[@]}"; do
  c="$(git rev-parse -q --verify "$b^{commit}")" || stop "没有这个分支：$b"
  commits+=("$c")
  dir="$(git worktree list --porcelain | awk -v want="branch refs/heads/$b" '/^worktree / { d = substr($0, 10) } $0 == want { print d }')"
  if [ -n "$dir" ] && [ -n "$(git -C "$dir" status --porcelain)" ]; then
    stop "「$b」还有没提交的改动，先提交再合：$dir"
  fi
done

# touched_by names the branches before number $1 that change one of the files given after it.
touched_by() {
  local n="$1" i
  shift
  for ((i = 0; i < n; i++)); do
    if [ -n "$(git diff --name-only "$(git merge-base origin/dev "${commits[i]}")" "${commits[i]}" -- "$@")" ]; then
      printf '「%s」' "${branches[i]}"
    fi
  done
}

dev="$(git rev-parse origin/dev)"
git worktree add -q --detach "$work" "$dev"
tip="$dev"
for ((n = 0; n < ${#branches[@]}; n++)); do
  b="${branches[n]}"
  in_batch checkout -q --detach "${commits[n]}"
  if ! said="$(in_batch rebase -q "$tip" 2>&1)"; then
    files=()
    while IFS= read -r -d '' f; do files+=("$f"); done < <(in_batch diff --name-only --diff-filter=U -z)
    [ ${#files[@]} -gt 0 ] || stop "「$b」接不上去：" "$said"
    with="$(touched_by "$n" "${files[@]}")"
    stop "「$b」和${with:- dev }冲突，这一批没有合，dev 没变。冲突的文件：" "$(printf '  %s\n' "${files[@]}")" \
      "在「$b」上解决冲突，或者先把它拿出来，其余的重新合"
  fi
  next="$(in_batch rev-parse HEAD)"
  if [ "$next" = "$tip" ]; then
    echo "「$b」没有 dev 上还没有的改动，跳过"
  else
    echo "「$b」："
    in_batch log --reverse --format='  %h %s' "$tip..$next"
  fi
  tip="$next"
done
[ "$tip" != "$dev" ] || stop "没有要合的改动"

cd "$work"
change="$("$here/ci-change.sh" HEAD)"
if [ -n "$change" ] && ! grep -qxF "$change" "$common/rift-ci-passed" 2>/dev/null; then
  "$here/e2e-ci.sh" || stop "这一批没通过检查，dev 没变。这批有：${branches[*]}" \
    "看上面失败的任务是谁的改动引起的：在它的分支上修好，或者先把它拿出来，再重新合"
fi

# A branch that moved meanwhile may have been found to be wrong; what is in this batch is no longer what it stands for.
for ((n = 0; n < ${#branches[@]}; n++)); do
  [ "$(git rev-parse -q --verify "${branches[n]}^{commit}")" = "${commits[n]}" ] ||
    stop "检查期间「${branches[n]}」又变了，这一批没有推，dev 没变。改完再重新合"
done
"$here/land.sh"
echo "这几个分支自己没有动，接着在上面改之前先 git rebase origin/dev"
