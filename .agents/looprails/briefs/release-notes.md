Write the release notes for LoopRails, for everything on main since `{{ steps.check.outputs.base }}` (the last looprail release is `{{ steps.check.outputs.previous }}`). Load `.agents/skills/review-persona/SKILL.md` before anything else, and follow it. Change no file.

- Read what changed with `git log --first-parent {{ steps.check.outputs.base }}..HEAD` and `git diff {{ steps.check.outputs.base }} HEAD -- <paths>`. Supply each entry of {{ steps.check.outputs.paths }} as a separate path argument.
- Find the pull requests the merges came from, and the issues they close, with `gh pr list --state merged --search <sha>` and `gh pr view <n> --json title,body,closingIssuesReferences`. Get the repo with `gh repo view --json nameWithOwner`.
- Read the docs the change added or changed (`README.md`, the guide pages in `site/mds/` and the pages of `docs/`) to link a feature to the section that documents it: a GitHub link to the file on main (`blob/main/<path>` under the repo), ending in the section's anchor.
- The file format, the command line, the `--std` protocol, the MCP tools and telemetry have no committed pages: `looprail spec` and the site build them from the code, and this checkout holds no built site. Link a feature of theirs to its section of the site's guide, `https://looprails.skyg.ca/guide/#<anchor>`, building the anchor by this table.

  A slug is a heading in lower case, with `.`, `'` and `’` dropped and `_` and `-` kept as they are. Every other run of characters that are not letters or digits becomes one `-`, and a `-` at either end is trimmed, as `Load rules` → `load-rules` and `Format rules for for_each` → `format-rules-for-for_each`.

  | Section                                     | Anchor                    | Headings from                                        |
  | ------------------------------------------- | ------------------------- | ---------------------------------------------------- |
  | The file format, its opening                | `format`                  |                                                      |
  | A section of the file format                | `format-<slug>`           | the `## ` headings `looprail spec --all` prints      |
  | The command line, its index                 | `cli`                     |                                                      |
  | A command                                   | `command-<words joined by ->`, as `command-runs-resume` |                        |
  | The MCP server, its opening                 | `mcp`                     |                                                      |
  | A section of the MCP server page            | `mcp-<slug>`              | `looprail/sitegen/guide/pages/mcp.md.tmpl`           |
  | An MCP tool                                 | `tool-<name>`             |                                                      |
  | The `--std` protocol, its opening           | `protocol`                |                                                      |
  | A section of the protocol page              | `protocol-<slug>`         | `looprail/sitegen/guide/pages/protocol.md.tmpl`      |
  | A protocol event or reply                   | `event-<name>`, `reply-<name>` |                                                 |
  | Telemetry                                   | `telemetry`               |                                                      |
  | A section of telemetry                      | `telemetry-<slug>`        | `looprail/sitegen/guide/pages/telemetry.md.tmpl`     |

The notes are Markdown, short, and in plain sentences, in two sections:

- `## Features`: only the top-level features a user of LoopRails would notice, one bullet each: what it does in one sentence, with a link to its docs when it has any. Several changes to one feature are one bullet.
- `## Fixes and small changes`: bug fixes, patches and small changes, one short bullet each, ending with the issue it fixes (`#123`) when there is one, else the pull request. Join small changes that belong together.

Leave out a section that has nothing in it, and leave out refactors, tests and CI changes that a user cannot see. No title, no version and no preamble: the release opens with its own name.

- Name the product LoopRails in the prose, in capitals as written here. Keep `looprail` only where it is a command, a file name or a path, such as `looprail run` or `.agents/looprails/`.

End with a JSON object: `notes` is the notes.
