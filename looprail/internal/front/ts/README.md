# The pages' TypeScript

This folder holds the TypeScript of the two web pages `--web` serves, the Simple page and the Expert page, which `looprail render` draws too. It says how the scripts are laid out, built and tested. Plain `tsc` compiles it in strict mode, with no bundler, and Git tracks no compiled script.

## The tree

| Folder | Holds |
| ------ | ----- |
| `common/` | The modules both pages share, such as `escape.ts` (the one `esc`), `markup.ts` (the one way in for built HTML), `values.ts` (secret names), `json.ts` (the value component) and `events.d.ts` (the `--std` events the Simple page reads). `TestEventTypesMatchTheProtocol` holds those to `protocol/events`. |
| `simple/` | The Simple page, with its `tsconfig.json`. |
| `expert/<area>/` | The Expert page, one folder per area, such as `page/` and `shell/`, with one `tsconfig.json` for the page in `expert/`. |
| `stamp/` | The Go command `go generate` runs after `tsc`, below. |
| `tsbuild/` | The Go package `stamp` and the pages' tests read a tsconfig with: its `outDir`, and the hash of the sources it compiles. |
| `load.js` | What the unit tests load the compiled scripts with, from the `outDir` of each page's `tsconfig.json`. |

Each tsconfig takes its files by glob: its own `**/*.ts` and `../common/**/*.ts`. A new file needs no change to a tsconfig.

The types several scripts read are hand-written `.d.ts` files beside them, which `tsc` reads but never emits:

| File | Declares |
| ---- | -------- |
| `expert/core/views.d.ts` | The run's views as the server sends them, such as `LooprailRunView`, `LooprailStepView` and `LooprailRecord`. |
| `expert/core/icons.d.ts` | `looprail.icons` and `looprail.frames`, which `runIconsJS` in `render/favicon.go` puts on the root. |
| `expert/page/views.d.ts` | The steps the Line draws, `LooprailDesignStep`, and the shapes `line.ts` and `page.ts` give, such as `LooprailLine`. |
| `common/modal.d.ts` | The options and the parts of a modal of `live-modal.ts`. |
| `expert/events.d.ts` | The events the scripts send each other with a detail. |

## The shape

Each file is a script, not a module, and puts what it exports in a namespace under one root, `looprail`: `looprail.format`, `looprail.lineFit`. A page carries its scripts one after another, and each adds its namespace to the one `looprail` global.

- `tsc` 7, which the dev shell pins at 7.0.2, has no `amd` or `system` for `--module`, so the files cannot be modules joined by a loader.
- It removed `outFile`: a tsconfig that sets it fails with TS5102. So no page is built as one file, and each page joins its compiled files in Go.
- Every `.ts` compiles to one `.js` of the same base name, which is the name a page carries it by.

## How a page carries its scripts

`tsc` writes each page's files under its Go package, in the `outDir` of the page's `tsconfig.json`, `assets/gen/`, which Git ignores, with the paths they have under `ts/`. Each package embeds the whole of its `assets/`. The tsconfig is the one place that names the folder: `stamp` writes it into the package as `builtDir`, and `load.js` reads it.

- The Expert page: `loadAssets` in `render/design.go` names its scripts by base name, in `pageScripts`, `stateScripts` and `theme-head.js`, and joins them in that order. It reads each from `builtDir`, and from nowhere else. The live set is `live.js`, then `live-answer.js`, which the scripts that answer a request read as they load (`liveHead`), then every other `live*.js` by base name, which `TestTheLiveScriptsLoadInTheirOrder` holds. Two compiled scripts of one base name panic.
- The Simple page: `common` and `scripts` in `web/simple/simple.go` list its compiled files in order: `common/escape.js`, `common/markup.js`, `common/format.js`, `common/kit.js`, `common/values.js`, `common/json.js`, `common/content.js`, `common/markdown.js`, `common/live-chips.js`, `common/live-header.js`, `common/live-modal.js`, `common/live-opctl.js` and `common/theme.js`.
  - Then come `render.SimpleScript`, markdown-it and the Expert page's live scripts that `simpleScripts` in `render/design.go` names, in the live order, as `TestTheSimplePageCarriesItsLiveScriptsInTheLiveOrder` holds. Last comes `simple/page.js`.
- `common/theme.ts` is the Theme dialog of both pages, which the Expert page carries as `theme.js` among its `pageScripts`. `expert/theme/theme-head.ts` applies a stored look before a page the server does not serve paints.
- The Simple page's body is `data-page="simple"`, which runs `live.js` headless: it follows the run's events and starts the scripts that draw the Expert page's requests, modals, controls, outputs and Ask Operator view, and paints none of the header, which the server draws.
- A shared module is carried by each page that lists it. The Expert page carries `escape.js`, `markup.js` and `format.js` first, so every script after them can use them, and `values.js`, `json.js` and `content.js` after `kit.js`.
- The MCP app, `mcpserver/app.html`, carries `escape.js`, `markup.js`, `values.js` and `json.js`, and `json.css`, inlined as it is served, through `render.JSONScript` and `render.JSONStyle`.
- `content.ts` names the addresses of the server's content route, which the Expert page reads through `looprail.live` and the Simple page's Steps panel on Show log.
- The Steps panel is drawn on the server, in `web/simple/steps.go` and `web/simple/assets/page.html.tmpl`, with the headings, section order and `lv-` class names of `expert/detail/live-detail.ts` and `expert/line/live-io.ts`, copied, not shared. `TestTheStepsPanelReadsAsTheExpertPage` in `web/simple` fails when one of those headings or classes is no longer in the Expert page. [What the Simple page does on the server](#what-the-simple-page-does-on-the-server) lists the rest.
- The Simple page draws its values on the server with `render.Value`, the twin of `json.ts`'s `value`. A shared module whose name starts with `live`, as `common/live-chips.ts`, the header's path chips, or `common/live-modal.ts`, is in the Expert page's live set, so its static page leaves it out.
- `common/live-header.ts` folds the sections of the one header the two pages share, keeps the address saying which are open, pins the title row and the status bar. It marks the current entry of the selector of the views, and on the Expert page changes the view in place from it. On the Expert page it draws the header's Ask Operator control, selector, inputs and status bar from the Simple page's changes, at `view`.
- `common/live-opctl.ts` counts the operator's new updates on the badge of the header's Ask Operator control. The server draws the control for both pages from the `op` template of `web/simple/assets/page.html.tmpl`, and the Expert page takes it from the Simple page's changes. A click on it shows the Ask Operator view of `expert/op/live-opview.ts` on either page: the Simple page shows it at `#operator`, in place of the run, from `simple/page.ts`, and the Expert page as a view of its own.
- The control works the same on both pages. `opctl.paint` gives it its label, Close Operator while the view shows, and has `looprail.header.mark` mark no entry of the selector of the views while it shows. `opctl.closeTo` picks where Close Operator returns: the page the view was opened from, else the mode last used in the browser.

## What the Simple page does on the server

The Simple page's own script only swaps in the HTML the server draws, so the helpers that turn a run's progress into words are server-side only on it: Go does their work, and they stay in the Expert page's tree. The Steps panel's script uses `format.dayTime`, which writes the panel's times in the viewer's own time, and `content.output`, which names the output.log Show log reads. Each helper below is server-side only on the Simple page; the Expert page's scripts it carries draw what a person answers or does.

| The Expert page's helper | Its work on the Simple page | What holds the two alike |
| ------------------------ | --------------------------- | ------------------------ |
| `key`, `parent` and `inside` of `expert/records/live-records.ts`, the loop paths | The `progress` package, which builds the tree of loop paths, and `crumb` in `web/simple/view.go` | The replay tests of `web/simple` |
| `values.ts`: `secret`, the mask | `SecretName` and `Mask` in `render/json.go` | `TestDetailsFollowTheSharedRules` |
| `json.ts`: `value`, `lineOf`, `long`, `text`, `clip`, `words`, `summary`, `holds`, `bounded`, the value component | `Value`, `ValueLineOf`, `ValueLong`, `ValueTextOf`, `Words`, `Summary`, `Holds` and `Bounded` in `render/value.go` and `text.Clip`, the same markup, for the Run details card, the header's inputs, the Steps panel, `render/rows.go` and `render/model.go`. `json.js` opens a chip's viewer on every page | `json.test.js` and `TestJSONFollowsTheSharedCases`, over `common/json.cases.json` |
| `json.ts`: `html`, `hide`, `parse`, a value whole as a tree | `JSON`, `HideJSON` and `ParseJSON` in `render/json.go`, the same markup. No page draws a tree on the server now: the viewer draws its tree in the browser with `html` | The same |
| `live-chips.ts`: `relative` and `runId`, the header's relative paths and run id | `relative` and `runID` in `web/simple/head.go`. The head sends each path chip's relative path in `data-rel`, so the Simple page's script computes neither | `live-chips.test.js` and `TestTheHeaderShowsPathsAsTheExpertPageDoes`, over `common/head.cases.json` |
| `markdown.prose`, the rule `expert/detail/live-detail.ts` renders an agent's output by | `prose` in `web/simple/md.go`, which an agent step's Output in the Steps panel uses | Nothing |
| `kit.count`, the run bar's token counts | `count` in `web/simple/runbar.go`, with the meters, totals and folded line of `meters`, `tokens`, `code` and `summed` in `expert/core/live.ts` | `TestCountWritesNumbersAsTheExpertPage` and `TestTheRunBarShowsTheSlotsAndTotals` in `web/simple` |
| `kit.short` | None: the Simple page shows no short path | Nothing |
| The labels, sections and classes of `expert/detail/live-detail.ts` and `expert/line/live-io.ts` | `web/simple/steps.go` and the `detail` template of `web/simple/assets/page.html.tmpl` | `TestTheStepsPanelReadsAsTheExpertPage` |

[#1010](https://github.com/SkyG-Org/LoopRail/issues/1010) asks for the value rules to live once, in `common/`, with Go reusing them.

## Building

Run this in `looprail/`, once in a fresh clone and again after a change to a `.ts` file:

```sh
go generate ./...
```

Each page's package has two `//go:generate` lines: `tsc -p ../ts/<page>`, then `go run ../ts/stamp ../ts/<page>`. The stamp reads the page's `tsconfig.json`, removes each compiled script of its `outDir` whose `.ts` is gone, and writes `ts_gen.go`, which Git ignores. It declares four constants:

- `run_go_generate_in_looprail_first`, which the package refers to, so a `go build` before `go generate` fails with `undefined: run_go_generate_in_looprail_first`. An undefined symbol carries no prose, so its name says the command; the comments above the `//go:generate` lines, and the panic of a script that is not built, say `the page's scripts are not built: run "go generate ./..." in looprail/ (or looprail-dev gen)`.
- `builtDir`, the `outDir` from the package's folder, where the package reads its scripts.
- `builtSources`, the page's tsconfig folder from the root of the module.
- `builtFrom`, the hash of the `tsconfig.json` and the `.ts` files it compiles (`tsbuild.Hash`).

In a test binary, `render` and `web/simple` recompute `builtFrom` as they load their scripts, at package init (`tsbuild.Fresh`). They read the sources at `builtSources` in the checkout the binary was compiled in, wherever it runs, and panic with the words above when the sources changed since the build. A test of any package that imports either fails before it runs, so no test runs on stale scripts. Such packages include `parity`, `cli` and `sitegen/sitetest`, which also read the compiled files on disk. A released binary carries no sources and checks nothing.

`looprail-dev` runs `go generate ./...` before every command that compiles Go, in the checkout or in the staged copy a check makes. The nix packages run it before they build, with `typescript` from nixpkgs, and CI runs it before `go list` and `go test`. Nothing reaches the network.

## Unit tests

A module that decides with no page under it has its tests beside it, as `<name>.test.js`, such as `common/format.test.js`. They run under `node --test` on the compiled scripts.

- A test loads what it tests with `require('<path to ts>/load.js').load('common/format')`, which runs the compiled scripts named, by their path under `ts/` without `.ts`, in one global scope, and returns `looprail`. It finds them in the `outDir` of the page's `tsconfig.json`: `simple/` names the Simple page's, and every other the Expert page's.
- `TestPageModulesInNode` in `render` finds every `*.test.js` under `ts/`, so a new test needs no change to it. A test that fails fails it.
- `common/schema.cases.json` holds the page's reading of an input's text, `kit.schema`, to the run's, `Draft.Check` in `front/confirm` and `FromText`: each case is `{name, schema, text, json | error, page?}`, and `kit.test.js` and `TestAnInputsTextIsReadByTheSharedSchemaCases` run them all.
  - `json` is the JSON the page writes of the value, which the run reads as the same value.
  - `error` is the run's message, where the page's check fails too.
  - A case with `page: "unchecked"` has a pattern only Go reads, such as `\A`, `(?P<n>…)` or `[[:alpha:]]`: the page cannot compile it and passes over it, as it never refuses on a schema rule.
- The tests are JavaScript: the shell has no Node declarations for `tsc`.

## The root

The pages define one global of their own, `looprail`, and every script reads another's namespace from it: `looprail.kit`, `looprail.live`, `looprail.modal`.

- It is one because a script, not a module, can share only through the global scope, and one root keeps the page's names out of `window`, where a name of the browser's or of a test's could clash with them.
- It is a namespace, so `tsc` types each read: a script that calls what another does not export fails the build, which a `window` global typed by hand would not catch.
- A page carries some scripts only some of the time: `live*.js` only on the live page, `state-file.js` only on a page `looprail render` wrote. A script that must know which page it is on checks the root at run time, as `kit.ts` checks `looprail.live`.
- The browser tests read the root too. `TestPageScriptsTypeCheck` checks their calls against the declarations `tsc` emits from this tree, and `TestPagesDefineNoGlobalButTheRoot` fails a page whose scripts define a `window` global of their own.
