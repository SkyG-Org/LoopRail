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

type reportMark struct {
	Ref string `json:"ref" jsonschema:"A step, an item, a round or request:<id>, copied from run.outline."`
	Tag string `json:"tag" jsonschema:"do, risk, cause, watch or slow."`
	Why string `json:"why,omitempty" jsonschema:"At most 60 characters; a do mark starts with a verb."`
}

type reportGroup struct {
	Of    string `json:"of" jsonschema:"The ref of a step with for_each, copied from run.outline."`
	Noun  string `json:"noun,omitempty" jsonschema:"What one item is, as a person counts them, at most 20 characters."`
	Label string `json:"label,omitempty" jsonschema:"A path into an item's own value that names it, as $.name; the item's label when left out."`
}

type reportShow struct {
	Last  bool   `json:"last,omitempty" jsonschema:"Show the live step's last line."`
	Round bool   `json:"round,omitempty" jsonschema:"Show the round of the place's loop, with its max_loops."`
	Value string `json:"value,omitempty" jsonschema:"Show the value of output:<name>, output:<step>/<name> or state:<key>."`
	Label string `json:"label,omitempty" jsonschema:"The value's label, at most 40 characters."`
}

type reportPlace struct {
	Label string      `json:"label" jsonschema:"The stage in your own words, at most 40 characters: not the name or description of one of its own steps, no status, count, time or round."`
	Icon  string      `json:"icon,omitempty" jsonschema:"shell, agent, shell-gate, agent-gate, decision-model, human, api, mcp, looprail, wait or script; the kind of its first step when left out."`
	Refs  []string    `json:"refs" jsonschema:"The steps of the stage, each in one place, inside the pieces' looprail, or the frame's for one piece."`
	Show  *reportShow `json:"show,omitempty" jsonschema:"One live fact the place draws."`
}

type reportScene struct {
	Frame  string        `json:"frame,omitempty" jsonschema:"The ref of the looprail step, at any depth, or of one item of one, the picture is inside; left out for the whole run."`
	Lanes  *reportGroup  `json:"lanes,omitempty" jsonschema:"A for_each step above the pieces that groups them, one row per item."`
	Pieces *reportGroup  `json:"pieces,omitempty" jsonschema:"The for_each step whose items move through the places; left out for one piece, the frame itself."`
	Places []reportPlace `json:"places" jsonschema:"At most 7 stages a piece moves through, drawn in the run's order. A step in no place is not drawn."`
}

type reportPostIn struct {
	V     int          `json:"v" jsonschema:"The version of the report's format: 2."`
	Title string       `json:"title" jsonschema:"The state of play as an outcome, at most 70 characters: not the looprail's name or the run's title, no count or status."`
	Why   string       `json:"why,omitempty" jsonschema:"One sentence, at most 200 characters, only for what no picture shows: why the run is where it is, what is at risk."`
	Scene *reportScene `json:"scene,omitempty" jsonschema:"The picture of what the run does now: its frame, lanes, pieces and places. The page puts every state, count, clock and round on it."`
	Marks []reportMark `json:"marks,omitempty" jsonschema:"At most 5 stickers pinned on parts a person should look at."`
}

func (s *Server) reportTools() []tool {
	return []tool{
		{"run.outline", typed(s.outline),
			"This run as a tree, the words a progress report takes its nouns from: the looprail's name and description, each step with its ref, kind, status, round, send-backs and description, a for_each step's item counts and item labels, a looprail step's looprail with its name, description and steps, the names of the run's inputs, outputs and state keys, and the open requests. Looprail steps and for_each steps that passed are folded to one line unless open names them. Every ref is written as a report copies it."},
		{"report.post", typed(s.reportPost),
			"Post the Gen view's picture of what the run does now, its headline and its stickers; it replaces your earlier report. It refuses a report over a limit or a scene that breaks a rule and says what to fix, holds a new scene that comes too soon after the last, and answers with the live steps your scene leaves off its picture. Post nothing when your last report is still true."},
	}
}

// mostPosts is how many tries one report turn has at report.post: a
// refusal counts as one, and the last try is never refused.
const mostPosts = 3

// mostOff is how many of the live steps a scene leaves off its picture
// report.post's answer names; it counts the rest.
const mostOff = 20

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
	// Held says the report changed the scene too soon after the last that
	// did, so it was saved with that report's scene, and when a redraw is
	// allowed.
	Held string `json:"held,omitempty"`
	// OffPicture are the live steps the saved scene does not draw, by
	// their refs, at most mostOff, and OffMore counts the rest.
	OffPicture []string `json:"off_picture,omitempty"`
	OffMore    int      `json:"off_more,omitempty"`
	// Marks and Places count what was kept.
	Marks  int `json:"marks"`
	Places int `json:"places"`
}

// reportPost validates the report against the run, refuses it on the
// turn's first and second try when a text is over its limit or its scene
// breaks a rule, stamps it with the time and the count of the operator's
// notes, holds a redraw that comes too soon, saves it and journals it, and
// answers with the live steps its scene leaves off its picture.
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
			fmt.Errorf("refused, try %d of %d: nothing was saved. Fix it and post again; try %d cuts each text at its last sentence end inside its limit and drops what breaks a rule:\n- %s",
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
	out := reportPostOut{Done: fmt.Sprintf("turn %d posted its report, try %d of %d", t.N, try, mostPosts), Path: "operator/reports.jsonl",
		Dropped: res.Drops, Warnings: res.Warnings, Held: held, Marks: len(rep.Marks)}
	if rep.Scene != nil {
		out.Places = len(rep.Scene.Places)
		if snap, err := RunProgress(s.runDir, now); err == nil {
			for _, l := range rep.Scene.OffPicture(snap) {
				if len(out.OffPicture) < mostOff {
					out.OffPicture = append(out.OffPicture, l.Node.Key)
				} else {
					out.OffMore++
				}
			}
		}
	}
	return out, nil
}

// refused journals a report.post try of turn n that saved nothing, with
// what was wrong, so it counts as a try, and returns why, the try's error.
func refused(j *operator.Journal, n int, wrong []string, why error) error {
	if err := j.Append(operator.Entry{Kind: operator.EntryReportRefused, Refused: wrong}); err != nil {
		return errors.Join(why, fmt.Errorf("turn %d could not journal the try: %w", n, err))
	}
	return why
}

// lastReport is the report the operator posted last on this run, nil for
// none.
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
// report whose scene differs from last's redraws the page, which it may
// only once every seconds after the report that last did, the first
// included; a first scene after a report with none is never held. A
// redraw that comes too soon keeps last's scene, and what it says is the
// answer's held. Every report notes in Drawn when its scene was first
// posted.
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
	if wait := drawn.Add(every).Sub(now); every > 0 && wait > 0 && last.Scene != nil {
		rep.Scene, rep.Drawn = last.Scene, drawn
		return fmt.Sprintf("the redraw was held: the page keeps the scene of your last report, and a new scene is allowed in %s, at %s; your title, why and marks were saved",
			wait.Round(time.Second), drawn.Add(every).UTC().Format("15:04:05 UTC"))
	}
	rep.Drawn = now
	return ""
}

// Scene and Place are a progress report's scene and its places, which the
// operator's report turns read through this package, as report.post
// checks them.
type (
	Scene = gen.Scene
	Place = gen.Place
)

// LastScene is the scene of the report raw, as reports.jsonl keeps it, nil
// for none, and when it was first drawn.
func LastScene(raw []byte) (*Scene, time.Time, error) {
	r, err := gen.Parse(raw)
	if err != nil {
		return nil, time.Time{}, err
	}
	drawn := r.Drawn
	if drawn.IsZero() {
		drawn = r.Posted
	}
	return r.Scene, drawn, nil
}

// PartOf is the design key of the looprail the step named key in the
// events runs in, as outer/inner for outer[1]/inner/step; empty for the
// run's own steps.
func PartOf(key string) string {
	k := gen.DesignKey(key)
	if i := strings.LastIndex(k, "/"); i >= 0 {
		return k[:i]
	}
	return ""
}
