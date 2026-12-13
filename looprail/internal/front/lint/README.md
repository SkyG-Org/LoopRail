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
| No HTML sink fed with markup that is not static, and no `document.write`. A string a script built reaches the page only through `looprail.markup`, by a row of the table below. | `html-sinks.grit`, and the Go test for the table. |
| No literal character of the private use area, U+E000 to U+F8FF, which shows as nothing and an editor may strip: a source writes it as an escape, `\uE000`. | The Go test. |

Biome skips its type inference under a folder named `.cache` or `node_modules`, so a checkout there would pass a floating promise. The test's own cases run under the repo's git-ignored `.tmp/`, so a checkout in such a place fails them.

## HTML sinks

The pages build their HTML as strings, and a lint cannot tell an escaped string from an unescaped one once it sits in a variable. So `html-sinks.grit` holds the line at the sink: a script writes `innerHTML` or `outerHTML` (with `=` or `+=`), or calls `insertAdjacentHTML`, only with a string literal, or a template literal with no substitution. Every other value is an error.

It catches the sink by its name, `el.innerHTML`, by its name quoted in brackets, `el['innerHTML']` or ``el[`innerHTML`]``, and after optional chaining, `el?.insertAdjacentHTML(…)`. A key in brackets that is not a quoted name, `el[k]`, is not caught: the lint cannot know what `k` holds. `document.write` and `document.writeln` are errors whatever they write.

A string a script built crosses into the page through one place, `ts/common/markup.ts`: `looprail.markup.put(el, html)` sets an element's content, and `looprail.markup.add(el, where, html)` inserts at `where`, as `insertAdjacentHTML` does. It is the one file `biome.json` leaves out of the plugin's `includes`, and it escapes nothing: each caller escapes what it passes, or passes HTML a server or markdown-it rendered.

Each script that calls it is a row below, with the number of its calls and why its HTML is safe. `TestEveryMarkupCallIsARowOfTheLintReadme` in `render/tslint_test.go` holds the rows to `markupCalls` there and to the calls in the sources, so a new call fails until someone has read it and added it to both. A script calls the helpers by name, `looprail.markup.put(`, never through an alias, so that each call is counted.

| Script | Calls | Why its HTML is safe |
| --- | --- | --- |
| `ts/simple/page.ts` | 2 | It swaps in the parts of the page as the server rendered them, with Go's `html/template`, which escapes every value, and reads the same HTML through a `<template>` to compare it. It builds no HTML itself. |
| `ts/common/live-header.ts` | 1 | It swaps the header's inputs and status bar into the Expert page as the server rendered them for the Simple page, with Go's `html/template`, which escapes every value. It builds no HTML itself. |
| `ts/common/markdown.ts` | 1 | It takes what `html` renders: markdown-it with `html: false`, so raw HTML shows as text, and rules that escape every text, listing, alt text and reference. A link reaches the page only when `allowed` passes it. |
| `ts/common/json.ts` | 2 | It takes what `value` and `html` draw: every key, string and name goes through `looprail.escape.esc`, a number is what `JSON.stringify` writes of it, and the rest is its own fixed tags, classes and words. |
| `ts/expert/page/line.ts` | 6 | Every page or run value goes through `looprail.kit.esc`, or `encodeURIComponent` in an address. The rest is numbers, the markup `looprail.kit.mini`, `icon` and `defs` draw for one of the format's kinds, and the state: a word of letters the page's own classes carry, so no markup can ride on it. |
| `ts/expert/page/chooser.ts` | 1 | It draws the looprail chooser's rows as strings. Every value read from the page goes through `looprail.kit.esc`, or into an address through `encodeURIComponent`. |
| `ts/expert/line/live-io.ts` | 3 | It takes the In and out button, the head of its modal and what a node took and gave. Every page or run value goes through `looprail.escape.esc`, or `looprail.json` draws it. The rest is the markup `looprail.kit.mini` and `icon` draw for a kind. |
| `ts/expert/line/live-rows.ts` | 2 | It draws the rows, folds and timelines of the Line as strings, with the tracks of `live-track.ts`. Every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day and the markup `looprail.kit.mini`, `icon` and `defs` draw for a kind. |
| `ts/expert/line/live-runs.ts` | 1 | It draws a stop's switch of its runs and why its gate sent the run back as strings. Every run value goes through `looprail.escape.esc`. The rest is numbers and its own fixed words and marks. |
| `ts/expert/notes/live-notes.ts` | 1 | It takes a note's lines as `live-notes-model.ts` writes them, with `looprail.escape.esc` as the escape: every run value, key and path goes through it. The rest is numbers, its own fixed tags and marks, and the class and part a row's kind picks from its own fixed words. |
| `ts/expert/state/live-design.ts` | 3 | It draws the live page's header and view from the run's design event as strings, as render draws a file. Every value of the design and every brief goes through `looprail.escape.esc`. The rest is numbers, its own fixed words and chip names, and the markup `looprail.kit.icon` draws for a kind. |
| `ts/expert/trail/live-trail.ts` | 3 | It draws the trail's head, its jump index and the phone's peek bar as strings. Every page or run value goes through `looprail.escape.esc`, or `looprail.json` draws it. The rest is numbers, times of day, its own words and marks, and what `looprail.kit.mini` draws for a kind. |
| `ts/expert/trail/live-trail-episodes.ts` | 1 | It draws the Episodes view of the trail as strings. Every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day, its own fixed words and marks, the markup `looprail.kit.mini` draws for a kind, and what `looprail.markdown` renders of an agent's text. |
| `ts/expert/trail/live-trail-flat.ts` | 2 | It draws the flat view of the trail as strings: its fixed head, and rows in which every page or run value goes through `looprail.escape.esc`. The rest is numbers, times of day, its own fixed words and marks, and the markup `looprail.kit.mini` draws for a kind. |
