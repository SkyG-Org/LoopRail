package optools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type outlineIn struct {
	Open []string `json:"open,omitempty" jsonschema:"The refs of the looprail steps and for_each steps that passed to list whole; each is folded to one line otherwise."`
	All  bool     `json:"all,omitempty" jsonschema:"List every part of the run whole, nothing folded. On a deep run that can pass the 64 KB a result holds and be cut: open the parts you need instead."`
}

type reportName struct {
	Ref   string `json:"ref" jsonschema:"A step or an item, copied from run.outline."`
	Label string `json:"label" jsonschema:"What the step or item is in this run, at most 28 characters."`
}

type reportMark struct {
	Ref string `json:"ref" jsonschema:"A step, an item, a round or request:<id>, copied from run.outline."`
	Tag string `json:"tag" jsonschema:"do, risk, cause, watch or slow."`
	Why string `json:"why,omitempty" jsonschema:"At most 60 characters; a do mark starts with a verb."`
}

type reportPostIn struct {
	V     int              `json:"v" jsonschema:"The version of the report's format: 1."`
	Title string           `json:"title" jsonschema:"The state of play as an outcome, at most 70 characters: not the looprail's name or the run's title, no count or status."`
	Why   string           `json:"why,omitempty" jsonschema:"One sentence, at most 200 characters, only for what no picture shows: why the run is where it is, what is at risk."`
	Lens  string           `json:"lens,omitempty" jsonschema:"Which visual leads: flow, items, time or attention."`
	Focus string           `json:"focus,omitempty" jsonschema:"The one ref the lens opens on."`
	Names []reportName     `json:"names,omitempty" jsonschema:"At most 6 labels for steps or items, drawn beside their own names."`
	Marks []reportMark     `json:"marks,omitempty" jsonschema:"At most 5 stickers pinned on parts a person should look at."`
	Body  []map[string]any `json:"body,omitempty" jsonschema:"Optional: at most 3 components, a steps component with phases to group the run's own steps, or facts, shown as tiles with show: tiles."`
}

func (s *Server) reportTools() []tool {
	return []tool{
		{"run.outline", typed(s.outline),
			"This run as a tree, the words a progress report takes its nouns from: the looprail's name and description, each step with its ref, kind, status, round, send-backs and description, a for_each step's item counts and item labels, a looprail step's looprail with its name, description and steps, the names of the run's inputs, outputs and state keys, and the open requests. Looprail steps and for_each steps that passed are folded to one line unless open names them. Every ref is written as a report copies it."},
		{"report.post", typed(s.reportPost),
			"Post the caption of the Gen view; it replaces your earlier report. It refuses a report over a limit and says what to cut. Post nothing when your last report is still true."},
	}
}

// mostPosts is how many tries one report turn has at report.post: a
// refusal counts as one, and the last try is never refused.
const mostPosts = 3

func (s *Server) outline(_ context.Context, in outlineIn) (any, error) {
	snap, err := RunProgress(s.runDir, s.clock())
	if err != nil {
		return nil, err
	}
	return gen.OutlineOf(snap, in.Open, in.All), nil
}

type reportPostOut struct {
	Done     string   `json:"done"`
	Path     string   `json:"path"`
	Dropped  []string `json:"dropped,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	// Held says the report changed the lens or the focus too soon after
	// the last that did, so it was saved with that report's.
	Held string `json:"held,omitempty"`
	// Marks, Names and Components count what was kept.
	Marks      int `json:"marks"`
	Names      int `json:"names"`
	Components int `json:"components"`
}

// reportPost validates the report against the run, refuses it on the
// turn's first and second try when a text is over its limit, stamps it
// with the time and the count of the operator's notes, holds a redraw
// that comes too soon, saves it and journals it.
func (s *Server) reportPost(_ context.Context, in reportPostIn) (any, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	run, err := appliedEvents(s.runDir)
	if err != nil {
		return nil, err
	}
	notes, err := s.folder.Notes()
	if err != nil {
		return nil, fmt.Errorf("reading notes.md: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("report.post"), operator.TurnReport)
	if err != nil {
		return nil, err
	}
	try := 1 + len(slices.DeleteFunc(entries, func(e operator.Entry) bool {
		return e.Kind != operator.EntryReport && e.Kind != operator.EntryReportRefused
	}))
	if try > mostPosts {
		return nil, fmt.Errorf("turn %d already tried report.post %d times, the most a turn posts: end the turn", t.N, mostPosts)
	}
	last, err := s.lastReport()
	if err != nil {
		return nil, err
	}
	res, err := gen.Check(raw, run, gen.Options{Refuse: try < mostPosts, Last: last})
	if err != nil {
		return nil, refused(j, t.N, []string{err.Error()},
			fmt.Errorf("try %d of %d failed: nothing was saved. %w", try, mostPosts, err))
	}
	if len(res.Refusals) > 0 {
		return nil, refused(j, t.N, res.Refusals,
			fmt.Errorf("refused, try %d of %d: nothing was saved. Cut and post again; try %d cuts each at its last sentence end inside the limit:\n- %s",
				try, mostPosts, mostPosts, strings.Join(res.Refusals, "\n- ")))
	}
	now := s.clock().UTC()
	rep := res.Report
	rep.Posted, rep.Notes = now, len(notes)
	held := redraw(&rep, last, time.Duration(t.RedrawSeconds)*time.Second, now)
	b, err := json.Marshal(rep)
	if err != nil {
		return nil, err
	}
	saved, err := s.folder.AppendReport(b)
	if err != nil {
		return nil, fmt.Errorf("saving the report to operator/reports.jsonl: %w", err)
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryReport, Report: saved}); err != nil {
		return nil, fmt.Errorf("turn %d saved its report to operator/reports.jsonl, but journaling it failed: %w", t.N, err)
	}
	return reportPostOut{Done: fmt.Sprintf("turn %d posted its report, try %d of %d", t.N, try, mostPosts), Path: "operator/reports.jsonl",
		Dropped: res.Drops, Warnings: res.Warnings, Held: held, Marks: len(rep.Marks), Names: len(rep.Names), Components: count(rep.Body)}, nil
}

// refused journals a report.post try of turn n that saved nothing, with
// what was wrong, so it counts as a try, and returns why, the try's error.
func refused(j *operator.Journal, n int, wrong []string, why error) error {
	if err := j.Append(operator.Entry{Kind: operator.EntryReportRefused, Refused: wrong}); err != nil {
		return errors.Join(why, fmt.Errorf("turn %d could not journal the try: %w", n, err))
	}
	return why
}

// lastReport is the report the operator posted last, nil for none.
func (s *Server) lastReport() (*gen.Report, error) {
	reps, err := s.folder.Reports()
	if err != nil {
		return nil, fmt.Errorf("reading operator/reports.jsonl: %w", err)
	}
	if len(reps) == 0 {
		return nil, nil
	}
	r, err := gen.Parse(reps[len(reps)-1])
	if err != nil {
		return nil, errors.Join(errors.New("the last report of operator/reports.jsonl"), err)
	}
	return &r, nil
}

// redraw applies the redraw rule to rep, posted at now after last: a
// report whose lens or focus differs from last's redraws the page, which
// it may only once every seconds after the report that last did, the first
// included. A redraw that comes too soon keeps last's lens and focus, and
// what it says is the answer's held. Every report notes in Drawn when its
// lens and focus were first posted.
func redraw(rep *gen.Report, last *gen.Report, every time.Duration, now time.Time) string {
	if last == nil {
		rep.Drawn = now
		return ""
	}
	drawn := last.Drawn
	if drawn.IsZero() {
		drawn = last.Posted
	}
	if !rep.Redraws(*last) {
		rep.Drawn = drawn
		return ""
	}
	if wait := drawn.Add(every).Sub(now); every > 0 && wait > 0 {
		lens, focus := rep.Lens, rep.Focus
		rep.Lens, rep.Focus, rep.Drawn = last.Lens, last.Focus, drawn
		return fmt.Sprintf("the redraw was held: the page keeps the lens %q and the focus %q of your last report for %s more, rather than %q and %q; your title, why, names and marks were saved",
			rep.Lens, rep.Focus, wait.Round(time.Second), lens, focus)
	}
	rep.Drawn = now
	return ""
}

func count(body []gen.Component) int {
	n := len(body)
	for _, c := range body {
		n += count(c.Body)
	}
	return n
}
