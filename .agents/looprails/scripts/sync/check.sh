#!/bin/sh
# usage: check.sh <worktree> <conflicted file>...
# Holds a conflict resolution before it is committed: exits 1, with the reason
# in resolve.log, while a file is unmerged, a file that conflicted keeps a
# conflict marker, the merge with origin/main was dropped, or the local
# gates are red.
wt=$1
shift
root=$(pwd)
cd "$wt" || exit
exclude=$(git rev-parse --git-path info/exclude)
grep -qx resolve.log "$exclude" 2>/dev/null || echo resolve.log >> "$exclude"
rm -f resolve.log
fail() {
  printf '%s\n' "$1" > resolve.log
  cat resolve.log >&2
  exit 1
}
unmerged=$(git diff --name-only --diff-filter=U)
[ -z "$unmerged" ] || fail "These files are still unmerged: $(echo $unmerged)"
if [ ! -f "$(git rev-parse --git-path MERGE_HEAD)" ] && ! git merge-base --is-ancestor origin/main HEAD; then
  fail "The merge of origin/main is no longer open and HEAD does not hold origin/main, so it was aborted. Merge origin/main again (git merge --no-edit origin/main) and resolve it."
fi
markers=""
for f in "$@"; do
  [ -f "$f" ] || continue
  if grep -nE '^(<{7}|>{7}|[|]{7})( |$)' "$f" > /dev/null; then
    markers="$markers $f"
  fi
done
[ -z "$markers" ] || fail "These files still hold conflict markers:$markers"
cd "$root" || exit
if ! sh .agents/looprails/scripts/gates/gates.sh "$wt"; then
  mv "$wt/gates.log" "$wt/resolve.log"
  echo "The local gates are red on the resolution; their output is in resolve.log." >&2
  exit 1
fi
