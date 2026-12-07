# The website

This page covers the website: the landing page, the docs and the guide page the generator builds from the code, what the `looprail-site` package publishes, where the version is set, how it is deployed, how the landing page keeps render's look, and how it is checked.

## What is published

`nix build .#looprail-site` (`nix/packages/looprail-site.nix`) builds the site. It builds `looprail/sitegen` and runs `sitegen --version <day> --site <tree>/site --out`, where the tree holds the whole of `site/`, `docs/` and `assets/`.

| Path | Holds |
| ---- | ----- |
| `index.html` | The landing page, built from `site/templates/landing/body.html`. |
| `docs/index.html` | The docs: the task-based cookbook and its cheat sheet, built from `site/templates/docs/body.html`. |
| `cheatsheet/index.html` | The cheat sheet on its own, built from `site/templates/cheatsheet/`. |
| `guide/index.html` | The guide, built from the code and the checkout by `sitegen/guide.Body` ([The generator](#the-generator)). |
| `install.sh` | `nix/packages/install.sh`, which downloads from the latest GitHub release. |
| `looprail-<major>.schema.json` | `looprail/looprail.schema.json`, named after the last part of its `$id`. |

- The site's address is `https://looprails.skyg.ca`, the address of the schema's `$id`, in `internal/docgen/specdoc/spec.go`, so an editor can fetch the schema.
- The downloads are not on the site. They are the files of the latest GitHub release, at `https://github.com/SkyG-Org/LoopRail/releases/latest/download/`, which is `base` in `install.sh`. The page links each one, `SHA256SUMS` and [the releases page](https://github.com/SkyG-Org/LoopRail/releases).
- The page's other links are relative, `docs/`, `docs/#<anchor>`, `guide/#<anchor>` and `install.sh`, so they work wherever the site is served, under `/` or under `/LoopRail/`. The header's Docs button goes to the docs, and Spec and the section links go into the guide.
- The page's install command names the host the page was served from. Its text for a page opened from disk is the site's address, and a test holds it to the schema's `$id`.
- Moving the site changes the schema's `$id` and that text.
- Run the generator and open its output to preview it: `looprail-dev gen site`, then `site/out/index.html`.

## The generator

`looprail/sitegen` builds four pages (Home, Docs, Cheatsheet, Spec) from `site/templates/`, `site/static/` and `site/mds/` into `site/out/`, which Git ignores. `looprail-dev gen site` runs it: `--version <YYYY.M.D>` makes a release build, none a dev build.

- A page is `templates/layout.html` around a body, `templates/<page>/body.html`, whose data links to another page and shows the version.
- The header shows the built version as a label under the wordmark, on a release build linking the release's GitHub page, and a GitHub link after the theme toggle. `site/static/site.js` asks GitHub's API (`api.github.com`) for the latest release once a visit, keeps the answer in `sessionStorage` under `looprail-release`, and swaps it into the label; when GitHub does not answer or refuses, the built version stays. So the pages are no longer wholly self-contained: a visit makes that one request to another site.
- A body renders Markdown from `site/mds/` with `{{markdown "name.md"}}` and shows a file of `docs/examples/` with `{{example "tidy/tidy.toml"}}`.
- The build highlights every code block into `tk-*` spans, which `site/static/site.css` colours.
- The landing body is the landing page itself, cut from `site/index.html`: `templates/landing/body.html` holds its markup, with its own CSS and JS in `site/static/landing/`.
- The docs body is the cookbook, a partial cut from `site/docs.html`: `templates/docs/body.html` holds its markup, with its CSS and JS in `site/static/docs/`, and `{{markdown}}` renders its Quick start and Install sections from `site/mds/quickstart.md` and `site/mds/install.md`. `{{markdown}}` keeps the Markdown's relative links, such as `../guide/`, which the docs page's links into the guide rely on.
- The cheatsheet body is the docs page's sheet built out on its own, with its CSS and JS in `site/static/cheatsheet/`.
- The spec body comes from `sitegen/guide.Body(root)`, which `build.Options.Guide` passes and `templates/guide/body.html` shows; `root` is the checkout the site folder is in. `guide.Body` renders the whole page from the code and from that checkout.
- Its parts come from the code, each through its template in `sitegen/guide/pages/`: the file format from `specdoc.All`, the commands from `cli.HelpDocument`, the MCP server from `mcpserver.Catalog`, the stdio protocol from `events.Protocol` and telemetry from `internal/telemetry`. The guides of `site/mds/` and the diagrams of `assets/diagrams/` of that checkout come beside them.
- The build checks the pages with `sitegen/linkcheck` before it writes any, and writes nothing when a check fails; its error names each link with its page. Every internal link and anchor must land, and a page loads nothing from another site but `build.Latest`, the header's version-label fetch. The files the package serves beside the pages, `build.Options.Served` in `sitegen/main.go` — `install.sh` and the schema — are declared too, so a link to one lands.
- The build fails on a link to a Markdown file the page does not hold, on an in-page link with no anchor, on a relative link of a guide to a file that is not there, and on a section of a guide in no group of the contents. It also fails on a page of `site/mds/` the page neither shows nor leaves to the docs page, on a looprail of `docs/examples/` that does not load, and on a command's section that does not match its node's flags and exit codes.
- `nix build .#looprail-site` builds and runs the generator, so it publishes the generator's output, not the static pages ([What is published](#what-is-published)).

## The docs and the guide

- `site/docs.html` is one self-contained page: the cookbook, one task per recipe, and the cheat sheet at `#sheet`. It carries render's CSS, icons and robot inline, and loads nothing from another site. Its source is the page at <https://gist.github.com/hermenix/77b448c0aabe25f7ad0bb78135e11ca1>, revision `7cd13e88`, with its header note removed and the version marker added in a footer. Edit it in place.
- The guide page the site serves is generated from the code by sitegen (`guide.Body`): [The generator](#the-generator) covers it. `site/guide.html` stays as the static source the guide templates were cut from.
- The hand-written guide sources are `site/mds/`. A change to them reaches the spec page `looprail-dev gen site` builds.
- The guide embeds the LRP proposals, migrations and changelog, which keep pi as history, so name `goose` in place of pi there too: `git grep -n -w -E 'pi|pi-acp' -- site/` must find nothing.

## Where the version is set

The build holds no version marker to replace:

- `flake.nix` passes `version = versions.day` to `looprail-site.nix`. That is the one place the version is set. `versions.day`, from `nix/packages/version.nix`, is the bare `YYYY.M.D`, which the site shows as the label under the wordmark.
- The build passes it to the generator: `sitegen --version "${version}"`.
- So two builds of one commit give the same output, and another version changes only the label.

## Deploying it

`.github/workflows/pages.yml` deploys the site to GitHub Pages:

- It runs when a release tagged `looprail-*` is published, which the release looprail does ([Releasing](development.md#releasing)). To deploy a release again, run it by hand with the tag, `looprail-<YYYY.M.D>`. It refuses any other tag.
- It checks the tag out and builds `.#looprail-site` on the self-hosted NixOS runners. It fails when the output holds a symlink or lacks `index.html`, `docs/index.html`, `cheatsheet/index.html`, `guide/index.html`, `install.sh` or the schema.
- The deploy job alone may write to Pages, in the `github-pages` environment, which must allow the tag pattern `looprail-*`. One deploy runs at a time, and one in progress is never cancelled.
- The release looprail publishes with a person's `gh`, so the release event starts the workflow. A release a `GITHUB_TOKEN` published would start none.

Pages serves the site at `https://skyg-org.github.io/LoopRail/`, with no custom domain. Caddy serves `https://looprails.skyg.ca`: it keeps the telemetry collector at `/t/v1` and proxies everything else to Pages.

To build the site a release deployed:

```sh
git checkout looprail-2026.12.2
nix build .#looprail-site
```

## The page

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

The page carries render's look rather than a copy that could drift:

- The page carries five files of render's look as they are: `theme.css` from `looprail/internal/front/render/assets`, and `theme-head.js` and `theme.js` compiled from `looprail/internal/front/ts/expert/theme/`, plus `escape.js` and `kit.js` compiled from `looprail/internal/front/ts/common/`, as `go generate` writes them to `render/assets/gen/`. A change to one is copied into the page.
- The page's own styles reuse the state colours of `live.css` and the keyframes `drift`, `rl-pulse`, `live-pulse`, `rail-r` and `rail-flash` by name and value, and render's icons and favicon.
- The theme button saves the choice as `looprail-theme`, as render's page does.

## How it is checked

The `nix-build` check in [Repository checks](checks.md) builds `looprail-site` and `looprail-release` when what they are built from changes.

The tests in `looprail/sitegen/sitetest` build the four pages and test the built site:

- Every page shares render's look: every custom property it sets that render sets too has render's value, the keyframes it shares with render are render's, each icon it draws is render's and its favicon is render's (`look_test.go`).
- Every page's header shows the built version's label under the wordmark, linking the release's page, and a GitHub link after the theme toggle.
- A page asks another site for nothing but the latest release's address, which linkcheck holds to the built pages. What a page may link on another site, `mayLink` limits to this repository, its `CONTRIBUTING.md`, its releases page and the files and tags of its releases, on every page but the spec, whose guides link the agents' and tools' own docs.
- Home holds each section (hero, start, watch, read, why, spec), each with its chip.
- Home's markup is balanced, and its `change` looprail loads, its highlight tags stripped.
- Home's mock tags its Trail's records as the run page's Trail does (`look_test.go`).
- Home loads nothing from another site.
- Home and the docs page link every file of the latest release and no other download. `install.sh` and the docs page's [Install](../../site/mds/install.md) download from the same address. Home's install command names the site's address, and the schema's `$id` is a plain `https` address at `/looprail-<major>.schema.json` (`release_test.go`).
- Linkcheck still leaves Home's `guide/#<anchor>` links out, but `TestTheSpecPageHoldsItsSections` in `looprail/sitegen/sitetest/guide_test.go` holds that every one lands on an anchor of the built spec page.
- The docs page opens on Quick start, then Install, then the recipes, each with its section and a link in the list, holds no tokeniser script, cheat sheet or version marker, loads nothing from another site, and highlights its TOML and shell blocks at build time.
- With GitHub's answer stubbed, the label swaps to the answer's; on a failure or a 403 it keeps the built version, with nothing logged.
- The header's height and the label's place and look hold in light and dark, wide and narrow, and a second page of the visit asks GitHub nothing.
- Headless Chromium drives Home at 1200 and 375 px, light and dark, with reduced motion, and in a window 2057 px tall that shows several sections at the top, served over HTTP. `testdata/guard.js` fails on an error the page throws or logs, a rejection, or a request to another site but the latest release, which it answers. `testdata/home.js`, renamed from render's `testdata/site.js`, then checks:
  - The hero's tour plays, also in the tall window, and with reduced motion it plays in hops, with the robot never seen between stops.
  - The robot goes to each chip and stops clear of the heading's text. Its body stays inside the page's width all along the track.
  - A rebuild during a ride does not make the robot jump, and the ride ends at the chip where it is now.
  - The page keeps its height while the mock plays a whole loop.
  - Each kind of TOML token has its own colour and reads at 4.5:1 or more on the `pre`.
  - These checks take longer than render's, so they get a virtual time budget of 36 s.
- Home's own scripts, `site/static/landing/*.js`, and the scripts the browser tests serve type-check with what the tests put on `window` (`landing_test.go`).
- The spec page holds its sections (the format, its load rules, each interface's reference and the hand-written guides), holds none of the docs page's sections, names goose and not pi, loads nothing from another site, and its TOML blocks are coloured.
- In `sitegen/guide/browser_test.go`, headless Chromium draws the spec page in light and dark, and fails on an error, a search that finds nothing, a missing entry of the contents, a background of the wrong theme or uncoloured code.
- `TestEveryPageInTheBrowser` in `sitetest/browser_test.go` opens every page of the build in headless Chromium, served over HTTP, at 1280 and 375 px, light, dark and with reduced motion. A Content-Security-Policy on each served page blocks every request to another site, and `testdata/guard.js` answers the one request left, GitHub's latest release, and fails on anything the page throws, logs or fetches off it. `testdata/pages.js` checks the nav in header and footer, the brand, the GitHub link, the version label, the rails and the highlighting.
- `look_test.go` runs Home's copy of render's kit against render's compiled `escape.js` and `kit.js` with node (`testdata/kit.js`).

The `site` workflow, `.github/workflows/site.yml`, runs on a pull request that touches `site/`, `looprail/sitegen/`, render's `assets/` folder, `docs/`, `assets/`, `flake.nix`, `nix/packages/**` or the workflow, on main, and by hand. It builds `.#looprail-site` and checks the pages the build writes:

- `vnu` validates all four pages. Its two filters drop a false report on `var()` inside `color-mix()`, and on the trailing slash on void elements the templates write.
- One step checks that no page loads a file from another site.
- Headless Chromium screenshots every page at 1200 and 375 px, light and dark, beside the landing page's whole-page shots at both widths. They are the `site-screenshots` artifact of the run.
