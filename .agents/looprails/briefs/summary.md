Report on the change in this worktree, on the branch {{ inputs.branch }}. The work on it is over: change no file of the change, and fix nothing. The task it implements is in the file `task.md` in the root of this worktree. See the change with `git add -N .` and then `git diff $(git merge-base origin/main HEAD)`.

`built` is a summary of what was built, read from the diff and not from what anyone said about it: what the change does for the task, the main files and functions, the tests and docs it adds, and anything the task asked for that the change does not do. A few short paragraphs or bullets in Markdown, for a person who has not seen the diff.

`unaddressed` is a summary of the issues the work did not address. They come from these files in the root of this worktree, each of which may be missing:

- `unfixed-findings.md`: review findings that had to be fixed and were not. They are `must_fix`.
- `review-findings.md`: the must-fix findings of the last review. Check each against the code: one that the code still has is `must_fix`, and one that was fixed is left out.
- `optional-findings.md`: review findings that were left for later. Check each against the code: one that the code still has is `optional_fix`, and one that a later fix removed is left out.
- `gates.log`: there only when the local gates (`looprail-dev lint all`, `looprail-dev gen --check`, `looprail-dev test affected`) still fail on the change. Each separate failure in it is one `must_fix` issue.

List each issue once. Rank them by blast radius and risk, the worst first: blast radius is how much breaks when the issue bites (every user or the whole system, one feature, one rare path, only the code's readers), and risk is how likely it is to bite. Write `unaddressed` in Markdown as a numbered list in that order, each item as:

`1. **<title>** (<must_fix or optional_fix>; blast radius: <what breaks>; risk: <high, medium or low, and why>)` and then, indented under it, what is wrong, where (file and function), and what fixing it takes.

When there is no issue, `unaddressed` is the one word `none`.

End with a JSON object: `built` and `unaddressed` as above, `must_fix` the number of `must_fix` issues in `unaddressed`, and `optional_fix` the number of `optional_fix` issues.
