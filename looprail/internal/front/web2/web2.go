// Package web2 draws the Simple page of a run, which run --web and runs
// status --web serve beside the Expert page: the one header the two pages
// share, with the run bar's slots and totals, the inputs and the status bar
// of the Now strip and the progress bar, whose inputs and status bar the
// Expert page draws from it too; a stack of at most three cards (the run,
// the items of its outermost for_each step, and the frame the run is at
// now), the Steps panel of the stop a person pinned and the open requests,
// and, when the run has an operator, the Ask Operator control of the title
// row that opens the operator's briefing sheet, for a person who wants to
// know what is happening and how long it will take. The server renders the
// whole page from the run's model, and each change as the HTML of the
// parts it changed, which the page's script only swaps in. Its script is
// TypeScript, in ../ts/simple/, compiled to assets/gen/.
//
// What the page reads, from the --std events through front/model, and
// nothing else:
//
//	design   looprail, description, path, steps[].{step, kind, description, needs,
//	         for_each, takes[].{step, output}, on_fail}
//	step     step, loop_path, item, label, status, loops, accepted, outcome,
//	         started_at, finished_at, outputs.<name> (the list a for_each
//	         step takes), with its earlier runs as the model keeps them;
//	         and for the Steps panel of a pinned step or item, error,
//	         output, outputs, model and output_log (whether it names one)
//	question id, step, item, ask, choices, failure.{summary, error, output},
//	         about, source, kind, options, schema, default, proposal,
//	         attachments (counted only)
//	closed   id; the requests before the first step: migrate, confirm,
//	         inputs, checkpoint, proceed
//	limits   <key>.{max, in_use, waiting}
//	run      state, pause, controls, title, dir, checkpoint, changes, inputs
//	         (the run's own, and the pinned item's run's)
//	step     tokens, added up across the run's steps
//	design   state[].{name, schema, default}, steps[].runs.state
//	state    run, loop_path, values, change.{step, op, name} (counted per entry)
//	confirm  inputs[].{name, default, source}, while it is open
//	inputs   fields[].{name, default}, while it is open
//	done     exit, end, outputs
//	run      operator (whether the run has one)
//	operator kind (started, failed, note on the run, investigation and proposal
//	         on a failed step, status), text, step, item, and a status's
//	         headline, detail, worries, eta.{from, to, basis}, confidence
//	operator_work running[].{id, kind, ask}
//	question about (operator_command), command.{run, cwd},
//	         failure.operator.{what_happened, likely_cause, confidence,
//	         recommended, fix}
//
// What the page itself sees while it follows the run, which no event
// times: when each question opened and closed, when an item of a step that
// runs no looprail settled, and when the run ended; and which inputs the
// confirmation or the inputs form asked for, with their defaults, which
// the model keeps no more once they were answered (Waits). What the
// server knows when it loaded the looprail file, not in any event: a
// gate's max_loops (Input.Caps), shown only when present. What the server
// knows of the run beside its events: the folder it started in, which the
// header's paths are relative to, a title set or cleared once it ended
// (Input.Root, Input.Title), and for a page with a stop pinned the last
// lines each step wrote, from its logs (Input.Lines). The page's script
// reads a step's whole output.log on Show log, through the content route.
// When each status update of the operator came, which the page saw
// (Waits): the sheet shows the time of each.
//
// Not used anywhere: timeout, step titles, phases, the content of any
// step's outputs but a for_each list and the Steps panel's, the
// consequences of a skip, the reasons of a send-back, which step waits for
// a slot. The
// rendering holds no looprail's or step's name: everything it shows comes
// from the design and the events.
package web2

import (
	"bytes"
	"embed"
	"html/template"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
)

// The page's TypeScript, in ../ts/simple/ and ../ts/common/, compiles to
// assets/gen/, which Git does not track: run go generate ./... in looprail/
// first. Until then the build fails with
// "undefined: run_go_generate_in_looprail_first", so the compiler's own
// message names the command. ts_gen.go declares it once the scripts are built.
//
//go:generate tsc -p ../ts/simple
//go:generate go run ../ts/stamp ../ts assets/gen
var _ = run_go_generate_in_looprail_first

//go:embed assets
var assets embed.FS

// scripts are the compiled scripts the page carries, in order, under
// assets/gen/.
var scripts = []string{"common/escape.js", "common/format.js", "common/kit.js", "common/values.js", "common/json.js", "common/content.js", "common/live-chips.js", "common/live-header.js", "common/live-opctl.js", "simple/page.js"}

func read(name string) string {
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func pageScript() string {
	parts := make([]string, len(scripts))
	for i, name := range scripts {
		parts[i] = read("gen/" + name)
	}
	return strings.Join(parts, "\n")
}

var (
	pageCSS = template.CSS(read("page.css"))
	pageJS  = template.JS(pageScript())
	tmpl    = template.Must(template.New("page.html.tmpl").Funcs(template.FuncMap{"clip": clip, "plain": plain, "md": md, "mdInline": mdInline, "tag": lineTag, "fold": foldOf}).Parse(read("page.html.tmpl")))
)

// doc is what the page's template draws.
type doc struct {
	View
	Tokens, CSS   template.CSS
	JSONCSS       template.CSS
	HeaderCSS     template.CSS
	JS, ThemeHead template.JS
	Sprite        template.HTML
}

// Page renders the whole page of v.
func Page(v View) ([]byte, error) {
	var b bytes.Buffer
	err := tmpl.Execute(&b, doc{View: v, Tokens: render.Tokens(), JSONCSS: render.JSONStyle(), HeaderCSS: render.HeaderStyle(), CSS: pageCSS, JS: pageJS, ThemeHead: render.ThemeHead(), Sprite: render.Sprite()})
	return b.Bytes(), err
}

// Parts are the parts of the page a change redraws, by the data-part that
// holds each.
var Parts = []string{"head", "ident", "state", "slots", "runclock", "inputs", "now", "ctl", "op", "sheet", "ask", "time", "stack", "detail", "details", "end"}

// Update is one change of the page, as the server sends it to the page's
// script: the HTML of each part, and what the page shows beside them.
type Update struct {
	Parts map[string]string `json:"parts"`
	Title string            `json:"title"`
	Icon  string            `json:"icon"`
	End   string            `json:"end"`
	Needs int               `json:"needs"`
	// Asking is what the request the page shows asks, which the page
	// announces when a new one waits.
	Asking string `json:"asking,omitempty"`
}

// UpdateOf renders the parts of v. A running clock's time is left out of
// them, which the page's script writes as it swaps a part in: a part's HTML
// changes when what it shows does, not as its clocks count on.
func UpdateOf(v View) (Update, error) {
	u := Update{Parts: map[string]string{}, Title: v.Title, Icon: string(v.Favicon), End: v.End, Needs: v.Needs}
	if v.Ask != nil && v.Ask.Card != nil {
		u.Asking = clip(firstPlain(v.Ask.Card.Ask), 160)
	}
	untimed(&v)
	d := doc{View: v}
	for _, name := range Parts {
		var b bytes.Buffer
		if err := tmpl.ExecuteTemplate(&b, name, d); err != nil {
			return Update{}, err
		}
		u.Parts[name] = b.String()
	}
	return u, nil
}

// untimed leaves the time of each running clock of v out, on copies: what
// v points to stays as it was.
func untimed(v *View) {
	untime := func(c *Clock) *Clock {
		if c == nil || c.Since == "" {
			return c
		}
		cp := *c
		cp.Text = ""
		return &cp
	}
	v.Time.Elapsed = *untime(&v.Time.Elapsed)
	v.Time.Waited = untime(v.Time.Waited)
	if v.Ask != nil && v.Ask.Card != nil {
		ask, card := *v.Ask, *v.Ask.Card
		card.Since = untime(card.Since)
		ask.Card, v.Ask = &card, &ask
	}
	if v.Operator != nil {
		op := *v.Operator
		op.Sheet.Needs = make([]*Card, len(op.Sheet.Needs))
		for i, c := range v.Operator.Sheet.Needs {
			card := *c
			card.Since = untime(card.Since)
			op.Sheet.Needs[i] = &card
		}
		v.Operator = &op
	}
}

// fold is a chevron of the header: the section it folds, whether that
// section is open, and whether the chevron is hidden, as the one of Slots
// & totals is while the run has no limit slots and no totals, as on the
// Expert page.
type fold struct {
	Name         string
	Open, Hidden bool
}

func foldOf(name string, open bool, hidden ...bool) fold {
	return fold{Name: name, Open: open, Hidden: len(hidden) > 0 && hidden[0]}
}
