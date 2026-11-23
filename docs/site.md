# The website

This page covers the website: the landing page, what the `looprail-site` package publishes, how the page keeps render's look, and how it is checked. The guide it links into is generated, as [Generated files](development.md#generated-files) says.

## What is published

`nix build .#looprail-site` (`nix/packages/looprail-site.nix`) builds the site:

| Path | Holds |
| ---- | ----- |
| `index.html` | The landing page, `site/index.html`, as it is. |
| `guide/index.html` | The guide, `docs/looprail.html`. |
| `install.sh` | `nix/packages/install.sh`, which downloads from the site. |
| `downloads/` | `looprail-<os>-<arch>` for each target in `nix/packages/release-targets.json`, and `SHA256SUMS`. |

- The site's address is `base` in `install.sh`. The page's links are relative to the site's root, `guide/#<anchor>`, `install.sh` and `downloads/`, so they follow the site wherever it is served.
- The repository is private, so no link goes to GitHub.
- The page's install command names the host the page was served from. Its text for a page opened from disk is `base`'s host, and a test holds it to `install.sh`.
- Moving the site changes `base`, that text, and the links in [Installing looprail](looprail-install.md).
- Open `site/index.html` in a browser to preview it. The guide's links work only once the site is served.

## The page

One rail runs down the page, and the one-eyed robot rides it. In the hero it rides the `change` [looprail](glossary.md#looprail), is rejected once at review, goes back to code along the dashed path, and ships. Below the hero it rides to each section's chip as the reader scrolls, and its eye follows the pointer.

| Section | Shows |
| ------- | ----- |
| Hero | The pitch, and the `change` looprail as a rail. |
| Start | Installing, an agent starting a run through [MCP](glossary.md#mcp), and `looprail run --web`. |
| Watch | A mock of the run page that loops: a failed check sends the run back, with the Trail and working Pause, Resume and Kill. |
| Read | The `change` looprail as the Line, with seven callouts that highlight the TOML they come from. |
| Why | Why a looprail beats a skill. |
| Spec | A card per part of the spec, each a link into the guide. |

- The `change` looprail was written for the page. A test loads it, so it stays a valid file.
- With `prefers-reduced-motion`, nothing drifts, pulses or rides: the robot stays parked at `code`, and the mock holds its first steps.
- On a phone the header and the figure are not sticky, and the figure scrolls sideways in its own box.

## Render's look

The page carries render's look rather than a copy that could drift:

- `theme.css`, `theme-head.js`, `theme.js` and `kit.js` from `looprail/internal/front/render/v2` are on the page as they are. A change to one is copied into the page.
- The page's own styles reuse the state colours of `live.css` and the keyframes `drift`, `rl-pulse`, `live-pulse`, `rail-r` and `rail-flash` by name and value, and render's icons and favicon.
- The theme button saves the choice as `looprail-theme`, as render's page does.

## How it is checked

`TestSite*` in `internal/front/render`, part of the `web` check in [Repository checks](checks.md):

- The page carries the four files as they are, and every custom property, keyframes and icon it shares with render matches.
- The `change` looprail loads, the mock's Trail tags are the run page's, and the markup is balanced.
- Every link lands: on the page, on an anchor of `docs/looprail.html`, or on the downloads, which match the release targets.
- Its script type-checks, and headless Chromium drives it at 1200 and 375 px, light and dark, and with reduced motion, served over HTTP.

The `site` workflow, `.github/workflows/site.yml`, runs on a pull request that touches the page, the guide, render's `v2/` folder or the package, on main, and by hand:

- `vnu` validates the HTML. Its one filter drops a false report on `var()` inside `color-mix()`.
- Headless Chromium takes screenshots at 1200 and 375 px, light and dark, of the first screen and of the whole page. They are the `site-screenshots` artifact of the run.
