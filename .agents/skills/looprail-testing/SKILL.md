---
name: looprail-testing
description: Use when choosing which tests to run for a change to the LoopRail repo, or when a test is flaky or races. It maps a change to the `looprail-dev test` mode and states the rules for writing deterministic tests.
---

# Choosing and writing tests

Run through `looprail-dev test <mode>` inside `nix develop`. Outside it, `go` is not on the PATH, and the tests that need `claude-agent-acp`, `tsc` or `chromium` skip themselves, and so do the `TestACPContract*` tests for a harness binary that is not on PATH (`codex-acp`, `grok`, `goose`, `pi-acp`), so the run proves less. Those four come from the machine, not from `nix develop`; `LOOPRAIL_HARNESS_TESTS=1` turns that skip into a failure, and so does it for `TestLiveOllama` without an ollama to talk to (see [Harness contract tests](../../../docs/checks.md#harness-contract-tests)) and for the System One live tests in `internal/systemone` without `TYPESAFE_API_KEY` (see [System One live tests](../../../docs/checks.md#system-one-live-tests)). The weekly `contract-tests` workflow sets it and installs the latest of each tool ([Scheduled contract job](../../../docs/checks.md#scheduled-contract-job)).

| Mode       | Runs                                                                                                                                                                                                                                                   | Use it                                      |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------- |
| `unit`     | `go test ./...` from `looprail/`                                                                                                                                                                                                                       | while editing                               |
| `affected` | the packages the branch's changes reach: the changed packages, everything importing them, and the packages whose tests read a changed file (`read_by_tests` in `nix/dev/go-packages.toml`, such as `.agents/looprails/` and `docs/looprail-install.md`); everything when `go.mod`, `go.sum` or the flake changed | before every push; the local gates run this |
| `race`     | `affected` with `-race`                                                                                                                                                                                                                                | to prove a race fix on the test itself      |
| `all`      | `go test -count=1 ./...`                                                                                                                                                                                                                               | a full run with nothing from the cache      |

Narrow a run with `--run <pattern>`, `--count N` and `-v`, or name packages after the mode. To prove a race fix, run the test itself: `looprail-dev test race --run TestName --count 20 ./internal/run/engine`. One passing run proves nothing.

Rules for deterministic tests under `-race`:

- Call `t.Error` and `t.Fatal` only from the test's own goroutine (cleanups count). A goroutine sends its result over a channel, and the test checks it.
- Don't add a package-level var as a knob for tests. Put the value on the struct, or in an unexported option that defaults to the production constant.
- Wait for background work with `waitfor.WaitFor`, never with one read straight after a related event or a fixed sleep.
- A harness whose work outlives the test, such as a process that writes after the test returns, registers a `t.Cleanup` after `t.TempDir()` that settles the work and waits for it within a bound. Otherwise the work can write after the dir is gone, or hang the test.
- Prove a race fix with `looprail-dev test race --run <Test> --count 20 <pkg>`. One passing run proves nothing.
