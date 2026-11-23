You divide the codebase of `{{ inputs.repo }}` into features and components, so that every still-needed ticket item can be given one of each. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, and post nothing anywhere.

## Inputs (read only)

- The repo checkout, pinned at commit `{{ steps.fetch.outputs.commit }}`: `{{ steps.fetch.outputs.workdir }}/repo`. Read its tree, its README and docs, and its code. Do NOT run `git checkout`, `pull`, `reset`, `commit`, `stash` or any other write command in it; read-only `git log`, `git grep` and `git show` are fine. Do not change any file in it.
- The items this map must place, for a sense of what the tickets talk about: `{{ steps.fetch.outputs.workdir }}/items.json` (every item) and `{{ steps.fetch.outputs.workdir }}/verdicts/<id>.json` (its verdict; only `KEEP` and `UNSURE` items go on).
- The work folder is `{{ steps.fetch.outputs.workdir }}`. Write nothing anywhere, not even there: the next step writes `components.json` and `components.md` from your answer.

## What to decide

- A **feature** is a user-facing capability: what a person can do with the product, as "run a looprail", "the MCP server" or "install and doctor". Number them `F1`, `F2`, ... and give each a short name, a one- or two-sentence summary that names the commands, flags or behaviours it covers, and the main code paths that implement it, relative to the repo root.
- A **component** is a code area: a package or a set of packages that changes together, as "the spec loader", "the step runners" or "the web front end". Number them `C1`, `C2`, ... with the same fields. A component can serve several features; name them in its summary.
- Every product area sits in exactly one feature and one component. Aim for 8 to 16 of each; fewer for a small repo. Directories that are not product code (agent instructions, the repo's own automation, generated files, editor settings) belong to no feature; mention them in the summary of the component that owns the tooling, or leave them out.
- Each path should exist in the checkout; check with `ls` or `git ls-files`. Group test files and test fakes with the component they test, unless the repo keeps a test-support area of its own, which is then one component.

Look at the whole tree before you decide; do not map only what the items mention. Keep the summaries plain: a person who has not read the code confirms this list in the next step.

## Output

End with a JSON object holding `features`: a list of objects, each with `id` (`F1`, `F2`, ...), `name` (a short name), `summary` (one or two sentences) and `paths` (a list of code paths relative to the repo root); and `components`: a list of the same shape with ids `C1`, `C2`, ....
