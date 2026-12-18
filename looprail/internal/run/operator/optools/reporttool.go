package optools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type outlineIn struct {
	Open []string `json:"open,omitempty" jsonschema:"The refs of the looprail steps and for_each steps that passed to list whole; each is folded to one line otherwise."`
	All  bool     `json:"all,omitempty" jsonschema:"List every part of the run whole, nothing folded. On a deep run that can pass the 64 KB a result holds and be cut: open the parts you need instead."`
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
	Label string      `json:"label" jsonschema:"The stage in your own words, at most 40 characters: not the name or description of one of its own steps, no digit."`
	Icon  string      `json:"icon,omitempty" jsonschema:"scene only: shell, agent, shell-gate, agent-gate, decision-model, human, api, mcp, looprail, wait or script; the kind of its first step when left out."`
	Refs  []string    `json:"refs" jsonschema:"The steps of the stage, copied from run.outline."`
	Show  *reportShow `json:"show,omitempty" jsonschema:"scene only: one live fact the place draws."`
}

type reportFocus struct {
	Shape  string        `json:"shape" jsonschema:"fact, flow, items, loop, fork or scene; or none, with no other field, to clear the picture of your last report."`
	Why    string        `json:"why,omitempty" jsonschema:"Why this picture says more than the sentence, at most 100 characters."`
	Ref    string        `json:"ref,omitempty" jsonschema:"fact: the step its value is of; loop and fork: the gate, a step with on_fail."`
	Value  string        `json:"value,omitempty" jsonschema:"fact: one token and nothing else, as {clock:REF}, {count:REF} or {waited:REQUEST}."`
	Label  string        `json:"label,omitempty" jsonschema:"fact: what the value is, at most 60 characters."`
	Of     string        `json:"of,omitempty" jsonschema:"items: the for_each step whose items the picture shows."`
	Noun   string        `json:"noun,omitempty" jsonschema:"items and loop: what one item or one round is, at most 20 characters, as part or draft."`
	Each   []reportPlace `json:"each,omitempty" jsonschema:"items: 2 to 5 stops each item moves through, each a label and the steps under of it holds."`
	Work   string        `json:"work,omitempty" jsonschema:"loop: the step the gate sends the run back to."`
	Judge  string        `json:"judge,omitempty" jsonschema:"loop: the step whose words judge each round."`
	Pass   string        `json:"pass,omitempty" jsonschema:"fork: what follows when the gate passes, at most 90 characters."`
	Fail   string        `json:"fail,omitempty" jsonschema:"fork: what follows when it does not, at most 90 characters."`
	Frame  string        `json:"frame,omitempty" jsonschema:"scene: the ref of the looprail step, at any depth, or of one item of one, the scene is inside; left out for the whole run."`
	Lanes  *reportGroup  `json:"lanes,omitempty" jsonschema:"scene: a for_each step above the pieces that groups them, one row per item."`
	Pieces *reportGroup  `json:"pieces,omitempty" jsonschema:"scene: the for_each step whose items move through the places; left out for one piece, the frame itself."`
	Places []reportPlace `json:"places,omitempty" jsonschema:"flow: 2 to 5 stages in the run's order; scene: at most 7 stages a piece moves through."`
}

type reportPin struct {
	Ref     string `json:"ref,omitempty" jsonschema:"The agent step; agent.ref when left out."`
	Seq     uint64 `json:"seq" jsonschema:"The seq of one of its thought or message lines, as log.read gives it."`
	Because string `json:"because" jsonschema:"Why this line is the news, at most 140 characters."`
}

type reportAgent struct {
	Ref     string     `json:"ref,omitempty" jsonschema:"The live agent step the page shows, copied from run.outline; the longest running when left out. Stays until a later report changes it."`
	As      string     `json:"as,omitempty" jsonschema:"A name for it, at most 24 characters, as the coder. Stays until a later report changes it."`
	Doing   string     `json:"doing,omitempty" jsonschema:"What it is doing, in your words, at most 140 characters: never its newest line again."`
	Next    string     `json:"next,omitempty" jsonschema:"What comes next, at most 160 characters."`
	Pin     *reportPin `json:"pin,omitempty" jsonschema:"One line of its log to pick out, only when it is the news."`
	QuietOK string     `json:"quiet_ok,omitempty" jsonschema:"How long it may stay inside one tool call with no result, or with no record yet, before the page asks a person to look, 1m to 15m, as 5m. Stays until a later report changes it."`
	Plan    []string   `json:"plan,omitempty" jsonschema:"The parts of its work, only when the agent named them itself, in its own words."`
	At      int        `json:"at,omitempty" jsonschema:"The part of plan it is on, from 0."`
}

type reportNote struct {
	Ref  string `json:"ref" jsonschema:"request:<id> of an open request, stall:<step> of a live agent step quiet past its quiet_ok, or fault:<step> of a failed step."`
	Crux string `json:"crux,omitempty" jsonschema:"The matter in one line, at most 140 characters; the page shows it in place of the question."`
	Lean string `json:"lean,omitempty" jsonschema:"request only: the id of the option you lean to; needs sure and why."`
	Sure string `json:"sure,omitempty" jsonschema:"How sure you are of the lean: low, some or high."`
	Why  string `json:"why,omitempty" jsonschema:"Why you lean that way, at most 140 characters."`
}

type reportPostIn struct {
	V         int          `json:"v" jsonschema:"The version of the report's format: 3."`
	Matters   string       `json:"matters,omitempty" jsonschema:"In your first report: what a person cares about in this run, at most 140 characters. Stays until a later report changes it."`
	Now       string       `json:"now" jsonschema:"One sentence of what the run does now, at most 140 characters. No digit: write a token, as {clock:REF}, for any state, count, clock or round."`
	Because   string       `json:"because,omitempty" jsonschema:"One sentence, at most 200 characters, only for what the page does not show: the cause, the risk."`
	Focus     *reportFocus `json:"focus,omitempty" jsonschema:"One picture, only when it says more than the sentence, with why. Stays until a later report changes it, or clears it with the shape none, at most once per gen.redraw_every_minutes."`
	Agent     *reportAgent `json:"agent,omitempty" jsonschema:"The live agent step the page shows, and what it is doing in your words."`
	Attention []reportNote `json:"attention,omitempty" jsonschema:"A note on a row of What asks you: an open request, a stall or a failed step; on a request only with a lean."`
	More      []string     `json:"more,omitempty" jsonschema:"At most 2 earlier pictures of this run to keep one click away, as shape:ref, as items:<step>."`
}

func (s *Server) reportTools() []tool {
	return []tool{
		{"run.outline", typed(s.outline),
			"This run as a tree, the words a progress report takes its nouns from: the looprail's name and description, each step with its ref, kind, status, round, send-backs and description, a for_each step's item counts and item labels, a looprail step's looprail with its name, description and steps, the names of the run's inputs, outputs and state keys, and the open requests with their option ids. Looprail steps and for_each steps that passed are folded to one line unless open names them. Every ref is written as a report copies it."},
		{"report.post", typed(s.reportPost),
			"Post the Gen view's report: one sentence of what the run does now, at most one picture, the live agent step in your words, and notes on what asks a person. What it leaves out of matters, focus and the agent's ref, as and quiet_ok stays from your last report. A focus of the shape none clears the picture. It refuses what breaks a rule and says what to fix, holds a new or cleared picture that comes too soon after the last, and answers with the live steps the page does not draw. Post nothing when your last report is still true."},
	}
}

// mostPosts is how many tries one report turn has at report.post: a
// refusal counts as one, and the last try is never refused.
const mostPosts = 3

// mostOff is how many of the live steps the page does not draw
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
	// Held says the report changed the picture too soon after the last
	// that did, so it was saved with that report's picture, and when a
	// redraw is allowed.
	Held string `json:"held,omitempty"`
	// Kept says what carried over from the last report.
	Kept []string `json:"kept,omitempty"`
	// OffPicture are the live steps the page does not draw, by their
	// refs, at most mostOff, and OffMore counts the rest.
	OffPicture []string `json:"off_picture,omitempty"`
	OffMore    int      `json:"off_more,omitempty"`
	// Shape is the saved picture's shape, empty for none.
	Shape string `json:"shape,omitempty"`
}

// reportPost validates the report against the run, refuses it on the
// turn's first and second try when it breaks a rule, carries over what it
// leaves out from the last report, holds a redraw that comes too soon,
// stamps it with the time, the count of the operator's notes and its now
// as the page says it, saves it and journals it, and answers with the live
// steps the page does not draw.
func (s *Server) reportPost(_ context.Context, in reportPostIn) (any, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC()
	snap, err := RunProgress(s.runDir, now)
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
	all, err := s.reports()
	if err != nil {
		return nil, err
	}
	var last *gen.Report
	var pictures []gen.Focus
	for i := range all {
		if f := all[i].Focus; f != nil {
			pictures = append(pictures, *f)
		}
		last = &all[i]
	}
	agentLog := s.agentLogs()
	quiet := time.Duration(t.QuietSeconds) * time.Second
	res, err := gen.Check(raw, snap, gen.Options{Refuse: try < mostPosts, Last: last, Pictures: pictures, Now: now, Logs: agentLog, QuietOK: quiet})
	if err != nil {
		return nil, refused(j, t.N, []string{err.Error()},
			fmt.Errorf("try %d of %d failed: nothing was saved. %w", try, mostPosts, err))
	}
	if len(res.Refusals) > 0 {
		return nil, refused(j, t.N, res.Refusals,
			fmt.Errorf("refused, try %d of %d: nothing was saved. Fix it and post again; try %d cuts each text at its last sentence end inside its limit and drops what breaks a rule:\n- %s",
				try, mostPosts, mostPosts, strings.Join(res.Refusals, "\n- ")))
	}
	rep := res.Report
	kept := carried(rep, last)
	rep.Carry(last)
	rep.Posted, rep.Notes = now, len(notes)
	held := redraw(&rep, last, time.Duration(t.RedrawSeconds)*time.Second, now)
	values := &gen.Values{Find: gen.NewFinder(snap), Run: snap.Run, Now: now, Logs: agentLog, Waits: snap.Waits}
	rep.Said = gen.Plain(values.Fill(rep.Now))
	if last != nil {
		rep.Earlier = append(slices.Clone(last.Earlier), gen.Said{Now: cmp.Or(last.Said, last.Now), At: last.Posted})
		if n := len(rep.Earlier); n > gen.MostEarlier {
			rep.Earlier = rep.Earlier[n-gen.MostEarlier:]
		}
	}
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
		Dropped: res.Drops, Warnings: res.Warnings, Held: held, Kept: kept}
	if rep.Focus != nil {
		out.Shape = rep.Focus.Shape
	}
	for _, l := range rep.OffPicture(snap) {
		if len(out.OffPicture) < mostOff {
			out.OffPicture = append(out.OffPicture, l.Node.Key)
		} else {
			out.OffMore++
		}
	}
	return out, nil
}

// carried says what of last the report rep leaves out and keeps.
func carried(rep gen.Report, last *gen.Report) []string {
	if last == nil {
		return nil
	}
	var out []string
	if rep.Matters == "" && last.Matters != "" {
		out = append(out, "matters")
	}
	if rep.Focus == nil && !rep.Cleared && last.Focus != nil {
		out = append(out, "focus, a "+last.Focus.Shape)
	}
	if la := last.Agent; la != nil && la.Ref != "" && (rep.Agent == nil || rep.Agent.Ref == "" || rep.Agent.Ref == la.Ref) {
		out = append(out, "agent.ref "+la.Ref)
	}
	return out
}

// agentLogs reads what the log of each step says, by its name in the
// events, as the page's agent card reads it, each step once per call.
func (s *Server) agentLogs() func(key string) *gen.Activity {
	seen := map[string]*gen.Activity{}
	return func(key string) *gen.Activity {
		if a, ok := seen[key]; ok {
			return a
		}
		recs, err := s.stepRecords(key)
		var a *gen.Activity
		if err == nil && len(recs) > 0 {
			a = &gen.Activity{}
			for _, r := range recs {
				if sg, ok := gen.SignOf(r.Seq, r.At, r.Source, r.Kind, r.Block, r.Text, r.Data); ok {
					a.Add(r.Loop, sg)
				}
			}
		}
		seen[key] = a
		return a
	}
}

// refused journals a report.post try of turn n that saved nothing, with
// what was wrong, so it counts as a try, and returns why, the try's error.
func refused(j *operator.Journal, n int, wrong []string, why error) error {
	if err := j.Append(operator.Entry{Kind: operator.EntryReportRefused, Refused: wrong}); err != nil {
		return errors.Join(why, fmt.Errorf("turn %d could not journal the try: %w", n, err))
	}
	return why
}

// reports are the reports the operator posted on this run, oldest first.
func (s *Server) reports() ([]gen.Report, error) {
	reps, err := s.folder.Reports()
	if err != nil {
		return nil, fmt.Errorf("reading operator/reports.jsonl: %w", err)
	}
	out := make([]gen.Report, 0, len(reps))
	for i, raw := range reps {
		r, err := gen.Parse(raw)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("report %d of operator/reports.jsonl", i+1), err)
		}
		out = append(out, r)
	}
	return out, nil
}

// redraw applies the redraw rule to rep, posted at now after last: a
// report whose picture differs from last's redraws the page, a clear
// included, which it may only once every seconds after the report that
// last did. Until the run's first picture the page drew none, so that
// picture is never held; once one was drawn, a picture after a clear is
// held like any other. A redraw that comes too soon keeps last's picture,
// or none, and what it says is the answer's held. Every report notes in
// Drawn when the page last redrew, zero while it never drew a picture.
func redraw(rep *gen.Report, last *gen.Report, every time.Duration, now time.Time) string {
	if last == nil {
		if rep.Focus != nil {
			rep.Drawn = now
		}
		return ""
	}
	drawn := last.Drawn
	if drawn.IsZero() && last.Focus != nil {
		drawn = last.Posted
	}
	if !rep.Redraws(*last) {
		rep.Drawn = drawn
		return ""
	}
	if wait := drawn.Add(every).Sub(now); every > 0 && wait > 0 && !drawn.IsZero() {
		kept := "the picture of your last report"
		if last.Focus == nil {
			kept = "no picture, as your last report cleared it"
		}
		rep.Focus, rep.Drawn = last.Focus, drawn
		return fmt.Sprintf("the redraw was held: the page keeps %s, and a new one is allowed in %s, at %s; the rest of your report was saved",
			kept, wait.Round(time.Second), drawn.Add(every).UTC().Format("15:04:05 UTC"))
	}
	rep.Drawn = now
	return ""
}

// LastReport is the report raw, as reports.jsonl keeps it.
func LastReport(raw []byte) (gen.Report, error) { return gen.Parse(raw) }

// AgentLines are the thoughts and messages the step named key in the
// events wrote since since, each whole, oldest first, as a report turn's
// prompt gives them: its seq, its time, its kind and its text on one line.
// They are the newest within most bytes, and left counts the older ones
// left out.
func AgentLines(dir, key string, since time.Time, most int) (lines []string, left int, err error) {
	page, err := logs.Search(dir, logs.Query{Filter: logs.Filter{Step: key, Kind: logs.OneOf{Values: []string{logs.KindThought, logs.KindMessage}}}, Limit: 2000})
	if err != nil {
		return nil, 0, err
	}
	a := &gen.Activity{}
	for _, r := range slices.Backward(page.Records) {
		if r.Step != key || r.At.Before(since) {
			continue
		}
		if sg, ok := gen.SignOf(r.Seq, r.At, r.Source, r.Kind, r.Block, r.Text, r.Data); ok {
			a.Add(r.Loop, sg)
		}
	}
	size := 0
	for i, q := range slices.Backward(a.Quotes) {
		line := fmt.Sprintf("- seq %d · %s · %s: %s", q.Seq(), q.At.UTC().Format("15:04:05"), q.Kind, text.OneLine(q.Text))
		if size+len(line)+1 > most {
			left = i + 1
			break
		}
		size += len(line) + 1
		lines = append(lines, line)
	}
	slices.Reverse(lines)
	return lines, left, nil
}

// Report, Focus and Agent are a progress report, its picture and its
// agent step, which the operator's report turns read through this
// package, as report.post checks them.
type (
	Report = gen.Report
	Focus  = gen.Focus
	Agent  = gen.Agent
)

// DefaultQuietOK is how long a live agent step may stay quiet when no
// setting and no report says.
const DefaultQuietOK = gen.DefaultQuietOK

// Words is a duration in words, as the Gen view writes it.
func Words(d time.Duration) string { return gen.Words(d) }

// Within says the step named key in the events is the step ref names or
// runs inside it.
func Within(key, ref string) bool { return gen.Within(key, ref) }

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
