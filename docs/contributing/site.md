# The website

This page covers the website: the landing page, what the `looprail-site` package publishes, how it is deployed, how the page keeps render's look, and how it is checked. The guide it links into is generated, as [Generated files](development.md#generated-files) says.

## What is published

`nix build .#looprail-site` (`nix/packages/looprail-site.nix`) builds the site:

| Path | Holds |
| ---- | ----- |
| `index.html` | The landing page, `site/index.html`, as it is. |
| `guide/index.html` | The guide, which the build generates with `looprail-gen -pages`, as `looprail-dev gen pages` writes `docs/looprail.html`. |
| `install.sh` | `nix/packages/install.sh`, which downloads from the latest GitHub release. |
| `looprail-<major>.schema.json` | `looprail/looprail.schema.json`, named after the last part of its `$id`. |

- The site's address is `https://looprails.skyg.ca`, the address of the schema's `$id`, in `internal/docgen/specdoc/spec.go`, so an editor can fetch the schema.
- The downloads are not on the site. They are the files of the latest GitHub release, at `https://github.com/SkyG-Org/LoopRail/releases/latest/download/`, which is `base` in `install.sh`. The page links each one, `SHA256SUMS` and [the releases page](https://github.com/SkyG-Org/LoopRail/releases).
- The page's other links are relative, `guide/#<anchor>` and `install.sh`, so they work wherever the site is served, under `/` or under `/LoopRail/`.
- The page's install command names the host the page was served from. Its text for a page opened from disk is the site's address, and a test holds it to the schema's `$id`.
- Moving the site changes the schema's `$id` and that text.
- Open `site/index.html` in a browser to preview it. The guide's links work only once the site is served.

## Deploying it

`.github/workflows/pages.yml` deploys the site to GitHub Pages:

- It runs when a release tagged `looprail-*` is published, which the release looprail does ([Releasing](development.md#releasing)). To deploy a release again, run it by hand with the tag, `looprail-<YYYY.M.D>`. It refuses any other tag.
- It checks the tag out and builds `.#looprail-site` on the self-hosted NixOS runners. It fails when the output holds a symlink or lacks `index.html`, `guide/index.html`, `install.sh` or the schema.
- The deploy job alone may write to Pages, in the `github-pages` environment, which must allow the tag pattern `looprail-*`. One deploy runs at a time, and one in progress is never cancelled.
- The release looprail publishes with a person's `gh`, so the release event starts the workflow. A release a `GITHUB_TOKEN` published would start none.

Pages serves the site at `https://skyg-org.github.io/LoopRail/`, with no custom domain. Caddy serves `https://looprails.skyg.ca`: it keeps the telemetry collector at `/t/v1` and proxies everything else to Pages.

To build the site a release deployed:

```sh
git checkout looprail-2026.12.2
nix build .#looprail-site
```

## The page

One rail runs down the page, and the one-eyed robot rides it. In the hero it rides the `change` [looprail](../guide/glossary.md#looprail), is rejected once at review, goes back to code along the dashed path, and ships. Below the hero it rides to each section's chip as the reader scrolls, and its eye follows the pointer.

- The reader is in the last section whose top has passed a line 42% down the window, or the top of the hero's rail when that is higher. So the hero's tour plays at the top of the page however tall the window is. At the page's foot the reader is in the last section.
- At a chip the robot waits on the rail just above it, so its body clears the section's label and title.
- The loop's right leg keeps clear of the page's edge, so the robot, which rides outside the loop, stays on screen at a phone's width.
- The rail is redrawn when the page's width or height changes, as when the operator disclosure opens or closes. A ride in progress goes on from where the robot is to its stop on the new rail. A phone's address bar showing or hiding changes neither, so it only moves the reading line.
- The robot is drawn only when it, the lit span of track or its eye changed.

| Section | Shows |
| ------- | ----- |
| Hero | The pitch, and the `change` looprail as a rail. |
| Start | Installing, an agent starting a run through [MCP](../guide/glossary.md#mcp), and `looprail run --web`. |
| Watch | The [operator](../guide/glossary.md#operator), in a disclosure open by default, and a mock of the run page that loops: a failed check sends the run back, with the Trail and working Pause, Resume and Kill. Its parts keep their size as their text changes, so the page keeps its height as it plays. |
| Read | The `change` looprail as the Line, with eleven callouts that highlight the TOML they come from: the steps, then its named agents, a timeout and retry, its [run state](../guide/glossary.md#run-state) and its operator, which sit in a panel below the track. The TOML is coloured by token. |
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
- Every link lands: on the page, on an anchor of the guide, which the test builds in memory, on `install.sh`, or on GitHub at this repository's releases page or a file of its latest release. The downloads match the release targets.
- `install.sh` and [Installing looprail](../guide/looprail-install.md) download from the address the page's downloads use.
- The install command names the site's address, and the schema's `$id` is a file at the root of an `https` site, named for the spec's major version.
- Its script type-checks, and headless Chromium drives it, served over HTTP. It runs at 1200 and 375 px, light and dark, with reduced motion, and in a window 2057 px tall that shows several sections at the top. `testdata/site.js` checks:
  - The hero's tour plays, also in the tall window, and with reduced motion it plays in hops, with the robot never seen between stops.
  - The robot goes to each chip and stops clear of the heading's text. Its body stays inside the page's width all along the track.
  - A rebuild during a ride does not make the robot jump, and the ride ends at the chip where it is now.
  - The page keeps its height while the mock plays a whole loop.
  - Each kind of TOML token has its own colour and reads at 4.5:1 or more on the `pre`.
  - These checks take longer than render's, so they get a virtual time budget of 36 s.

The `site` workflow, `.github/workflows/site.yml`, runs on a pull request that touches the page, render's `assets/` folder (not `ts/`, where the scripts the page carries are written), the site or release package or `install.sh`, on main, and by hand:

- `vnu` validates the HTML. Its one filter drops a false report on `var()` inside `color-mix()`.
- Headless Chromium takes screenshots at 1200 and 375 px, light and dark, of the first screen and of the whole page. They are the `site-screenshots` artifact of the run.
