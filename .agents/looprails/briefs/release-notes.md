Write the release notes for LoopRails, for everything on main since `{{ steps.check.outputs.base }}` (the last looprail release is `{{ steps.check.outputs.previous }}`). Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. Change no file.

- Read what changed with `git log --first-parent {{ steps.check.outputs.base }}..HEAD` and `git diff {{ steps.check.outputs.base }} HEAD -- {{ steps.check.outputs.paths }}`.
- Find the pull requests the merges came from, and the issues they close, with `gh pr list --state merged --search <sha>` and `gh pr view <n> --json title,body,closingIssuesReferences`. Get the repo with `gh repo view --json nameWithOwner`.
- Read the docs the change added or changed (`README.md`, the guide pages in `site/mds/` and the pages of `docs/`) to link a feature to the section that documents it: a GitHub link to the file on main (`blob/main/<path>` under the repo), ending in the section's anchor.
- The file format, the command line, the `--std` protocol, the MCP tools and telemetry have no committed pages: `looprail spec` and the site build them from the code. Link a feature of theirs to its section of the site's guide, `https://looprails.skyg.ca/guide/#<anchor>`, taking the anchor from `site/out/guide/index.html`, which `looprail-dev gen site` writes.

The notes are Markdown, short, and in plain sentences, in two sections:

- `## Features`: only the top-level features a user of LoopRails would notice, one bullet each: what it does in one sentence, with a link to its docs when it has any. Several changes to one feature are one bullet.
- `## Fixes and small changes`: bug fixes, patches and small changes, one short bullet each, ending with the issue it fixes (`#123`) when there is one, else the pull request. Join small changes that belong together.

Leave out a section that has nothing in it, and leave out refactors, tests and CI changes that a user cannot see. No title, no version and no preamble: the release opens with its own name.

- Name the product LoopRails in the prose, in capitals as written here. Keep `looprail` only where it is a command, a file name or a path, such as `looprail run` or `.agents/looprails/`.

End with a JSON object: `notes` is the notes.
