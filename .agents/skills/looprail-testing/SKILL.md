---
name: looprail-testing
description: Use when choosing which tests to run for a change to the Looprail repo, or when a test is flaky or races. It points to the doc that maps a change to the `looprail-dev test` mode and states the rules for writing deterministic tests and for keeping them small and few.
---

# Choosing and writing tests

| Question | Read |
| -------- | ---- |
| Which `looprail-dev test` mode fits this change? | "Tests" in `docs/contributing/development.md` |
| How do I keep a test deterministic under `-race`? | The rules at the end of the same section |
| Should it be a unit test, or a case in an existing integration test? | "Tests stay small and few" in the same section |
| How does a test keep telemetry off, or turn it on against a fake collector? | The telemetry line of "Where code goes" in `docs/contributing/development.md` |
| Why did a contract or live test skip, and how do I make a skip fail? | "Harness contract tests", "HTTP contract tests" and "System One live tests" in `docs/contributing/checks.md` |
| What does a green run not prove? | "What the tests leave out" in `docs/contributing/checks.md` |

Run tests inside `nix develop`, through `looprail-dev test <mode>`.

Tests never send telemetry. A test that needs it on uses `telemetrytest`, whose fake collector receives the events.

Tests never reach the desktop: notifications are off in a test binary. A test that checks what a run notifies sets `LOOPRAIL_NOTIFY_TEST_SINK` to a file, as "Where code goes" in `docs/contributing/development.md` says.
