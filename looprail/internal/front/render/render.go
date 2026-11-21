// Package render turns loaded looprails into one self-contained HTML page:
// a looprail's inputs, its steps as a graph drawn left to right, an outline
// and a detail card for every step, with the looprail a looprail step runs
// nested under the block, to any depth. A folder's page holds every
// looprail file in it, with an index and a picker to move between them. The
// page carries its own CSS and one script, so it opens with no network and
// no other file. Without the script it is a plain document: the index, and
// each looprail's overview, graph and cards in the order the steps run.
// With it, a step is picked from the outline or the graph, or stepped to
// with the arrow keys, and its card fills the detail panel. Live renders the
// same page for a run in progress, in either design, with a run bar, the
// requests the run makes, and each step's state on its box, entry and card.
// A step with a for_each is a nested box there, marked with a for-loop icon,
// that holds a box for each item the run reaches; an item's box opens a card
// of its own.
//
// The page comes in two designs drawn from the same model and layout:
// Classic, which render and run --web have always drawn, and V2, whose
// template, styles and scripts live in v2/. V2 draws no graph: it opens a
// looprail on a Line view that draws it top to bottom, with a shape for
// each kind of step, shows a step's detail beside the list of its steps,
// has a Setup view of the agents, decision models and limits a looprail
// runs with, and has a chooser to move between a folder's looprails and a
// light and dark theme. Its scripts are split by job, so another page can reuse
// them: kit.js draws the kinds, line.js the Line view, chooser.js the
// chooser, theme.js the theme button, markdown.js a brief, and page.js
// routes between the views. Its live page adds the scripts whose
// names start with live: live.js follows the run and holds its state, and
// the others paint that state on the views.
package render

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

//go:embed page.html.tmpl
var pageTemplate string

//go:embed page.css
var pageCSS string

//go:embed page.js
var pageJS string

//go:embed live.css
var liveCSS string

//go:embed live.js
var liveJS string

// Version is set once at startup by the executable.
var Version = "dev"

// HTML renders f, whose looprail steps must already be loaded, in the
// Classic design.
func HTML(f *spec.File) ([]byte, error) {
	return Classic.HTML(f)
}

// HTML renders f, whose looprail steps must already be loaded.
func (d Design) HTML(f *spec.File) ([]byte, error) {
	return execute(newDoc(f, d))
}

// Live renders f as Live does, in the Classic design.
func Live(f *spec.File, base string) ([]byte, error) {
	return Classic.Live(f, base)
}

// Live renders f as HTML does, for a run's page: each step is marked with
// its path, and the page carries a second script that follows the run's
// events from the address events beside the page, shows what the run asks
// and posts the answers to answer. Every path on the page is absolute: a
// looprail step's path is taken from base, as it was when the files loaded.
func (d Design) Live(f *spec.File, base string) ([]byte, error) {
	return d.LiveRun(f, base, RunLimits{})
}

// LiveRun renders f as Live does, and shows on the V2 page's Setup view
// the limits the run uses: run's overrides over the files', and the
// home's kind limits.
func (d Design) LiveRun(f *spec.File, base string, run RunLimits) ([]byte, error) {
	return execute(newLiveDoc(f, base, d, run))
}

// Folder renders the files of the folder at path as one page, in the
// Classic design. A looprail step's path is relative to base, as it was
// when the files loaded.
func Folder(path, base string, entries []Entry) ([]byte, error) {
	return Classic.Folder(path, base, entries)
}

// Folder renders the files of the folder at path as one page. A looprail
// step's path is relative to base, as it was when the files loaded.
func (d Design) Folder(path, base string, entries []Entry) ([]byte, error) {
	return execute(newFolderDoc(path, base, entries, d))
}

func execute(d *doc) ([]byte, error) {
	d.Version = Version
	text := pageTemplate
	if d.design == V2 {
		text = v2.Template
	}
	t, err := template.New("page.html.tmpl").Parse(text)
	if err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	return b.Bytes(), nil
}
