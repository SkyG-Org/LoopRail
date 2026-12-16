// Package simple draws the Simple page of a run, which run --web and runs
// status --web serve beside the Expert page: the one header the two pages
// share, with the run bar's slots and totals, the inputs and the status bar
// of the Now strip and the progress bar, whose inputs and status bar the
// Expert page draws from it too; a stack of at most three cards (the run,
// the items of its outermost for_each step, and the frame the run is at
// now), the Steps panel of the stop a person pinned, the "needs you" rows
// of the open requests, and, when the run has an operator, the Ask
// Operator control of the title row, which shows the Expert page's Ask
// Operator view in place of the run, for a person who wants to know what
// is happening and how long it will take. For a run with an operator, its
// Gen view, simple?view=gen, draws one picture of what the run does now
// in place of the stack and the Steps panel: what asks a person, the trail
// into the picture's frame, the operator's headline and sentence, and the
// scene of the operator's report, front/gen's, or, before its first and
// while it is behind, the scene by rule, with every live value put on it
// by the page (gen.go and the gen*.go beside it). The server batches the
// live steps' activity on it (ActivityParts).
// The server renders the page from the run's model, and each change as
// the HTML of the parts it changed, which the page's script swaps in. Its script is TypeScript, in
// ../../ts/simple/, compiled to builtDir.
//
// What a person answers or does is the Expert page's, drawn by the Expert
// page's own scripts, which the page carries (render.SimpleScript) and
// which read the run's events in the browser: the "needs you" rows and the
// request, failure and migrate modals, the run's controls with the Stop
// modal, the Outputs modal once the run ended, and the Ask Operator view.
// So the page needs its script to show a request. Every value the page
// shows is render.Value's, the one value component of the pages.
//
// What the server draws of the page reads, from the --std events through
// front/model, and nothing else:
//
//	design   looprail, description, path, steps[].{step, kind, description, needs,
//	         for_each, takes[].{step, output}, on_fail}
//	step     step, loop_path, item, label, status, loops, accepted, outcome,
//	         started_at, finished_at, outputs.<name> (the list a for_each
//	         step takes), with its earlier runs as the model keeps them;
//	         and for the Steps panel of a pinned step or item, error,
//	         output, outputs, model and output_log (whether it names one)
//	question id, step, path, item, ask, failure.{summary, error} (counted,
//	         and the Steps panel's row of a pinned step's request); and of
//	         a waiting_on wait entry, description, until, since, attempt,
//	         attempts, timeout, timeout_at, retry_at, takes_signal, runs
//	         and api, as model.Wait.Facts words them
//	design   steps[].wait, a wait step's settings in its Configuration
//	closed   id
//	limits   <key>.{max, in_use, waiting}
//	run      state, pause, title, dir, checkpoint, changes, inputs
//	         (the run's own, and the pinned item's run's)
//	step     tokens, added up across the run's steps
//	design   state[].{name, schema, default}, steps[].runs.state
//	state    run, loop_path, values, change.{step, op, name} (counted per entry)
//	confirm  inputs[].{name, default, source}, kept once it closes
//	inputs   fields[].{name, default}, kept once it closes
//	done     exit, end
//	run      operator (whether the run has one)
//	operator kind (failed, note on the run, status), and a status's
//	         headline, eta.{from, to}; for the Gen view, report and a
//	         note on a step
//	operator_work running[]
//	question about (operator_command)
//
// What the page itself sees while it follows the run, which no event
// times: when each question opened and closed, when an item of a step that
// runs no looprail settled, and when the run ended (Waits). What the server
// knows of the run beside its events: the folder it started in, which the
// header's paths are relative to, a title set or cleared once it ended
// (Input.Root, Input.Title), and for a page with a stop pinned the last
// lines each step wrote, from its logs (Input.Lines). The page's script
// reads a step's whole output.log on Show log, through the content route.
//
// Not used anywhere: timeout, step titles, phases, the content of any
// step's outputs but a for_each list and the Steps panel's, the
// consequences of a skip, the reasons of a send-back, which step waits for
// a slot. The
// rendering holds no looprail's or step's name: everything it shows comes
// from the design and the events.
//
// front/web serves it beside the Expert page. It takes the run's progress,
// timings and estimate from front/progress and keeps only their words.
// View.Text gives the status bar's words as one line, which the MCP server's
// progress notifications send. It renders agent text on the server through
// lrinfo.MD, in md.go, and strips it to plain text with plain wherever it
// clips a line. Its tests replay trimmed copies of real runs' events.jsonl,
// in testdata/, which the tests of optools read too.
package simple

import (
	"bytes"
	"embed"
	"html/template"
	"path"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ts/tsbuild"
)

// The page's scripts are not built in a fresh clone: run "go generate ./..."
// in looprail/ (or looprail-dev gen). The page's TypeScript, in ../../ts/simple/
// and ../../ts/common/, compiles to the outDir of ../../ts/simple/tsconfig.json,
// which Git does not track. Until it is built the build fails with
// "undefined: run_go_generate_in_looprail_first": an undefined symbol carries
// no prose, so its name says the command. ts_gen.go declares it, with
// builtDir, where the scripts are, and builtFrom, the hash of their sources,
// which pageScript holds them to in a test binary (tsbuild.Fresh).
//
//go:generate tsc -p ../../ts/simple
//go:generate go run ../../ts/stamp ../../ts/simple
var _ = run_go_generate_in_looprail_first

//go:embed assets
var assets embed.FS

// scripts are the compiled scripts the page carries, in order, under
// builtDir: the shared modules, then the Expert page's scripts that
// draw its modals, render.SimpleScript, then its own.
var (
	common  = []string{"common/escape.js", "common/markup.js", "common/format.js", "common/kit.js", "common/values.js", "common/json.js", "common/content.js", "common/markdown.js", "common/live-chips.js", "common/live-header.js", "common/live-modal.js", "common/live-opctl.js", "common/theme.js"}
	scripts = []string{"simple/page.js"}
)

func read(name string) string {
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// built is the compiled script name, its path under builtDir.
func built(name string) string {
	b, err := assets.ReadFile(path.Join(builtDir, name))
	if err != nil {
		panic("simple: " + tsbuild.NotBuilt + " (" + err.Error() + ")")
	}
	return string(b)
}

// pageScript is the page's script. In a test binary it holds the compiled
// scripts to their sources first (tsbuild.Fresh); render holds the Expert
// page's scripts it carries to theirs as it loads them.
func pageScript() string {
	if err := tsbuild.Fresh(builtSources, builtFrom); err != nil {
		panic("simple: " + err.Error())
	}
	var parts []string
	for _, name := range common {
		parts = append(parts, built(name))
	}
	parts = append(parts, render.SimpleScript())
	for _, name := range scripts {
		parts = append(parts, built(name))
	}
	return strings.Join(parts, "\n")
}

var (
	pageCSS = template.CSS(read("page.css"))
	pageJS  = template.JS(pageScript())
	tmpl    = template.Must(template.New("page.html.tmpl").Funcs(template.FuncMap{"plain": plain, "md": md, "mdInline": mdInline, "tag": lineTag, "fold": foldOf, "selector": render.ViewSelector}).Parse(read("page.html.tmpl")))
)

// doc is what the page's template draws.
type doc struct {
	View
	Tokens, CSS   template.CSS
	JSONCSS       template.CSS
	HeaderCSS     template.CSS
	LiveCSS       template.CSS
	JS, ThemeHead template.JS
	Sprite        template.HTML
}

// Page renders the whole page of v.
func Page(v View) ([]byte, error) {
	var b bytes.Buffer
	err := tmpl.Execute(&b, doc{View: v, Tokens: render.Tokens(), JSONCSS: render.JSONStyle(), HeaderCSS: render.HeaderStyle(), LiveCSS: render.SimpleStyle(), CSS: pageCSS, JS: pageJS, ThemeHead: render.ThemeHead(), Sprite: render.Sprite()})
	return b.Bytes(), err
}

// Selector is the selector of the run's views, the views part, which the
// Expert page draws from the Simple page's changes too: Simple, marked
// current, Expert, Setup, and State with its count once the run's design
// says it keeps state; and first, for a run with an operator while the flag
// features.gen is on, Gen, marked current on the Gen view. Its addresses
// are relative to the one token both pages are served under.
func (v View) Selector() render.Selector {
	s := render.Selector{Simple: "simple", Expert: "expert", View: "overview", Label: "Views of the run", State: v.KeepsState, Changes: v.Changes, Here: "simple"}
	if v.OffersGen {
		s.Gen = GenURL
	}
	if v.Gen != nil {
		s.Here = ViewGen
	}
	return s
}

// Parts are the parts of the page a change redraws, by the data-part that
// holds each.
var Parts = []string{"head", "ident", "state", "slots", "runclock", "inputs", "now", "op", "views", "time", "gen", "genlive", "genrest", "stack", "detail", "details", "end"}

// ActivityParts are the parts whose change, while the Gen view's live key
// stays the same, is the live steps' activity alone: their last lines and
// their counts, which the server batches (View.LiveKey).
var ActivityParts = []string{"genlive", "slots"}

// Update is one change of the page, as the server sends it to the page's
// script: the HTML of each part, and what the page shows beside them.
type Update struct {
	Parts map[string]string `json:"parts"`
	Title string            `json:"title"`
	Icon  string            `json:"icon"`
	End   string            `json:"end"`
	Needs int               `json:"needs"`
	// Asking is what the page announces when it changes, as View.Asking
	// says.
	Asking string `json:"asking,omitempty"`
}

// UpdateOf renders the parts of v. A running clock's time is left out of
// them, which the page's script writes as it swaps a part in: a part's HTML
// changes when what it shows does, not as its clocks count on.
func UpdateOf(v View) (Update, error) {
	u := Update{Parts: map[string]string{}, Title: v.Title, Icon: string(v.Favicon), End: v.End, Needs: v.Needs}
	u.Asking = v.Asking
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
	v.Time.Held = untime(v.Time.Held)
	if v.Gen != nil && v.Gen.Scene != nil {
		g := *v.Gen
		sc := *g.Scene
		sc.Lanes = slices.Clone(sc.Lanes)
		for i := range sc.Lanes {
			sc.Lanes[i].Cells = slices.Clone(sc.Lanes[i].Cells)
			for j := range sc.Lanes[i].Cells {
				cards := slices.Clone(sc.Lanes[i].Cells[j].Cards)
				for k := range cards {
					cards[k].Clock = untime(cards[k].Clock)
					cards[k].Ago = untime(cards[k].Ago)
				}
				sc.Lanes[i].Cells[j].Cards = cards
			}
		}
		g.Scene = &sc
		v.Gen = &g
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

// LiveKey is what the Gen view's live cards and tiles are apart from their
// activity, empty off the Gen view: a change of it is a change of state,
// which the server sends at once, while a change of the ActivityParts with
// the same key is activity alone, which it sends in batches.
func (v View) LiveKey() string {
	if v.Gen == nil {
		return ""
	}
	return v.Gen.LiveKey
}
