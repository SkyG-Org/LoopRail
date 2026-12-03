# Contributing

Thanks for your interest in this project! Your ideas and bug reports really do shape where it goes. This guide explains how contributions work here, because it's a little different from most open source repos.

## Pull requests are turned off on purpose (and you still count)

We don't accept outside pull requests. Outside ideas are welcome. It's just that all the code is written by the maintainer with controlled agents, so it stays consistent. Pull requests get closed, so use Discussions and issues instead.

- **Where your input lands:** the **community bugs** and **community specs** columns on the board. From there, items move to **needs scoping** or **ready for work**, depending on how complete they are.
- **You still count:** if your discussions, issues, or specs get merged, you'll be recognized as an active maintainer, no commits needed. We trace the links from discussion to spec to shipped change.

## Open an issue instead

- **Feature ideas start in Discussions.** Talk them through and settle on a clear shape.
- **Issues are for specs and bugs.** Once a discussion converges, one person files a spec issue summarizing it. Bugs go straight to issues.

**Tip:** try the `file-issue` Looprail before filing. It's optional. It sets the issue type (Bug, Task or Feature) and the label (`new-feature`, `repo-quality` or none) and flags duplicates or overlaps with existing tickets.

Vague ideas and "+1"s are hard to act on, so if your idea isn't ready, start a discussion.

## Exploring ideas in Discussions

GitHub Discussions are enabled on this repo for exactly this purpose. Use them for open-ended feature requests and for extending what the project can do.

Discussions let people go back and forth, refine an idea, and spot when several people want similar things, all before anyone commits to a spec. That's much better than five slightly different issues asking for the same feature.

Once an idea has support or a clear shape, file a spec issue that summarizes it and links back to the discussion.

## Writing a good spec

A spec describes behavior you'd like the project to have. A good spec covers:

- **The problem:** what you're trying to do, and why it's hard or impossible today.
- **The proposed behavior:** how it should work from a user's point of view.
- **Example usage (ideally):** commands, config, or code showing how you'd use it.
- **Edge cases (ideally):** tricky inputs, failure modes, or interactions with existing features.

If the spec came out of a discussion, link to it. You don't need to design the implementation. Focus on what it should do, not how to code it.

## Writing a good bug report

A bug report should be reproducible. Please include:

- **What happened:** the actual behavior, including error messages or logs.
- **What you expected:** the behavior you thought you'd get.
- **Environment:** OS, version of this project, and any relevant tool versions.
- **Steps to reproduce:** the smallest set of steps that triggers the bug.

If we can reproduce it, we can fix it.

## What happens after you open an issue

The maintainer reviews every issue and bug report. Related issues are grouped together, since several people often describe the same need in different ways. The maintainer then writes their own implementation using their own controlled set of agents.

That means not every spec will be built exactly as written. Some get merged with others, some get adjusted to fit the project's design, and some may not fit at all. Either way, your issue helps decide what gets built and how it should behave.

## Why this model

CI on outside pull requests is expensive, and many contributors, especially agent-driven ones, can turn a codebase into spaghetti. So the maintainer writes all the code with controlled agents to keep the design coherent, and the community sets the direction. Community bugs and specs feed into that same agent loop.

## Your role, in short

You bring the feedback on what the project should do: ideas in Discussions, specs and bugs in issues. The maintainer handles turning that into code. It's a split that keeps the project moving fast while still being shaped by the people who use it.

Thanks for helping make it better!

## The Roadmap Github Project

All future work and progress is tracked in the [Looprails: Roadmap](https://github.com/orgs/SkyG-Org/projects/15/views/1). We currently hold the following columns:

- **Follow Up**: tickets automatically submitted by maintainer agents, these are generated as issues are completed via various internal looprails, and are triaged by the maintainer.
- **Community**: these include specs and bugs reported by the community, all contributions should flow into Looprails through here.
- **Needs Scoping**: incomplete ideas or tickets that require additional scoping, usually created by the core maintainers.
- **Ready for Work**: ready tickets for future work, tickets land here when they are fully scoped, but for one reason or another, the maintainers cannot pick up the work on them right away.
- **Planned Next (Simple)**: fully scoped tickets, that are simple in nature and be worked on via a simple inexpensive looprail.
- **Planned Next (Complex)**: fully scoped tickets, that are more complex in nature and may require to be split-up as part of a more expensive looprail.
