package render

import (
	"embed"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ts/tsbuild"
)

// The page's scripts are not built in a fresh clone: run "go generate ./..."
// in looprail/ (or looprail-dev gen). The page's TypeScript, in ../ts/expert/
// and ../ts/common/, compiles to the outDir of ../ts/expert/tsconfig.json,
// which Git does not track. Until it is built the build fails with
// "undefined: run_go_generate_in_looprail_first": an undefined symbol carries
// no prose, so its name says the command. ts_gen.go declares it, with
// builtDir, where the scripts are, and builtFrom, the hash of their sources,
// which loadAssets holds them to in a test binary (tsbuild.Fresh), so a test
// of any package that imports render fails on stale scripts.
//
//go:generate tsc -p ../ts/expert
//go:generate go run ../ts/stamp ../ts/expert
var _ = run_go_generate_in_looprail_first

// assetFiles are the template, styles and scripts of the page, in assets/:
// the compiled TypeScript in builtDir, and the scripts vendored as
// released in assets/vendor/.
//
//go:embed assets
var assetFiles embed.FS

// vendorScripts are the vendored scripts, which the page carries first:
// markdown.js, compiled from ../ts/common/markdown.ts, wraps markdown-it.
var vendorScripts = []string{"markdown-it.min.js"}

// pageStyles and pageScripts are the order the page carries them in. The
// shared modules of ../ts/common/ come first, so every script can use them.
// Kit draws the step kinds the other scripts use and starts them, design.js
// holds the steps the Line view draws, and page.js comes last, so the views
// it routes to are ready when it routes the first time. A file whose name
// starts with live is a live asset instead, carried by the live page,
// live.css first, and live.js then live-answer.js (liveHead), then the rest
// by name, and by no other but the ones stateStyles and stateScripts name.
// A script is named by the base name of its compiled TypeScript.
var (
	pageStyles  = []string{"theme.css", "page.css", "shapes.css", "line.css", "chooser.css", "setup.css", "pageswitch.css", "json.css"}
	pageScripts = []string{"escape.js", "markup.js", "format.js", "kit.js", "values.js", "json.js", "content.js", "markdown.js", "theme.js", "design.js", "line-fit.js", "line.js", "chooser.js", "page.js"}
)

// stateStyles and stateScripts are what a page looprail render wrote
// carries after its own, when a looprail it shows keeps state: the live
// assets that draw a run's [state], in the order the live page carries
// them, after state-file.js, which answers them for the file in place of
// a run.
var (
	stateStyles  = []string{"live-state.css", "live-state-line.css", "live-state-view.css"}
	stateScripts = []string{"state-file.js", "live-state-line.js", "live-state-view.js", "live-state.js"}
)

type assets struct {
	Template string
	// Selector is the template of the selector of a page's views, which
	// the page's template and the Simple page's both draw.
	Selector string
	CSS      string
	JS       string
	// ThemeJS runs first, in the head, to apply the saved theme before the
	// page paints.
	ThemeJS string
	LiveCSS string
	// LiveJS starts with the run icons, as runIconsJS hands them on.
	LiveJS string
	// StateCSS and StateJS draw the [state] on a page looprail render
	// wrote.
	StateCSS string
	StateJS  string
	// JSONCSS and JSONJS draw and wire looprail.json's trees on a page
	// of its own, as the MCP app: json.css, and the compiled scripts it
	// needs.
	JSONCSS string
	JSONJS  string
	// SimpleCSS and SimpleJS are what the Simple page carries of the live
	// page, to draw its modals and its Ask Operator view: simpleStyles,
	// and markdown-it with simpleScripts.
	SimpleCSS string
	SimpleJS  string
}

// simpleScripts and simpleStyles are the live scripts and sheets the
// Simple page carries, in the live page's order: live.js and
// live-answer.js first, then the rest by name. They draw the requests,
// failures and the offer to update the files, with their modals, a form's
// list as a grid and the JSON
// editor among them; the run's controls and the Stop modal; Release… and
// Fail… of a wait on until.signal, with the modal they ask in; the
// Outputs modal; and the Ask Operator view, which shows the operator's
// trails as live-detail.js draws a feed. The Simple page carries the
// shared modules of ../ts/common/ itself, live-modal.js among them, and
// HeaderStyle holds live.css and live-control.css.
var (
	simpleScripts = []string{"live.js", "live-answer.js", "live-ask.js", "live-confirm.js", "live-control.js", "live-detail.js", "live-failure.js", "live-grid.js", "live-jsonedit.js",
		"live-migrate.js", "live-opfeed.js", "live-opstatus.js", "live-opview.js", "live-outputs.js", "live-requests.js", "live-signal.js"}
	simpleStyles = []string{"live-modal.css", "live-requests.css", "live-confirm.css", "live-ask.css", "live-grid.css", "live-migrate.css", "live-outputs.css", "live-operator.css", "live-signal.css"}
)

var pageAssets = loadAssets()

func loadAssets() assets {
	if err := tsbuild.Fresh(builtSources, builtFrom); err != nil {
		panic("render: " + err.Error())
	}
	read := func(name string) string {
		b, err := assetFiles.ReadFile(name)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	join := func(paths []string) string {
		parts := make([]string, len(paths))
		for i, p := range paths {
			parts[i] = read(p)
		}
		return strings.Join(parts, "\n")
	}
	in := func(dir string, names []string) []string {
		paths := make([]string, len(names))
		for i, name := range names {
			paths[i] = "assets/" + dir + "/" + name
		}
		return paths
	}
	scripts := scriptPaths()
	js := func(names []string) []string {
		paths := make([]string, len(names))
		for i, name := range names {
			p, ok := scripts[name]
			if !ok {
				panic("render: " + tsbuild.NotBuilt + " (" + name + " is not in " + builtDir + ")")
			}
			paths[i] = p
		}
		return paths
	}
	css, err := fs.ReadDir(assetFiles, "assets/css")
	if err != nil {
		panic(err)
	}
	var styles []string
	for _, f := range css {
		styles = append(styles, f.Name())
	}
	return assets{
		Template:  read("assets/page.html.tmpl"),
		Selector:  read("assets/selector.html.tmpl"),
		CSS:       join(in("css", pageStyles)),
		JS:        join(in("vendor", vendorScripts)) + "\n" + join(js(pageScripts)),
		ThemeJS:   read(js([]string{"theme-head.js"})[0]),
		LiveCSS:   join(in("css", liveNames(styles, "live.css"))),
		LiveJS:    runIconsJS + join(js(liveNames(slices.Collect(maps.Keys(scripts)), liveHead...))),
		StateCSS:  join(in("css", stateStyles)),
		StateJS:   join(js(stateScripts)),
		JSONCSS:   read("assets/css/json.css"),
		JSONJS:    join(js([]string{"escape.js", "markup.js", "values.js", "json.js"})),
		SimpleJS:  join(in("vendor", vendorScripts)) + "\n" + join(js(simpleScripts)),
		SimpleCSS: join(in("css", simpleStyles)),
	}
}

// scriptPaths maps the base name of each of the page's scripts to its path
// in builtDir, at any depth. Two compiled scripts of one base name panic.
func scriptPaths() map[string]string {
	paths := map[string]string{}
	err := fs.WalkDir(assetFiles, builtDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".js" {
			return err
		}
		name := path.Base(p)
		if other, ok := paths[name]; ok {
			panic("render: " + p + " and " + other + " share a base name")
		}
		paths[name] = p
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		panic(err)
	}
	return paths
}

// liveHead is the head of the live scripts, in order: live.js, which the
// rest add to, then live-answer.js, which the scripts that answer a request
// read as they load. The rest follow by name.
var liveHead = []string{"live.js", "live-answer.js"}

// liveNames are the live names of names: head first, in its order, then
// the others sorted.
func liveNames(names []string, head ...string) []string {
	var rest []string
	for _, name := range names {
		if isLive(name) && !slices.Contains(head, name) {
			rest = append(rest, name)
		}
	}
	slices.Sort(rest)
	return append(slices.Clone(head), rest...)
}

func isLive(name string) bool { return strings.HasPrefix(name, "live") }
