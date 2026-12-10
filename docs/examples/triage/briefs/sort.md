These are the TODO and FIXME comments of `{{ inputs.target }}`, each with its file, line and text:

{{ steps.list.outputs.items }}

Read the code around each one, and change nothing. Decide whether it is worth fixing now: a small, clear change that its comment fully describes. One that needs a design decision, a large change or knowledge you do not have is for later.

End your reply with a JSON object holding `options`: one entry per comment, in the order above, each with:

- `id`: the comment's file and line, as `<file>:<line>`.
- `label`: what fixing it means, in a few words.
- `description`: one sentence on why it is worth fixing now or not.
- `group`: `Worth fixing now` or `Leave for later`.
- `selected`: true when its group is `Worth fixing now`.
- `file`, `line` and `text`: as the comment's entry above gives them.
