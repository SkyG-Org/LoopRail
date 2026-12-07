# The website

This page covers the website: the landing page, the docs and the frozen guide it links into, what the `looprail-site` package publishes, where the version is set, how it is deployed, how the landing page keeps render's look, and how it is checked.

## What is published

`nix build .#looprail-site` (`nix/packages/looprail-site.nix`) builds the site. It copies static files and generates nothing: it runs neither `looprail-gen` nor Go.

| Path | Holds |
| ---- | ----- |
| `index.html` | The landing page, `site/index.html`, as it is. |
| `docs/index.html` | The docs, `site/docs.html`: the task-based cookbook and its cheat sheet, as it is but for the version. |
| `guide/index.html` | The guide, `site/guide.html`, as it is but for the version. It is the output of `looprail-gen --pages`, frozen, with pi taken out of its history pages. |
| `install.sh` | `nix/packages/install.sh`, which downloads from the latest GitHub release. |
| `looprail-<major>.schema.json` | `looprail/looprail.schema.json`, named after the last part of its `$id`. |

- The site's address is `https://looprails.skyg.ca`, the address of the schema's `$id`, in `internal/docgen/specdoc/spec.go`, so an editor can fetch the schema.
- The downloads are not on the site. They are the files of the latest GitHub release, at `https://github.com/SkyG-Org/LoopRail/releases/latest/download/`, which is `base` in `install.sh`. The page links each one, `SHA256SUMS` and [the releases page](https://github.com/SkyG-Org/LoopRail/releases).
- The page's other links are relative, `docs/`, `docs/#<anchor>`, `guide/#<anchor>` and `install.sh`, so they work wherever the site is served, under `/` or under `/LoopRail/`. The header's Docs button goes to the docs, and Spec and the section links go into the guide.
- The page's install command names the host the page was served from. Its text for a page opened from disk is the site's address, and a test holds it to the schema's `$id`.
- Moving the site changes the schema's `$id` and that text.
- Open `site/index.html` in a browser to preview it. The links into the docs and the guide work only once the site is served.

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
- Its parts come from the code, each through its template in `sitegen/guide/pages/`: the file format from `specdoc.All`, the commands from `cli.HelpDocument`, the MCP server from `mcpserver.Catalog`, the stdio protocol from `events.Protocol` and telemetry from `internal/telemetry`. The guides of `docs/guide/` and the diagrams of `assets/diagrams/` of that checkout come beside them.
- The build checks the pages with `sitegen/linkcheck` before it writes any, and writes nothing when a check fails; its error names each link with its page. Every internal link and anchor must land, and a page loads nothing from another site but `build.Latest`, the header's version-label fetch. The files the package serves beside the pages, `build.Options.Served` in `sitegen/main.go` — `install.sh` and the schema — are declared too, so a link to one lands.
- The build fails on a link to a Markdown file the page does not hold, on an in-page link with no anchor, and on a section of a guide in no group of the contents. It also fails on a page of `docs/guide/` the page neither shows nor leaves to the docs page, and on a command's section that does not match its node's flags and exit codes.
- `nix build .#looprail-site` is unchanged: it publishes the static pages until the generator replaces them.

## The docs and the guide

- `site/docs.html` is one self-contained page: the cookbook, one task per recipe, and the cheat sheet at `#sheet`. It carries render's CSS, icons and robot inline, and loads nothing from another site. Its source is the page at <https://gist.github.com/hermenix/77b448c0aabe25f7ad0bb78135e11ca1>, revision `7cd13e88`, with its header note removed and the version marker added in a footer. Edit it in place.
- `site/guide.html` is the guide `looprail-gen --pages` wrote, frozen so the landing page's `guide/#<anchor>` links keep landing. The reference pages are built only from the code, and the guide page shows them whole, so a change to a code source reaches the frozen guide once it is refreshed.
- The markdown under `docs/` stays the source of the hand-written sections of `docs/looprail.html`, which `looprail-dev gen pages` still writes and Git ignores. A change to `docs/guide/` now reaches the spec page `looprail-dev gen site` builds, while the published site still serves the frozen `site/guide.html` until `looprail-site.nix` is repointed to run the generator.
- To refresh the frozen guide, run `looprail-dev gen pages`, copy `docs/looprail.html` to `site/guide.html`, and put the version marker back in its footer, the `<p class="foot">` at the end of `<main>`.
- The guide embeds the LRP proposals, migrations and changelog, which keep pi as history, so name `goose` in place of pi there too: `git grep -n -w -E 'pi|pi-acp' -- site/` must find nothing.

## Where the version is set

The build changes nothing in either static page but the version:

- `site/docs.html` and `site/guide.html` each hold the literal `@@LOOPRAIL_VERSION@@` once, in their footer.
- `flake.nix` passes `version = versions.stable` to `looprail-site.nix`. That is the one place the version is set. `versions.stable`, from `nix/packages/version.nix`, is `YYYY.M.D+<rev>`, the stamp a release gets.
- The build copies each page with `substitute ... --replace-fail @@LOOPRAIL_VERSION@@ "${version}"`, so a page without the marker fails the build. It then fails if any file of the output still holds the marker.
- So two builds of one commit give the same output, and another version changes only the text that replaces the marker.

## Deploying it

`.github/workflows/pages.yml` deploys the site to GitHub Pages:

- It runs when a release tagged `looprail-*` is published, which the release looprail does ([Releasing](development.md#releasing)). To deploy a release again, run it by hand with the tag, `looprail-<YYYY.M.D>`. It refuses any other tag.
- It checks the tag out and builds `.#looprail-site` on the self-hosted NixOS runners. It fails when the output holds a symlink or lacks `index.html`, `docs/index.html`, `guide/index.html`, `install.sh` or the schema.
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

`TestSite*` in `internal/front/render`, part of the `web` check:

- The page carries the five files of render's look as they are, and every custom property, keyframes and icon it shares with render matches.
- The `change` looprail loads with its highlight tags stripped, the mock's Trail tags are the run page's, and the markup is balanced.
- Every link lands: on the page, on the docs or an anchor of them, on the guide or an anchor of `site/guide.html`, on `install.sh`, or on GitHub at this repository's releases page or a file of its latest release. The downloads match the release targets.
- `site/docs.html` and `site/guide.html` each hold `@@LOOPRAIL_VERSION@@` once, and `site/index.html` holds none.
- Neither static page holds a `src` or an `href` to another site, but the releases page and the files of the latest release, as the landing page links them. The guide may also link the nine harness setup pages it names, which `guideLinksOut` lists. Any other one fails.
- Headless Chromium opens `site/docs.html`, served over HTTP with nothing beside it, at 1280 and 375 px, light, dark and with reduced motion. It opens the cheat sheet, and fails on an error the page throws or logs, or on a file it fetches from another site.
- `install.sh` and the docs page's [Install](../../site/mds/install.md) download from the address the page's downloads use.
- The install command names the site's address, and the schema's `$id` is a file at the root of an `https` site, named for the spec's major version.
- Its script type-checks, and headless Chromium drives it, served over HTTP. It runs at 1200 and 375 px, light and dark, with reduced motion, and in a window 2057 px tall that shows several sections at the top. `testdata/site.js` checks:
  - The hero's tour plays, also in the tall window, and with reduced motion it plays in hops, with the robot never seen between stops.
  - The robot goes to each chip and stops clear of the heading's text. Its body stays inside the page's width all along the track.
  - A rebuild during a ride does not make the robot jump, and the ride ends at the chip where it is now.
  - The page keeps its height while the mock plays a whole loop.
  - Each kind of TOML token has its own colour and reads at 4.5:1 or more on the `pre`.
  - These checks take longer than render's, so they get a virtual time budget of 36 s.

The tests in `looprail/sitegen/sitetest` build the four pages and test the built site:

- Every page's header shows the built version's label under the wordmark, linking the release's page, and a GitHub link after the theme toggle.
- A page asks another site for nothing but the latest release's address, which linkcheck holds to the built pages. What a page may link on another site, `mayLink` limits to this repository, its `CONTRIBUTING.md`, its releases page and the files and tags of its releases, on every page but the spec, whose guides link the agents' and tools' own docs.
- Home holds each section (hero, start, watch, read, why, spec), each with its chip.
- Home's markup is balanced, and its `change` looprail loads, its highlight tags stripped.
- Home loads nothing from another site.
- Linkcheck still leaves Home's `guide/#<anchor>` links out, but `TestTheSpecPageHoldsItsSections` in `looprail/sitegen/sitetest/guide_test.go` holds that every one lands on an anchor of the built spec page.
- The docs page opens on Quick start, then Install, then the recipes, each with its section and a link in the list, holds no tokeniser script, cheat sheet or version marker, loads nothing from another site, and highlights its TOML and shell blocks at build time.
- With GitHub's answer stubbed, the label swaps to the answer's; on a failure or a 403 it keeps the built version, with nothing logged.
- The header's height and the label's place and look hold in light and dark, wide and narrow, and a second page of the visit asks GitHub nothing.
- The spec page holds its sections (the format, its load rules, each interface's reference and the hand-written guides), holds none of the docs page's sections, names goose and not pi, loads nothing from another site, and its TOML blocks are coloured.
- In `sitegen/guide/browser_test.go`, headless Chromium draws the spec page in light and dark, and fails on an error, a search that finds nothing, a missing entry of the contents, a background of the wrong theme or uncoloured code.

The `site` workflow, `.github/workflows/site.yml`, runs on a pull request that touches `site/`, render's `assets/` folder (not `ts/`, where the scripts the page carries are written), the site or release package or `install.sh`, on main, and by hand:

- `vnu` validates the landing page's HTML. Its one filter drops a false report on `var()` inside `color-mix()`. The docs and the guide are not validated: they are kept as they are.
- `site/docs.html` and `site/guide.html` each hold the version marker once and load nothing from another site, and `site/index.html` holds no marker.
- Headless Chromium takes screenshots at 1200 and 375 px, light and dark, of the landing page's first screen and whole page, and of the docs' first screen. They are the `site-screenshots` artifact of the run.
