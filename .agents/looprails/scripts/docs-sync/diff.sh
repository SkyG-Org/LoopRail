#!/bin/sh
# usage: diff.sh <worktree> <against> <ref>
cd "$1" || exit
against=$2 ref=$3
case $against in
main) git fetch origin; base=origin/main ;;
ref) git fetch origin --tags; base=$ref ;;
*) base=HEAD ;;
esac
out="$NBOT_LR_RUN_DIR/change.diff"
git diff "$base" > "$out"
git ls-files --others --exclude-standard | while IFS= read -r f; do
  git diff --no-index -- /dev/null "$f" >> "$out" || true
done
echo "file=$out" >> "$NBOT_LR_OUTPUTS"
