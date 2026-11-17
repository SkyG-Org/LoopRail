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
// same page for a run in progress, with a run bar, the requests the run
// makes, and each step's state on its box, entry and card. A step with a
// for_each is a nested box there, marked with a for-loop icon, that holds a
// box for each item the run reaches; an item's box opens a card of its own.
package render

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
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

// HTML renders f, whose looprail steps must already be loaded.
func HTML(f *looprail.File) ([]byte, error) {
	return execute(newDoc(f))
}

// Live renders f as HTML does, for the page looprail run --web serves: each
// step is marked with its path, and the page carries a second script that
// follows the run's events from the address events beside the page, shows
// what the run asks and posts the answers to answer. Every path on the page
// is absolute: a looprail step's path is taken from base, as it was when the
// files loaded.
func Live(f *looprail.File, base string) ([]byte, error) {
	return execute(newLiveDoc(f, base))
}

// Folder renders the files of the folder at path as one page. A run
// block's path is relative to base, as it was when the files loaded.
func Folder(path, base string, entries []Entry) ([]byte, error) {
	return execute(newFolderDoc(path, base, entries))
}

func execute(d *doc) ([]byte, error) {
	d.Version = Version
	t, err := template.New("page.html.tmpl").Parse(pageTemplate)
	if err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("render: page.html.tmpl: %w", err)
	}
	return b.Bytes(), nil
}
