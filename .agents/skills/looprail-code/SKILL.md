---
name: looprail-code
description: Use when writing, moving or reviewing Go or Nix code in the Looprail repo. It says where code goes, the code style and how versions are built, by pointing to the development doc.
---

# Writing code in this repo

Read these sections of `docs/contributing/development.md` before you write or move code:

| Question                                             | Section                          |
| ---------------------------------------------------- | -------------------------------- |
| Which package or folder does this code belong in?    | "Where code goes"                |
| Where do the package paths `looprail-dev` runs live? | "The packages looprail-dev runs" |
| How should the code read?                            | "Code style"                     |
| How is the version built?                            | "Versioning"                     |
| Which doc does this change update?                   | "Which doc to update"            |

Then use the `looprail-testing` skill for tests, and the `looprail-codegen` skill when the change touches a generated file.
