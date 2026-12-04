package render

import (
	"embed"
	"strings"
)

// assetFiles are the template, styles and scripts of the page, in assets/,
// and the scripts vendored as released, in assets/vendor/.
//
//go:embed assets/page.html.tmpl assets/css/*.css assets/js/*.js assets/vendor/*.js
var assetFiles embed.FS

// vendorScripts are the vendored scripts, which the page carries first:
// markdown.js wraps markdown-it.
var vendorScripts = []string{"markdown-it.min.js"}

// pageStyles and pageScripts are the order the page carries them in. Kit draws
// the step kinds the other scripts use and starts them, design.js holds the
// steps the Line view draws, and page.js comes last, so the views it routes
// to are ready when it routes the first time. A file whose
// name starts with live is a live asset instead, carried by the live page,
// live.css and live.js first, then the rest by name, and by no other but
// the ones stateStyles and stateScripts name.
var (
	pageStyles  = []string{"theme.css", "page.css", "shapes.css", "line.css", "chooser.css", "setup.css"}
	pageScripts = []string{"kit.js", "markdown.js", "theme.js", "design.js", "line-fit.js", "line.js", "chooser.js", "page.js"}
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
}

var pageAssets = loadAssets()

func loadAssets() assets {
	read := func(name string) string {
		b, err := assetFiles.ReadFile("assets/" + name)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	join := func(dir string, names []string) string {
		parts := make([]string, len(names))
		for i, name := range names {
			parts[i] = read(dir + "/" + name)
		}
		return strings.Join(parts, "\n")
	}
	return assets{
		Template: read("page.html.tmpl"),
		CSS:      join("css", pageStyles),
		JS:       join("vendor", vendorScripts) + "\n" + join("js", pageScripts),
		ThemeJS:  read("js/theme-head.js"),
		LiveCSS:  join("css", liveNames("css", "live.css")),
		LiveJS:   runIconsJS + join("js", liveNames("js", "live.js")),
		StateCSS: join("css", stateStyles),
		StateJS:  join("js", stateScripts),
	}
}

// liveNames are the live assets of assets/dir, first and then the others by
// name.
func liveNames(dir, first string) []string {
	files, err := assetFiles.ReadDir("assets/" + dir)
	if err != nil {
		panic(err)
	}
	names := []string{first}
	for _, f := range files {
		if name := f.Name(); isLive(name) && name != first {
			names = append(names, name)
		}
	}
	return names
}

func isLive(name string) bool { return strings.HasPrefix(name, "live") }
