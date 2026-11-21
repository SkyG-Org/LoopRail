package render

import (
	"embed"
	"strings"
)

// Design is how the page looks: its template, styles and scripts. Both
// designs draw the same model, laid out by the same code.
type Design int

const (
	// Classic is the page render and run --web have always drawn: a
	// rounded box per step, and an Overview, a Graph and a Detail view.
	Classic Design = iota
	// V2 is the autumn page: a Line view that draws a looprail top to
	// bottom, with a shape per step kind, the detail of each step beside
	// the list of its steps, a chooser to move between a folder's
	// looprails, and a light and dark theme.
	V2
)

// v2Files are the template, styles and scripts of the V2 page, in v2/.
//
//go:embed v2/page.html.tmpl v2/css/*.css v2/js/*.js
var v2Files embed.FS

// v2Styles and v2Scripts are the order the page carries them in. Kit draws
// the step kinds the other scripts use, and page.js comes last, so the
// views it routes to are ready when it routes the first time. A file whose
// name starts with live is a live asset instead, carried by the live page
// only: live.css and live.js first, then the rest by name.
var (
	v2Styles  = []string{"theme.css", "page.css", "shapes.css", "line.css", "chooser.css", "setup.css"}
	v2Scripts = []string{"kit.js", "markdown.js", "theme.js", "line.js", "chooser.js", "page.js"}
)

type assets struct {
	Template string
	CSS      string
	JS       string
	// ThemeJS runs first, in the head, to apply the saved theme before the
	// page paints.
	ThemeJS string
	LiveCSS string
	LiveJS  string
}

var v2 = loadV2()

func loadV2() assets {
	read := func(name string) string {
		b, err := v2Files.ReadFile("v2/" + name)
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
		CSS:      join("css", v2Styles),
		JS:       join("js", v2Scripts),
		ThemeJS:  read("js/theme-head.js"),
		LiveCSS:  join("css", liveNames("css", "live.css")),
		LiveJS:   join("js", liveNames("js", "live.js")),
	}
}

// liveNames are the live assets of v2/dir, first and then the others by
// name.
func liveNames(dir, first string) []string {
	files, err := v2Files.ReadDir("v2/" + dir)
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
