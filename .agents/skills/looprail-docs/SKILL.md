---
name: looprail-docs
description: Use when writing or changing a doc in the Looprail repo, a Markdown file, a skill or AGENTS.md, or when a code change makes a doc out of date. It points to the docs that say which file to edit and the rules every doc follows.
---

# Writing docs in this repo

Update the matching doc in the same change as the code.

| Question | Read |
| -------- | ---- |
| Which doc does this change update? | "Which doc to update" in `docs/contributing/development.md` |
| Which file do I edit for a guide, a spec or a reference page? | "Find the file to edit" in `docs/contributing/updating-docs.md` |
| Which rules does every doc follow? | "The rules every doc follows" in `docs/contributing/updating-docs.md` |
| How do I preview and check it? | "Preview it" and "Check it" in `docs/contributing/updating-docs.md` |
| How is the site built, checked and deployed? | `docs/contributing/site.md` |

The guides are `site/mds/`, and the spec and the reference are built from the code. Never edit a generated file by hand: change its source and run `looprail-dev gen`, as the `looprail-codegen` skill says.
