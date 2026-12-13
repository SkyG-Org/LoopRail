---
name: looprail-code
description: Use when writing, moving or reviewing Go or Nix code in the Looprail repo. It says where code goes, the code style and how versions are built, by pointing to the development doc.
---

# Writing code in this repo

Read these sections of `docs/contributing/development.md` before you write or move code:

| Question                                             | Section                          |
| ---------------------------------------------------- | -------------------------------- |
| Which package or folder does this code belong in?    | "Where code goes", then the package's doc comment, with `go doc ./internal/<pkg>` |
| Where do the package paths `looprail-dev` runs live? | "The packages looprail-dev runs" |
| How should the code read?                            | "Code style"                     |
| How is the version built?                            | "Versioning"                     |
| Which doc does this change update?                   | "Which doc to update"            |

Then use the `looprail-testing` skill for tests, and the `looprail-codegen` skill when the change touches a generated file.

## Changing a front end

A front end, the page, the TUI or the MCP server, shows only what `front/model` holds and does only what a reply can say. To change what one shows or does, start at `internal/protocol/events`, then follow "When you change a front end" in `docs/contributing/parity.md`: it says what each consumer, MCP answer field, reply, tool, resource and element needs, and `looprail-dev check parity` fails until each has it.
