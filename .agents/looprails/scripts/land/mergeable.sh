#!/bin/sh
# usage: mergeable.sh <pr url>
# Exits 0 when GitHub says the pull request can merge into main. CI is not a
# gate: UNSTABLE (failing or pending optional checks) is still mergeable.
# Exits 1 when the branch is behind or conflicts, so land re-syncs with main.
set -e
pr=$1
i=0
while [ "$i" -lt 36 ]; do
  i=$((i + 1))
  row=$(gh pr view "$pr" --json mergeable,mergeStateStatus,isDraft --jq '[.mergeable, .mergeStateStatus, (.isDraft|tostring)] | join(" ")')
  set -- $row
  mergeable=$1 status=$2 draft=$3
  echo "mergeable=$mergeable mergeStateStatus=$status isDraft=$draft"
  if [ "$draft" = true ]; then
    echo "pull request $pr is still a draft" >&2
    exit 1
  fi
  case "$mergeable" in
  MERGEABLE)
    exit 0
    ;;
  CONFLICTING)
    echo "pull request $pr conflicts with main" >&2
    exit 1
    ;;
  esac
  case "$status" in
  CLEAN | UNSTABLE | HAS_HOOKS)
    exit 0
    ;;
  BEHIND | DIRTY)
    echo "pull request $pr is $status against main" >&2
    exit 1
    ;;
  BLOCKED)
    echo "pull request $pr is BLOCKED by a required review or rule, not by waiting for CI" >&2
    exit 1
    ;;
  DRAFT)
    echo "pull request $pr is a draft" >&2
    exit 1
    ;;
  UNKNOWN | "")
    sleep 10
    continue
    ;;
  *)
    echo "pull request $pr has unknown merge state $status / $mergeable" >&2
    exit 1
    ;;
  esac
done
echo "GitHub never settled the merge state of $pr" >&2
exit 1
