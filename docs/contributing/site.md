# The website

This page covers the website: what it publishes and from which source, the layout of `site/` and of its generator, how to build and preview it, the layout and look its pages share, the version label, the link check, how it is deployed and how it is checked. It ends with the landing page's ride and how it keeps render's look.

## What is published

One Go program, `looprail/sitegen`, builds the four pages of the site from `site/` and the code. `nix build .#looprail-site` ([`nix/packages/looprail-site.nix`](../../nix/packages/looprail-site.nix)) runs it and adds the four files it serves beside them.

| Path | Is | Built from |
| ---- | -- | ---------- |
| `index.html` | Home, the landing page | `site/templates/landing/body.html`, with `site/static/landing/` |
| `docs/index.html` | Docs: Quick start, Install and the cookbook of recipes | `site/templates/docs/body.html`, with `site/static/docs/`, `site/mds/quickstart.md` and `site/mds/install.md` |
| `cheatsheet/index.html` | The cheat sheet | `site/templates/cheatsheet/body.html`, with `site/static/cheatsheet/` |
| `guide/index.html` | Spec: the guides, the file format, its proposals and the reference | The code and `site/mds/`, through `sitegen/guide` ([The spec page](#the-spec-page)) |
| `install.sh` | The install script | `nix/packages/install.sh`, copied as it is |
| `og.gif` | The animated picture of every page's link preview, 1200 × 630 px, listed first | `assets/og.gif`, copied as it is |
| `og.png` | Its still, 1200 × 630 px, listed second and X's `twitter:image` | `assets/og.png`, copied as it is |
| `looprail-<major>.schema.json` | The file format's JSON Schema | `looprail/looprail.schema.json`, named after the last part of its `$id` |

- The site's address is `https://looprails.skyg.ca`, the address of the schema's `$id` in `looprail/internal/docgen/specdoc/spec.go`, so an editor can fetch the schema. Moving the site changes that `$id`, and the text of Home's install command a test holds to it.
- Pages serves the same files, so the schema is also at `https://skyg-org.github.io/LoopRail/looprail-<major>.schema.json`. That is `SchemaURL` in `looprail/internal/install/tombi.go`, which `looprail install` writes into a project's `tombi.toml`. Moving Pages changes it, and `release_test.go` holds its file name to the `$id`'s.
- The downloads are not on the site. They are the files of the latest GitHub release, at `https://github.com/SkyG-Org/LoopRail/releases/latest/download/`, which is `base` in `install.sh`. Home and Docs link each one, `SHA256SUMS` and [the releases page](https://github.com/SkyG-Org/LoopRail/releases).
- Home's install command names the host the page was served from, and the site's address when the page is opened from disk.
- Each page's head carries its description and the Open Graph tags of a link preview, from `pages` in `sitegen/build/build.go`. The preview's address and picture name the site's address, `build.Address`, since a preview needs a full one.

## The layout

| Path | Holds |
| ---- | ----- |
| `site/templates/layout.html` | The head, with the script that applies the saved look, the header and the footer of every page |
| `site/templates/<page>/body.html` | A page's body, where `<page>` is `landing`, `docs`, `cheatsheet` or `guide` |
| `site/static/site.css`, `site/static/site.js` | The shared look, the Theme button's dialog and the version label, on every page |
| `site/static/<page>/` | A page's own CSS and JS |
| `site/mds/` | The hand-written guides, in Markdown. [Updating the docs](updating-docs.md#1-find-the-file-to-edit) says which page shows each |
| `site/out/` | The built site. Git ignores it |
| `looprail/sitegen/main.go` | The command: its flags, and the files it declares served beside the pages |
| `looprail/sitegen/build` | Builds the pages from the site folder: the layout, the bodies, the static files and the template functions. Its package doc says how to add to a page |
| `looprail/sitegen/guide` | Builds the spec page's body from the code and the checkout |
| `looprail/sitegen/guide/pages/` | The templates of the reference: the command line, a command, the MCP server, the stdio protocol and telemetry |
| `looprail/sitegen/highlight` | Colours code blocks into `tk-*` spans at build time |
| `looprail/sitegen/linkcheck` | Checks the built pages' links ([The link check](#the-link-check)) |
| `looprail/sitegen/sitetest` | The tests of the built site ([How it is checked](#how-it-is-checked)) |

The build reads, beside `site/`, the examples of `docs/examples/` and the diagrams of `assets/diagrams/`, so the Nix package gets the whole of `site/`, `docs/` and `assets/`.

The bodies of Home, Docs and the cheat sheet are hand-written in `site/templates/` and `site/static/`, and edited in place. The cookbook's first text came from the page at <https://gist.github.com/hermenix/77b448c0aabe25f7ad0bb78135e11ca1>, revision `7cd13e88`.

## Building and previewing it

| Run | Does |
| --- | ---- |
| `looprail-dev gen site` | A dev build into `site/out/`, its label `dev` |
| `looprail-dev gen site --version <YYYY.M.D>` | A release build, its label that version, linking the release's page |
| `looprail-dev gen site --watch` | Builds, then builds again each time a file under `site_sources` of [`nix/dev/go-packages.toml`](../../nix/dev/go-packages.toml) changes, until Ctrl-C |
| `nix build .#looprail-site` | What a deploy publishes, at the commit's day ([Where the version is set](#where-the-version-is-set)) |

- Open `site/out/index.html`, or any page under `site/out/`, in a browser, and reload it after a build. Links between pages are relative, so the site works from disk, under `/` and under a sub-path such as `/LoopRail/`.
- The generator itself is `go run ./sitegen` from `looprail/`, with `--version`, `--site`, `../site` by default, and `--out`, `<site>/out` by default.
- A failed build writes nothing and names each problem with its page. Under `--watch`, fix the source and the next save builds again.

## The shared layout and look

- Every page is `templates/layout.html` around its body. Both are `html/template`s given a `Data` of `sitegen/build`: the page, its title, the version, the nav and `Root`, the path back to the site's root, so a body links Docs as `{{.Root}}docs/`.
- The header holds the wordmark, the version label under it, the nav (Home, Docs, Cheatsheet, Spec) with the current page marked, the Theme button and a GitHub link after it. The footer repeats the nav.
- Each page is self-contained: `site.css` and `site.js`, then each `.css` and `.js` of `static/<page>/` in name order, are inlined into it.
- `{{markdown "name.md"}}` renders `site/mds/name.md` with `lrinfo`'s renderer, keeping its relative links, such as `../guide/#steps`. `{{example "tidy/tidy.toml"}}` shows that file of `docs/examples/` as a code block.
- The build highlights every code block whose content is text into `tk-*` spans, which `site.css` colours, so no page needs a tokeniser script. A block that already holds markup is left as it is.
- The Theme button opens the run pages' Theme dialog, with three choices: Mode, Style and Colour vision. A change shows at once and is saved at once in `localStorage`, under the keys render's pages use: `looprail-theme`, `looprail-theme-style` and `looprail-color-vision`. The head script applies them before the page paints.

## The version label

The header shows the built version under the wordmark: `dev` on a dev build, and on a release build the `YYYY.M.D`, linking the release's GitHub page.

- It is the one request a page makes to another site. `site/static/site.js` asks GitHub's API for the latest release, `build.Latest`, once a visit, and swaps its tag and page into the label.
- It keeps the answer in `sessionStorage` under `looprail-release`, so the other pages of the visit ask nothing.
- When GitHub does not answer, or refuses, as with a 403, the label keeps the built version, and nothing is logged.

## Where the version is set

- `flake.nix` passes `version = versions.day` to `looprail-site.nix`. That is the one place it is set.
- `versions.day`, in `nix/packages/version.nix`, is the bare `YYYY.M.D` of the commit's UTC date.
- The package runs `sitegen --version "${version}"`, and the build holds no marker to replace. So two builds of one commit give the same output, and another version changes only the label and its link.

## The link check

`sitegen/linkcheck` checks the four pages before the build writes any, and the build writes nothing when it fails:

- Every link between pages and every anchor lands on a page or an id of the site. A link to a served file, `install.sh` or the schema, lands too: `served()` in `sitegen/main.go` declares them.
- No page loads anything from another site but `build.Latest`.
- Home's `guide/#<anchor>` links are left out, and `TestTheSpecPageHoldsItsSections` in `sitetest/guide_test.go` holds each to an anchor of the spec page instead.

## The spec page

`guide.Body` of `sitegen/guide` builds the spec page's body on every build, and `templates/guide/body.html` places it. It reads the checkout the site folder is in:

- the file format, its load rules, its kinds, the proposals of `looprail/lrp/proposals/`, the migration guides of `looprail/lrp/migrations/` and the changelog, from `specdoc.All`, the same pages `looprail spec` serves;
- the command line, from `cli.HelpDocument`, the MCP server, from `mcpserver.Catalog`, the stdio protocol, from `events.Protocol`, and telemetry, from `internal/telemetry`, each through its template in `sitegen/guide/pages/`;
- the guides of `site/mds/` that `splitGuides` and `wholeGuides` in `guide.go` name, with the diagrams of `assets/diagrams/` they draw, and each `<div data-file="path"></div>` line filled with that file of `docs/examples/`.

A link between them becomes the anchor of its target on the page. A guide may also link a page of the site by the path the spec page reaches it at, as `../docs/` for a recipe: the link stays as written, and the link check holds its anchor against that page. The build fails on:

- a link to a Markdown file the page does not hold, an in-page link with no anchor, or a relative link of a guide to a file that is not there;
- a section of a guide in no group of the contents;
- a page of `site/mds/` the page neither shows nor leaves to Docs, as `onDocs` does `quickstart.md` and `install.md`;
- a looprail of `docs/examples/` that does not load;
- a command's section that does not match its node's flags and exit codes.

The proposals, migrations and changelog keep pi as history, and the page shows it as goose: `git grep -n -w -E 'pi|pi-acp' -- site/` must find nothing.

## Deploying it

`.github/workflows/pages.yml` deploys the site to GitHub Pages:

- It runs when a release tagged `looprail-*` is published, which the release looprail does ([Releasing](development.md#releasing)). To deploy a release again, run it by hand with the tag, `looprail-<YYYY.M.D>`. It refuses any other tag.
- It checks the tag out and builds `.#looprail-site` on the self-hosted NixOS runners. It fails when the output holds a symlink or lacks a page, `install.sh`, `og.gif`, `og.png` or the schema.
- The deploy job alone may write to Pages, in the `github-pages` environment, which must allow the tag pattern `looprail-*`. One deploy runs at a time, and one in progress is never cancelled.
- The release looprail publishes with a person's `gh`, so the release event starts the workflow. A release a `GITHUB_TOKEN` published would start none.

Pages serves the site at `https://skyg-org.github.io/LoopRail/`, with no custom domain. Caddy serves `https://looprails.skyg.ca`: it keeps the telemetry collector at `/t/v1` and proxies everything else to Pages.

To build the site a release deployed:

```sh
git checkout looprail-2026.12.2
nix build .#looprail-site
```

## The landing page

One rail runs down the page, and the one-eyed robot rides it. In the hero it rides the `change` [looprail](../../site/mds/glossary.md#looprail), is rejected once at review, goes back to code along the dashed path, and ships. Below the hero it rides to each section's chip as the reader scrolls, and its eye follows the pointer.

- The reader is in the last section whose top has passed a line 42% down the window, or the top of the hero's rail when that is higher. So the hero's tour plays at the top of the page however tall the window is. At the page's foot the reader is in the last section.
- At a chip the robot waits on the rail just above it, so its body clears the section's label and title.
- The loop's right leg keeps clear of the page's edge, so the robot, which rides outside the loop, stays on screen at a phone's width.
- The rail is redrawn when the page's width or height changes, as when the operator disclosure opens or closes. A ride in progress goes on from where the robot is to its stop on the new rail. A phone's address bar showing or hiding changes neither, so it only moves the reading line.
- The robot is drawn only when it, the lit span of track or its eye changed.

| Section | Shows |
| ------- | ----- |
| Hero | The pitch, and the `change` looprail as a rail. |
| Start | Installing, an agent starting a run through [MCP](../../site/mds/glossary.md#mcp), and `looprail run --web`. |
| Watch | The [operator](../../site/mds/glossary.md#operator), in a disclosure open by default, and a mock of the run page that loops: a failed check sends the run back, with the Trail and working Pause, Resume and Kill. Its parts keep their size as their text changes, so the page keeps its height. |
| Read | The `change` looprail as the Line, with eleven callouts that highlight the TOML they come from: the steps, then its named agents, a timeout and retry, its [run state](../../site/mds/glossary.md#run-state) and its operator, which sit in a panel below the track. The TOML is coloured by token. |
| Why | Why a looprail beats a skill, a card per feature. |
| Spec | A card per part of the spec, each a link into the guide. |

- The `change` looprail was written for the page. A test loads it, so it stays a valid file.
- With `prefers-reduced-motion`, nothing drifts, pulses or rides, and the mock holds its first steps. The robot still makes the hero's tour and goes to each chip as the reader scrolls, but in hops. It appears at the next stop, and the track it skipped stays lit until the next hop. The stops pass, run and fail as in the full ride, and it waits at each stop as long as the ride there would have taken.
- The TOML's tokens take render's kind colours: `--k-decision-model` for table headers, `--k-inputs` for keys, `--k-api` for strings, `--accent` for `{{ }}` templates, `--k-human` for numbers and `--k-mcp` for booleans. Each reads at 4.5:1 or more on `--code` in both themes. The tokens are spans inside the callouts' spans, so the text loads as it is.
- On a phone the header and the figure are not sticky, and the figure scrolls sideways in its own box.

## Render's look

Every page shares the look of the pages `looprail render` writes, and tests hold it there rather than a copied file:

- A custom property a page sets that render sets too has render's value. The keyframes it shares with render, which `reusedKeyframes` in `sitetest/look_test.go` names per page, are render's by name and value. Each icon it draws, and its favicon, are render's.
- Home draws the step kinds with its own copy of render's kit, in `site/static/landing/landing.js`. `testdata/kit.js`, run by node, holds it to render's compiled `escape.js` and `kit.js`, which `go generate` writes under `looprail/internal/front/render/assets/gen/`.
- Home's mock tags its Trail's records as the run page's Trail does.
- `site.css` keeps a copy of the ten styles and the three colour-vision blocks of render's `theme.css`, which the Theme dialog picks. `TestTheSiteKeepsTheRunPagesStyles`, in `sitetest/tokens_test.go`, holds each block, and every token in it, to `theme.css`, and the site's `:root` to the tokens it shares with `theme.css`'s `:root`.

## How it is checked

The `web` check runs the tests of `looprail/sitegen/...`, and the `nix-build` check builds `looprail-site` when what it is built from changes ([Repository checks](checks.md)). The tests in `looprail/sitegen/sitetest` build the four pages and test the built site:

- Every page shares render's look, as [Render's look](#renders-look) says (`look_test.go`).
- Every page's header shows the built version's label under the wordmark, linking the release's page, and a GitHub link after the Theme button.
- A page asks another site for nothing but the latest release's address, which linkcheck holds to the built pages. What a page may link on another site, `mayLink` limits to this repository, its `CONTRIBUTING.md`, its releases page and the files and tags of its releases, on every page but the spec, whose guides link the agents' and tools' own docs.
- Home holds each section (hero, start, watch, read, why, spec), each with its chip.
- Home's markup is balanced, and its `change` looprail loads, its highlight tags stripped.
- Home loads nothing from another site.
- Home and the docs page link every file of the latest release and no other download. `install.sh` and the docs page's [Install](../../site/mds/install.md) download from the same address. Home's install command names the site's address, and the schema's `$id` is a plain `https` address at `/looprail-<major>.schema.json` (`release_test.go`).
- The docs page opens on Quick start, then Install, then the recipes, each with its section and a link in the list, holds no tokeniser script, cheat sheet or version marker, loads nothing from another site, and highlights its TOML and shell blocks at build time.
- With GitHub's answer stubbed, the label swaps to the answer's; on a failure or a 403 it keeps the built version, with nothing logged.
- The header's height and the label's place and look hold in light and dark, wide and narrow, and a second page of the visit asks GitHub nothing.
- Headless Chromium drives Home at 1200 and 375 px, light and dark, with reduced motion, and in a window 2057 px tall that shows several sections at the top, served over HTTP. `testdata/guard.js` fails on an error the page throws or logs, a rejection, or a request to another site but the latest release, which it answers. `testdata/home.js`, renamed from render's `testdata/site.js`, then checks:
  - The hero's tour plays, also in the tall window, and with reduced motion it plays in hops, with the robot never seen between stops.
  - The robot goes to each chip and stops clear of the heading's text. Its body stays inside the page's width all along the track.
  - A rebuild during a ride does not make the robot jump, and the ride ends at the chip where it is now.
  - The page keeps its height while the mock plays a whole loop.
  - Each kind of TOML token has its own colour and reads at 4.5:1 or more on the `pre`.
  - The Theme button opens its dialog with focus on Mode, under the button or, on a phone, as a sheet across the bottom with 44 px controls. Dark, Moss and Deuteranopia show at once and are saved in `localStorage`. Escape and a click on the backdrop close it and give the focus back, and Reset forgets the choices.
  - Home loaded again has the chosen look before its body's first script runs, and Docs has it once loaded.
  - These checks take longer than render's, so they get a virtual time budget of 36 s.
- Home's own scripts, `site/static/landing/*.js`, and the scripts the browser tests serve type-check with what the tests put on `window` (`landing_test.go`).
- The spec page holds its sections (the format, its load rules, each interface's reference and the hand-written guides), holds none of the docs page's sections, names goose and not pi, loads nothing from another site, and its TOML blocks are coloured.
- In `sitegen/guide/browser_test.go`, headless Chromium draws the spec page in light and dark, and fails on an error, a search that finds nothing, a missing entry of the contents, a background of the wrong theme or uncoloured code.
- `TestEveryPageInTheBrowser` in `sitetest/browser_test.go` opens every page of the build in headless Chromium, served over HTTP, at 1280 and 375 px, light, dark and with reduced motion. A Content-Security-Policy on each served page blocks every request to another site, and `testdata/guard.js` answers the one request left, GitHub's latest release, and fails on anything the page throws, logs or fetches off it. `testdata/pages.js` checks the nav in header and footer, the brand, the GitHub link, the version label, the rails and the highlighting.

The `site` workflow, `.github/workflows/site.yml`, runs on a pull request that touches `site/`, `looprail/sitegen/`, render's `assets/` folder, `docs/`, `assets/`, `flake.nix`, `nix/packages/**` or the workflow, on main, and by hand. It builds `.#looprail-site` and checks the pages the build writes:

- `vnu` validates all four pages. Its two filters drop a false report on `var()` inside `color-mix()`, and on the trailing slash on void elements the templates write.
- One step checks that no page loads a file from another site.
- Headless Chromium screenshots every page at 1200 and 375 px, light and dark, beside the landing page's whole-page shots at both widths. They are the `site-screenshots` artifact of the run.
