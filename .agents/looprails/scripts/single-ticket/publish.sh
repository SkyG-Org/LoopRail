#!/bin/sh
# usage: publish.sh <worktree> <branch> <title> <picked-again comment> <pr body>
set -e
cd "$1"
branch=$2 title=$3 picked=$4 body=$5
git add -A
git diff --cached --quiet || nix develop --command git commit -m 'Implement the issue'
git push -u origin "$branch:refs/heads/$branch"
if gh pr view "$branch" --json url > /dev/null 2>&1; then
  gh pr comment "$branch" --body "$picked"
else
  gh pr create --draft --base main --head "$branch" --title "$title" --body "$body"
fi
gh pr view "$branch" --json url --jq '"url=" + .url' >> "$NBOT_LR_OUTPUTS"
