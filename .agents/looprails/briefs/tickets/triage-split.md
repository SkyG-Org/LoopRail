You split one GitHub issue of `{{ inputs.repo }}` into items. You are a step of a looprail: do the work yourself, start no looprail, file no ticket, call no `gh` command that writes, and commit or push nothing.

The work folder is `{{ steps.fetch.outputs.workdir }}`. The directory you run in is a checkout of the repo: read it as much as you need to understand the issue, and change nothing in it. Write nothing anywhere: your answer is your last message.

Read first:

- `{{ steps.fetch.outputs.workdir }}/ticket.md`: issue #{{ inputs.issue }}, "{{ steps.fetch.outputs.title }}", with its body and every comment.
- `{{ steps.fetch.outputs.workdir }}/open.json`: the open issues labelled `feature`, the open issues titled `Fix: ...`, and the roadmap project's items. You do not place items against them; that is the next step. Read it only to use the same words for what the repo already names.

Split the issue into items, one per distinct thing it asks for or reports, in the order they appear. A comment that adds a new ask is an item too; a comment that only discusses one is not. One item is fine when the issue asks one thing. Do not invent asks the issue does not make.

For each item:

- `k`: its number from 1, in the order the items appear.
- `kind`: `finding` for something wrong or missing that the issue observed, `request` for something it asks for.
- `text`: the item in one to three sentences, self-contained, so a reader who has not seen the issue understands it.
- `category`: one of `test enhancements`, `code clean up`, `new feature`, `feature enhancement`, `security issue`, `other`.
- `difficulty`: `easy`, `medium` or `hard`, as you judge from the checkout.
- `reason`: one sentence on why it is its own item, or why the issue is only one item.

End with a JSON object holding `items`: the list of items, each with `k`, `kind`, `text`, `category`, `difficulty` and `reason`.
