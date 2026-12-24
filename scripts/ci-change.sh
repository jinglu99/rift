#!/usr/bin/env bash
# Prints a hash of what <commit> changes on top of dev, blind to where in the files it does: rebasing onto a newer
# dev without conflicts keeps it, so make land can tell that CI passed on the same change (decision 0164).
# Prints nothing when it changes only docs and designs, which CI does not look at and the hash leaves out (paths-ignore
# in ci.yml, decision 0113; keep the two lists the same). Not git patch-id, which is blind to what binary files contain.
set -euo pipefail

base="$(git merge-base origin/dev "$1")"
code=(. ':(exclude)docs' ':(exclude)design' ':(exclude,glob)**/*.md')
! git diff --quiet "$base" "$1" -- "${code[@]}" || exit 0
git diff --binary --no-ext-diff --no-textconv --no-color "$base" "$1" -- "${code[@]}" |
  LC_ALL=C sed -e '/^index /d' -e 's/^@@ .*/@@/' | git hash-object --stdin
