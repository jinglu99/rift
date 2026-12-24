#!/usr/bin/env bash
# Prints a hash of what <commit> changes on top of dev, blind to where in the files it does: rebasing onto a newer
# dev without conflicts keeps it, so make land can tell that CI passed on the same change (decision 0164).
# Prints nothing when it changes only docs, designs and comments, which need no CI run of their own.
# The docs and designs are paths-ignore in ci.yml (decision 0113); keep the two lists the same. Not git patch-id, which
# is blind to what binary files contain.
set -euo pipefail

base="$(git merge-base origin/dev "$1")"
code=(. ':(exclude)docs' ':(exclude)design' ':(exclude,glob)**/*.md')
commented=('*.go' '*.ts' '*.tsx' '*.js' '*.cjs' '*.mjs' '*.kt' '*.swift')

index="$(mktemp)"
trap 'rm -f "$index"' EXIT

# bare prints the tree of a commit without the lines that are empty or only a comment, in the files that differ.
# Comments that tell a tool what to do stay: those without a space, as //go:build, and those of checkers and Go examples.
bare() {
  # $(...) starts without it, and a file that failed to be read must not pass for one without changes.
  set -e
  local entry blob
  GIT_INDEX_FILE="$index" git read-tree "$1"
  git diff --name-only --no-renames -z "$base" "$commit" -- "${commented[@]}" |
    while IFS= read -r -d '' file; do
      entry="$(git ls-tree --full-tree "$1" -- "$file")"
      [ -n "$entry" ] || continue
      blob="$(git cat-file blob "$1:$file" | LC_ALL=C sed -E \
        -e '/^[[:space:]]*\/\/ *(@|\+build|#|[a-z]+lint|prettier|oxfmt|(Unordered o|O)utput:)/b' \
        -e '/^[[:space:]]*(\/\/([[:space:]].*)?)?$/d' | git hash-object -w --stdin)"
      GIT_INDEX_FILE="$index" git update-index --cacheinfo "${entry%% *},$blob,$file"
    done
  GIT_INDEX_FILE="$index" git write-tree
}

commit="$(git rev-parse "$1^{commit}")"
from="$(bare "$base")"
to="$(bare "$commit")"
! git diff --quiet "$from" "$to" -- "${code[@]}" || exit 0
git diff --binary --no-ext-diff --no-textconv --no-color "$from" "$to" -- "${code[@]}" |
  LC_ALL=C sed -e '/^index /d' -e 's/^@@ .*/@@/' | git hash-object --stdin
