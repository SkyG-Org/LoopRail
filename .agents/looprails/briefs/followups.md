File one GitHub issue in SkyG-Org/LoopRail for the issues that the work on issue {{ inputs.issue }} did not address, using the github-issues skill in .agents/skills.

The issues are in the file `unaddressed.md` in the root of this worktree: a numbered list, already ranked by blast radius and risk with the worst first, each marked `must_fix` or `optional_fix`. If the file is missing or empty, file nothing.

The title is `Follow ups for #{{ inputs.issue }}: {{ inputs.slug }}`. In the body:

- Link issue #{{ inputs.issue }} and the pull request for the branch {{ inputs.branch }}.
- List every issue of the file, in the file's order and numbered as there, each with its title, whether it is `must_fix` or `optional_fix`, its blast radius, its risk, what is wrong and where, and what fixing it takes. Say above the list that it is ranked by blast radius and risk. Leave none out and add none.
- When the list holds a `must_fix` issue, say so in the first line of the body, and set the Priority field by the worst one.

End with a JSON object: `url` is the new issue's URL, or `none` when you filed nothing.
