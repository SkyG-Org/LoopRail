# Repository checks

Enter `nix develop`. Every check runs independently as `looprail-dev check <name>`;
`looprail-dev check all` runs every check and reports all failures. These commands
report rather than fix files. Use `looprail-dev lint all` to fix formatting,
`looprail-dev gen` to regenerate contracts, and `go mod tidy` from `looprail/` to
fix dependency metadata. Review those changes yourself.

| Name          | What runs                                                                                                                                                     |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `conflicts`   | No unmerged file, and no line in a tracked or untracked file that starts with a conflict marker (`<<<<<<<` or `>>>>>>>`)                                    |
| `go-format`   | `gofmt -l`; fails when any Go file needs formatting                                                                                                           |
| `nix-format`  | `nixpkgs-fmt --check` on repository Nix files                                                                                                                 |
| `vet`         | `go vet ./...`                                                                                                                                                |
| `staticcheck` | `staticcheck ./...`                                                                                                                                           |
| `tidy`        | `go mod tidy -diff`; fails on untidy go.mod/go.sum without rewriting them                                                                                     |
| `generated`   | `TestSpecMatchesTheCommittedFiles` plus `internal/docgen/guidedoc` tests; checks the generated spec pages in `docs/spec/` (stale, missing or extra), schema, PROTOCOL, MCP and guide without rewriting them. `TestNoTrackedFileHoldsTheRetiredName` also fails when a tracked file holds the project's former name, in any case |
| `format`      | `internal/docgen/specdoc`, `spec`, `spec/rules` and `spec/tmpl` tests: schema/loader agreement, documented examples, load errors through rules, field and rule coverage |
| `std`         | All `internal/front/std` tests, including wire field coverage and accepted replies                                                                            |
| `mcp`         | All `internal/front/mcpserver` tests, including catalog/tool/state agreement                                                                                  |
| `acp`         | `internal/agent/harness` tests except `TestClaude*` and `TestACPContract*`; fake ACP processes, including `TestOpaqueArgv` with literal spaces, quotes, shell metacharacters and a newline |
| `shell`       | `TestShell*` in `internal/run/kinds`: typed outputs through LOOPRAIL_OUTPUTS, quoting, and an absolute LOOPRAIL_CURRENT_RUN_DIR containing steps                        |
| `tooling`     | `nix/dev/looprail-dev/check_test.nu`: failure files, `check list`, staged snapshot isolation, hooks and completions, the packages file                   |
| `nix-build`   | `nix build --no-link --no-update-lock-file …#looprail` when Nix or dependency inputs changed; validates the package and vendorHash                            |
| `security`    | `govulncheck ./...` for known vulnerabilities in reachable dependencies, then `gitleaks` for secrets: the history of a checkout, or the files of a `--staged` snapshot |

The packages of `generated`, `format`, `std`, `mcp`, `acp` and `shell`, with
their `-run` and `-skip` filters, come from `nix/dev/go-packages.toml`, which
looprail-dev reads from the checkout under check (the index snapshot with
`--staged`) every time. A change that moves a Go package updates that file, and
the installed looprail-dev runs the new paths without re-entering `nix develop`.
The `tooling` check fails when a path it lists is not in the checkout.

Go check runs use `-count=1` and a five-minute per-package timeout. The ACP check
does not call a paid model or depend on credentials. These are regression checks
of the current contracts, not proof of backwards compatibility or a replacement
for reviewing intentional format/protocol changes. They do not enforce design,
comment quality, all documentation obligations, or deterministic concurrency by
static analysis. Keep the rules in the testing skill. The broader final gates
remain `looprail-dev lint all`, `looprail-dev gen --check` and
`looprail-dev test affected`; the latter can include external integration tests.
`gen --check` fails when generating changes a tracked file, or adds, removes or
rewrites an untracked one, so a spec page left out of Git or one the generator
removes fails it too.

## Harness contract tests

`TestACPContract*` in `internal/agent/harness` start each built-in harness with
its recipe argv through `harness.Start`, in a temporary directory, and assert that
initialize agrees on the ACP version the SDK speaks and that `session/new`
returns a session id. They catch a harness that renames its stdio command, drops
`session/new` or changes initialize. They look for these binaries on PATH:

| Test                     | Binary and argv     |
| ------------------------ | ------------------- |
| `TestACPContractClaude`  | `claude-agent-acp`  |
| `TestACPContractCodex`   | `codex-acp`         |
| `TestACPContractGrok`    | `grok agent stdio`  |
| `TestACPContractGoose`   | `goose acp`         |
| `TestACPContractPi`      | `pi-acp`            |

`nix develop` provides `claude-agent-acp`; the others come from the machine. A
test whose binary is missing skips with `<binary> is not on PATH`, or fails when
`LOOPRAIL_HARNESS_TESTS=1` is set. The claude test also prompts once, against a
fake Anthropic API. The others call no model, and a harness that is not logged in
may refuse `session/new` with ACP's auth_required error, which passes. A handshake
has 30 seconds; `TestACPContractFailsOnABrokenCommand` starts `grok` without
`agent stdio` and checks the handshake fails rather than hangs. They run their
harnesses with your own environment and configuration, so they are left out of
the `acp` check and run with `looprail-dev test`.

## HTTP contract tests

`looprail/internal/agent/httpagent/contract_test.go` checks what the HTTP client sends to
and reads from a chat completions server, against an `httptest` server that
answers with the replies in `testdata/`. `TestOllamaContract` checks that a request
goes to `POST {endpoint}/chat/completions` with `model` and `messages` and no
`Authorization`. `TestOllamaDefaultsToTheLocalDaemon` checks the default endpoint,
`http://127.0.0.1:11434/v1`. `TestOpenAICompatibleContract` checks the same for
`openai-compatible`, plus `Authorization: Bearer` with the key from `auth_env`.
Both read `choices[0].message.content` and ignore fields they don't know. They
always run and need no daemon or API key.

`TestLiveOllama` (in `live_test.go`) asks the ollama at `OLLAMA_HOST`, or
`127.0.0.1:11434` by default, for its tags and asks its models of 4 GiB or less,
smallest first, for `{}`. A model that cannot run, because it fails to load, runs
out of memory or has a bad parameter in its own Modelfile, passes the turn to the
next one. The test skips when nothing answers `/api/tags` with a tag list, no
small model can run, or a model does not reply within two minutes. Any other error
from `/v1/chat/completions`, such as a 404, a 400 or 422 about the request, or a
reply it cannot decode, fails it: ollama changed the API and the client needs to
catch up. `go test -short` skips it. Nothing calls api.openai.com or OpenRouter.
With `LOOPRAIL_HARNESS_TESTS=1` each of those skips is a failure instead; only
`-short` still skips it.

## System One live tests

`TestLive*` in `looprail/internal/systemone/live_test.go` talk to the real System
One API at `https://api.typesafe.ai/v1`, through the `jev` backend from
`systemone.Lookup("jev")`.

- They need `TYPESAFE_API_KEY`.
- They skip under `-short`, when `TYPESAFE_API_KEY` is not set, and when the API
  is overloaded or unreachable.
- With `LOOPRAIL_HARNESS_TESTS=1` every skip except `-short` is a failure.
- The weekly contract-tests workflow does not run them: its jobs have no API key.

## Scheduled contract job

`.github/workflows/contract-tests.yml` runs these contract tests weekly, and by
hand with `gh workflow run contract-tests`, never on a push or pull request. One
job per tool installs its latest release, unpinned on purpose, puts it first on
PATH and runs that tool's tests with `LOOPRAIL_HARNESS_TESTS=1`:

| Job      | Installs                                                            | Runs                                                              |
| -------- | ------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `claude` | `@agentclientprotocol/claude-agent-acp` from npm                    | `TestACPContractClaude`                                           |
| `codex`  | `@agentclientprotocol/codex-acp` from npm                           | `TestACPContractCodex`                                            |
| `grok`   | `grok-build` from nixpkgs-unstable                                  | `TestACPContractGrok`, `TestACPContractFailsOnABrokenCommand`     |
| `goose`  | `goose-cli` from nixpkgs-unstable                                   | `TestACPContractGoose`                                            |
| `pi`     | `pi-acp` and `@mariozechner/pi-coding-agent` from npm               | `TestACPContractPi`                                               |
| `ollama` | `ollama` from nixpkgs-unstable, serving `qwen2.5:0.5b` it pulls     | the `internal/agent/httpagent` tests matching `Contract` or `Live` |

The runners are NixOS, where a downloaded release binary does not run, so the
tools npm does not ship come from nixpkgs-unstable as it is on the day of the
run. The npm jobs also link that day's `node` next to the tools, since the dev
shell has none and the npm bins need it. The job needs no API keys: a harness that is not logged in passes on ACP's
auth_required error from `session/new`. A job that fails opens the issue
`Contract test failed: <tool>` with the end of its log, or comments on it when
it is already open.

## The checks looprail

`.agents/looprails/checks.toml` takes one optional input, `worktree`, the checkout
to check (`.` by default, the directory looprail runs in). It runs `looprail-dev check list`,
which prints `{"checks":[{"name":"go-format"}, ...]}`, then one
`looprail-dev check {{ each.name }}` per name with `for_each`, so the runner runs
them at once. Run it inside `nix develop`.

A failed `looprail-dev check <name>` exits 1 and writes its output to
`.tmp/checks/<name>.failure`, also with `--staged`; a passing one removes that
file. The looprail's gate accepts exit 1, so one failure does not stop the
others, and any other exit asks a person. Its last step,
`looprail-dev check list --failed`, outputs `failures`: each failed check's name
and failure file, empty when all passed. `check all` runs the checks one after
another and exits 1 if any failed. `.tmp/` is ignored by Git. Two runs of the
same check in one checkout share its failure file.

## Pre-commit setup

The flake supplies pre-commit. Installation is explicit, never a shell
startup side effect:

```sh
nix develop
pre-commit validate-config
pre-commit install
```

Inspect existing hooks and `git config --get core.hooksPath` before installation.
Do not overwrite another hook manager or change that setting blindly. Pre-commit
normally chains existing hooks; coordinate installation if this checkout already
uses a manager. No hooks or user Git configuration are installed by the checks.

All named checks are separate local hooks in `.pre-commit-config.yaml`. Each
enters the Nix environment and runs `looprail-dev check <name> --staged`. A commit
therefore checks the index, including staged additions and deletions, not all
files visible in the working directory. You can also run one yourself:

```sh
looprail-dev check tidy --staged
pre-commit run
```

Pre-commit temporarily hides unstaged tracked edits, but does **not** hide
untracked files. Each check additionally exports the index with `git
checkout-index` to a fresh temporary directory, so neither untracked source nor
unstaged edits can satisfy a staged test. The export does not stage anything,
create commits, change branches, or manage a stash. It is removed on completion.
Even `pre-commit run --all-files` uses the index with these hooks; use plain
`looprail-dev check all` to test work in progress. Stage new check tooling before
trying its staged form. Do not edit the index concurrently with a hook run.
Ignored local caches/config are absent from snapshots; checks must not require
them. Git submodules are not exported recursively (this repository has none).

The staged Nix build uses a path flake of that export so newly staged files are
included without needing a commit. The path flake receives HEAD's commit timestamp
(epoch for an initial commit) as `lastModified` metadata; its revision is `dirty`,
not a release Git revision. Nix's normal Git-flake build in the working checkout
omits untracked files; the standalone build check refuses untracked Nix/Go build
inputs rather than silently validating an incomplete source tree. Stage reviewed
inputs yourself; checks never do this for you.

`nix-build` selects on `flake.nix`, `flake.lock`, everything under `nix/`, and
`looprail/go.mod`/`go.sum`, including deletions. Hooks compare the index to HEAD
(and support the initial commit). Standalone checks compare to the merge-base
with origin/main plus local/untracked changes, falling back to HEAD. To build
regardless of that selection, run `nix build .#looprail`. When dependency changes
cause a hash mismatch, update `vendorHash` in `flake.nix` to the reported `got:`
hash after reviewing the dependency update. Nix packaging skips tests; the
contract and affected tests run separately.

The first run may fetch Nix inputs, Go modules and build dependencies and can be
slow or fail without network/cache access. A successful build validates the
current platform, not all supported platforms. Snapshot exports also trade some
extra disk I/O for index correctness. Hooks are local and opt-in, can be bypassed,
and are not a server-side merge or security boundary.
