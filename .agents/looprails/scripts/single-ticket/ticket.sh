#!/bin/sh
# usage: ticket.sh <issue> <branch> <worktree>
# Writes the issue, with its comments, as the one item of the review looprail.
BRANCH=$2 WORKTREE=$3 gh issue view "$1" --json title,body,comments --jq '{items: [{
  task: ("# " + .title + "\n\n" + (.body // "") + (if (.comments | length) > 0 then "\n\n## Comments\n\n" + ([.comments[] | "**" + .author.login + "**: " + .body] | join("\n\n")) else "" end)),
  branch: env.BRANCH,
  worktree: env.WORKTREE
}]}' > "$NBOT_LR_OUTPUTS"
