Check whether issue {{ each.number }} of SkyG-Org/LoopRail is still needed: {{ each.title }}. Read it with `gh issue view {{ each.number }} --comments`. Change nothing, and do not comment on or close the issue: the looprail does that.

Read the code as it is on `origin/main` (`git fetch origin` has run): use `git show origin/main:<path>`, `git grep <pattern> origin/main` and `git log origin/main`, never the files of this checkout, which may be behind or hold other work. Follow the issue's own pointers (the files, functions and behaviour it names), then look for the problem or the missing feature in the code.

- `needed` is true when the problem still exists, or the feature is still missing, in whole or in part. When you cannot tell, it is true.
- `needed` is false only when the code on `origin/main` shows the problem is gone or the request is already built. Say where.

`reason` is what you found, in a few sentences with the files and lines, as a person closing the issue would write it. It becomes the closing comment when `needed` is false.

End with a JSON object: `needed` and `reason`.
