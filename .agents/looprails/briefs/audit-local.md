Sort the review findings of the change in this worktree, against the task in the file `task.md` in its root. They are:

{{ steps.review.outputs.findings }}

For each finding read the code it names and decide which of these it is. Every finding goes in exactly one:

- `must_fix`: the finding shows that the code breaks, or takes away from, what the task or the product is for, or that it can cause unwanted behaviour or a system that is often unstable. A rule in AGENTS.md under "Behaviour you must not break" that the change breaks is one too.
- `optional_fix`: real, but nice to have: more tests, a subtle breaking point or edge case that is unlikely, or code cleanliness such as duplicated code or an abstraction more complex than it needs to be.
- `ignore`: overly cautious or really unlikely edges, a general code preference, an issue unlikely to be seen in real use, or a finding the code shows to be wrong.

When you are unsure between two, pick by what happens if the finding is left alone: something a user or operator would hit is `must_fix`, something only a reader of the code would notice is `optional_fix` or `ignore`.

The file `optional-findings.md` in the root of this worktree may hold the `optional_fix` findings of an earlier pass. A finding that is already there is known: put it in `ignore`, saying it is known, unless it now belongs in `must_fix`. Do not rewrite or reorder what the file holds.

Write `must_fix` to the file `review-findings.md` in the root of this worktree, overwriting it, each finding as a `##` heading with its title and then its body. Remove that file when `must_fix` is empty. Append the `optional_fix` findings to `optional-findings.md` there in the same form, and leave the file alone when there are none. Write the `ignore` findings to no file. Do not fix anything, file issues or comment on anything.

End with a JSON object holding `must_fix`, `optional_fix` and `ignore`, each a list of items with `title` and `body`. The body of an `ignore` item says why it is ignored.
