---
name: looprail-testing
description: Use when choosing which tests to run for a change to the LoopRail repo, or when a test is flaky or races. It points to the doc that maps a change to the `looprail-dev test` mode and states the rules for writing deterministic tests.
---

# Choosing and writing tests

| Question | Read |
| -------- | ---- |
| Which `looprail-dev test` mode fits this change? | "Tests" in `docs/development.md` |
| How do I keep a test deterministic under `-race`? | The rules at the end of the same section |
| Why did a contract or live test skip, and how do I make a skip fail? | "Harness contract tests", "HTTP contract tests" and "System One live tests" in `docs/checks.md` |

Run tests inside `nix develop`, through `looprail-dev test <mode>`.
