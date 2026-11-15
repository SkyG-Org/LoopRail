#!/bin/sh
# usage: check.sh <since> <paths>
set -e
S=$1 P=$2
[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || { echo "not on main" >&2; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "the checkout has uncommitted changes" >&2; exit 1; }
git fetch origin --tags
git merge --ff-only origin/main
set +e
T=$(gh release list --exclude-drafts --limit 100 --json tagName,createdAt --jq '[.[] | select(.tagName | startswith("looprail-") or startswith("nbot-lr-"))] | sort_by(.createdAt) | last | .tagName // ""')
if [ -n "$S" ]; then
  B=$(git rev-parse --verify "$S^{commit}")
elif [ -n "$T" ]; then
  B=$(git rev-parse --verify "$T^{commit}")
else
  B=$(git rev-list --max-parents=0 HEAD | tail -1)
fi
# P is a space-separated list of paths, split on purpose.
# shellcheck disable=SC2086
if git diff --quiet "$B" HEAD -- $P; then
  C=false I='[]'
else
  C=true I="[{\"against\": \"ref\", \"ref\": \"$B\"}]"
fi
printf '{"previous": "%s", "base": "%s", "changed": %s, "docs": %s}' "${T:-none}" "$B" "$C" "$I" > "$NBOT_LR_OUTPUTS"
echo "last release: ${T:-none}, base $B, looprail changed: $C"
