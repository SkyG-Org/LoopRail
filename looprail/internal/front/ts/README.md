# The pages' TypeScript

This folder holds the TypeScript of the two web pages: the Simple page of `--web2` and the Expert page of `--web`. It says how the scripts are laid out, built and tested, and how a script still in JavaScript is ported. Plain `tsc` compiles it in strict mode, with no bundler, and Git tracks no compiled script.

## The tree

| Folder | Holds |
| ------ | ----- |
| `common/` | The modules both pages share, such as `format.ts` (times of day and durations) and `escape.ts` (the one `esc`), and `events.d.ts`, the `--std` events the Simple page reads, which `TestEventTypesMatchTheProtocol` in `web2` holds to `front/events`. |
| `simple/` | The Simple page, with its `tsconfig.json`. |
| `expert/<area>/` | The Expert page, one folder per area, such as `page/` and `shell/`, with one `tsconfig.json` for the page in `expert/`. |
| `stamp/` | The Go command `go generate` runs after `tsc`, below. |
| `load.js` | What the unit tests load the compiled scripts with. |

Each tsconfig takes its files by glob: its own `**/*.ts` and `../common/**/*.ts`. The Expert one also takes `../../render/testdata/globals*.d.ts`, the declarations of the scripts still in JavaScript. A new file needs no change to a tsconfig.

## The shape

Each file is a script, not a module, and puts what it exports in a namespace under one root, `looprail`: `looprail.format`, `looprail.lineFit`. A page carries its scripts one after another, and each adds its namespace to the one `looprail` global.

- `tsc` 7, which the dev shell pins at 7.0.2, has no `amd` or `system` for `--module`, so the files cannot be modules joined by a loader.
- It removed `outFile`: a tsconfig that sets it fails with TS5102. So no page is built as one file, and each page joins its compiled files in Go.
- Every `.ts` compiles to one `.js` of the same base name, so a compiled script stands in for the hand-written one of that name.

## How a page carries its scripts

`tsc` writes each page's files under its Go package, in `assets/gen/`, which Git ignores, with the paths they have under `ts/`. Each package embeds the whole of its `assets/`.

- The Expert page: `loadAssets` in `render/design.go` names its scripts by base name, in `pageScripts`, `stateScripts` and `theme-head.js`, and joins them in that order. It reads each from `assets/gen/` first, and from `assets/js/` while the script is still JavaScript there. The live set is `live.js` first, then every other `live*.js` of both folders by base name. Two compiled scripts of one base name panic.
- The Simple page: `scripts` in `web2/web2.go` lists its compiled files in order, `common/format.js` then `simple/page.js`.
- A shared module is carried by each page that lists it. The Expert page carries `escape.js` and `format.js` first, so every script after them can use them.

## Building

Run this in `looprail/`, once in a fresh clone and again after a change to a `.ts` file:

```sh
go generate ./...
```

Each page's package has two `//go:generate` lines: `tsc -p ../ts/<page>`, then `go run ../ts/stamp ../ts assets/gen`. The stamp removes each compiled script whose `.ts` is gone, and writes `ts_gen.go`, which Git ignores and which declares `run_go_generate_in_looprail_first`. The package refers to it, so a `go build` before `go generate` fails with `undefined: run_go_generate_in_looprail_first`: the compiler's own message names the command.

`looprail-dev` runs `go generate ./...` before every command that compiles Go, in the checkout or in the staged copy a check makes. The nix packages run it before they build, with `typescript` from nixpkgs, and CI runs it before `go list` and `go test`. Nothing reaches the network.

## Unit tests

A module that decides with no page under it has its tests beside it, as `<name>.test.js`, such as `common/format.test.js`. They run under `node --test` on the compiled scripts.

- A test loads what it tests with `require('<path to ts>/load.js').load('common/format')`, which runs the compiled scripts named, by their path under `ts/` without `.ts`, in one global scope, and returns `looprail`.
- `TestPageModulesInNode` in `render` finds every `*.test.js` under `ts/` and `render/nodetest/`, so a new test needs no change to it. A test that fails fails it.
- The tests are JavaScript: the shell has no Node declarations for `tsc`.

## Porting a script

`line-fit.ts` and `live-outline.ts` show the pattern each later port follows:

- Write `expert/<area>/<name>.ts` with the base name of `render/assets/js/<name>.js`, and delete the `.js`. The page carries it in the same place, with no change to `design.go`.
- Put what it exports in a namespace under `looprail`, such as `looprail.lineFit`.
- Keep the `window` global the scripts still in JavaScript call, as an alias of the namespace: `window.looprailLineFit = looprail.lineFit`. The last task of #930 removes them all.
- A shared module in `common/` compiles for the Simple page too, whose tsconfig reads no `globals*.d.ts`. It assigns its alias through `window as Window & { LooprailKit?: unknown }`, as `kit.ts` does: the Expert build checks the value against the type its globals file declares, and the Simple build takes any value.
- Move its Node test beside it, loading it with `load.js`.
- What still calls it is declared in `render/testdata/globals*.d.ts`, which the Expert tsconfig reads.
