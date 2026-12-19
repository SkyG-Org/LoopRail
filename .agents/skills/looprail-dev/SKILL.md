---
name: looprail-dev
description: Use when you need to format, lint, vet, staticcheck, test or regenerate files in the Looprail repo. It covers the `looprail-dev` command that `nix develop` puts on the PATH, which wraps all of them.
---

# Using `looprail-dev`

`looprail-dev` is in `nix develop` (source: `nix/dev/looprail-dev/`, nushell modules). Run it from anywhere in the repo. Use it instead of typing `gofmt`, `staticcheck` or `go run` of the generator by hand, so you run the same steps the local gates do.

Run `looprail-dev --help` for its commands, and `looprail-dev <command> --help`, such as `looprail-dev test --help` or `looprail-dev merge start --help`, for what one does and its flags. The help is the reference: read it before you call a command you have not used. A bare `looprail-dev`, or a group such as `looprail-dev merge` with no action, prints the help on stderr and exits 2, and an unknown word prints one `is not a command` line and exits 2.

Run `looprail-dev gen`, with no word after it, to regenerate the generated files, the two JSON Schemas, the Python protocol module `python/src/looprail/protocol.py` and the Python model `python/src/looprail/looprail_model.py`, and `looprail-dev gen site` to build the website from `site/` into `site/out/` (Git ignores it). `--version` makes a release build of the site and none a dev build, and `--watch` builds it again each time a source of the site changes.

The day-to-day commands are `check`, `hook`, `auto-fix`, `lint`, `test`, `gen`, `diff`, `scratch`, `run` and `demo`. The rest are the shell steps of the looprails in `.agents/looprails/`. "Environment" in `docs/contributing/development.md` says how the commands are laid out.

Use `auto-fix toml-format` to format TOML, and `check toml-format` and `check toml-lint` to check it.

See [Repository checks](../../../docs/contributing/checks.md) for checks, Git hooks and auto-fixes. [Development](../../../docs/contributing/development.md) covers testing and generation.

`looprail-dev` runs the main checkout's scripts, not your worktree's: "Environment" in `docs/contributing/development.md` says how to run a branch's scripts instead.

The help and the shell completions of `looprail-dev` are generated from the commands' signatures by `nix/dev/looprail-dev/cli.nu`, so a new command or flag needs nothing updated by hand: update this file only when it names a command.
