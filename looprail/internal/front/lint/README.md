# The lint of the pages' TypeScript

`../biome.json` lints every `.ts` file under `looprail/internal/front/`, wherever it lies, with the `biome` that `nix develop` provides. It leaves out `render/testdata/` and every git-ignored file. The compiled output is `.js`, which the config never reads. `render/tslint_test.go` runs it, as part of `looprail-dev check web`, and holds the same files to the rules biome has no rule for.

## The rules

| Rule | Enforced by |
| --- | --- |
| No `any`, unless a `// biome-ignore lint/suspicious/noExplicitAny: <why>` says why. Biome fails a suppression with no reason. | `noExplicitAny`, `noImplicitAnyLet` |
| No unused code. | `noUnusedVariables`, `noUnusedImports`, `noUnusedFunctionParameters`, `noUnusedPrivateClassMembers`, `noUnusedLabels`, `noUnreachable` |
| No floating promise: await, return or `void` it. | `noFloatingPromises`, `noMisusedPromises` |
| No `// @ts-ignore`. | `noTsIgnore` |
| No `// @ts-nocheck`. | The Go test: biome has no rule for it. |
| A namespace is written with `namespace`, never `module`. | `useNamespaceKeyword` |
| A `///` directive is only `/// <reference path="..." />`. tsconfig sets the types and the libs. | The Go test: biome has no rule for it. |
| No suppression in a source but of an `any`. Every other exception goes in `biome.json`. | The Go test. |
| No HTML sink fed with markup that is not static. | `html-sinks.grit` |

Biome skips its type inference under a folder named `.cache` or `node_modules`, so a checkout there would pass a floating promise. The test's own cases run under the repo's git-ignored `.tmp/`, so a checkout in such a place fails them.

## HTML sinks

The pages build their HTML as strings, and a lint cannot tell an escaped string from an unescaped one once it sits in a variable. So `html-sinks.grit` holds the line at the sink: a script writes `innerHTML` or `outerHTML` (with `=` or `+=`), or calls `insertAdjacentHTML`, only with a string literal, or a template literal with no substitution. Every other value is an error.

A script whose HTML is safe for a reason the lint cannot see is an exception: `biome.json` leaves its path out of the plugin's `includes`, and the list below says why. The exception covers the file, so add one only after you have read every sink in it.

| Script | Why its HTML is safe |
| --- | --- |
| `ts/simple/page.ts` | It swaps in the parts of the page as the server rendered them, with Go's `html/template`, which escapes every value. It builds no HTML itself. |
| `ts/common/live-header.ts` | Its one sink swaps the header's inputs and status bar into the Expert page as the server rendered them for the Simple page, with Go's `html/template`, which escapes every value. It builds no HTML itself. |
| `ts/common/markdown.ts` | Its one sink takes what `html` renders: markdown-it with `html: false`, so raw HTML shows as text, and rules that escape every text, listing, alt text and reference. A link reaches the page only when `allowed` passes it. |
| `ts/common/json.ts` | Its one sink, in `view`, takes what `html` draws: every key, string and name goes through `looprail.escape.esc`, a number is what `JSON.stringify` writes of it, and the rest is its own fixed tags, classes and words. |
| `ts/expert/page/line.ts` | Every page or run value goes through `looprail.kit.esc`, or `encodeURIComponent` in an address. The rest is numbers, the markup `looprail.kit.mini`, `icon` and `defs` draw for one of the format's kinds, and the state: a word of letters the page's own classes carry, so no markup can ride on it. |
| `ts/expert/page/chooser.ts` | It draws the looprail chooser's rows as strings. Every value read from the page goes through `looprail.kit.esc`, or into an address through `encodeURIComponent`. |
| `ts/expert/line/live-io.ts` | Its sinks take the In and out button, the head of its modal and what a node took and gave. Every page or run value goes through `looprail.escape.esc`, or `looprail.json` draws it. The rest is the markup `looprail.kit.mini` and `icon` draw for a kind. |
| `ts/expert/line/live-rows.ts` | It draws the rows, folds and timelines of the Line as strings, with the tracks of `live-track.ts`. Every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day and the markup `looprail.kit.mini`, `icon` and `defs` draw for a kind. |
| `ts/expert/line/live-runs.ts` | It draws a stop's switch of its runs and why its gate sent the run back as strings. Every run value goes through `looprail.escape.esc`. The rest is numbers and its own fixed words and marks. |
| `ts/expert/notes/live-notes.ts` | Its one sink takes a note's lines as `live-notes-model.ts` writes them, with `looprail.escape.esc` as the escape: every run value, key and path goes through it. The rest is numbers, its own fixed tags and marks, and the class and part a row's kind picks from its own fixed words. |
| `ts/expert/state/live-design.ts` | It draws the live page's header and view from the run's design event as strings, as render draws a file. Every value of the design and every brief goes through `looprail.escape.esc`. The rest is numbers, its own fixed words and chip names, and the markup `looprail.kit.icon` draws for a kind. |
| `ts/expert/trail/live-trail.ts` | It draws the trail's head, its jump index and the phone's peek bar as strings. Every page or run value goes through `looprail.escape.esc`, or `looprail.json` draws it. The rest is numbers, times of day, its own words and marks, and what `looprail.kit.mini` draws for a kind. |
| `ts/expert/trail/live-trail-episodes.ts` | It draws the Episodes view of the trail as strings. Every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day, its own fixed words and marks, the markup `looprail.kit.mini` draws for a kind, and what `looprail.markdown` renders of an agent's text. |
| `ts/expert/trail/live-trail-flat.ts` | It draws the flat view of the trail as strings. Every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day, its own fixed words and marks, and the markup `looprail.kit.mini` draws for a kind. |
