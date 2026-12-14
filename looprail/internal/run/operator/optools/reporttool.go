package optools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type outlineIn struct {
	Open []string `json:"open,omitempty" jsonschema:"The refs of the looprail steps and for_each steps that passed to list whole; each is folded to one line otherwise."`
	All  bool     `json:"all,omitempty" jsonschema:"List every part of the run whole, nothing folded. On a deep run that can pass the 64 KB a result holds and be cut: open the parts you need instead."`
}

type reportPostIn struct {
	V     int              `json:"v" jsonschema:"The version of the report's format: 1."`
	Title string           `json:"title" jsonschema:"What the run is doing, in your own words, at most 120 characters, with no count or status in it."`
	Body  []map[string]any `json:"body" jsonschema:"The report's components, each an object whose el is text, section, steps, items, rounds, callout or facts, with the fields your instructions list for it; empty for a run the page draws well by itself."`
}

func (s *Server) reportTools() []tool {
	return []tool{
		{"run.outline", typed(s.outline),
			"This run as a tree, the words a progress report takes its nouns from: the looprail's name and description, each step with its ref, kind, status, round, send-backs and description, a for_each step's item counts and item labels, a looprail step's looprail with its name, description and steps, the names of the run's inputs, outputs and state keys, and the open requests. Looprail steps and for_each steps that passed are folded to one line unless open names them. Every ref is written as a report copies it."},
		{"report.post", typed(s.reportPost),
			"In a report turn: post the progress report of the web page's Gen view, {v: 1, title, body}, to operator/reports.jsonl, where it replaces the earlier report. It is validated against the run: it answers with what it dropped and what it warns of, so you can fix them and post again, at most 3 times a turn."},
	}
}

// mostPosts is how many reports one report turn may post.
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
	// Components counts the components kept.
	Components int `json:"components"`
}

// reportPost validates the report against the run, stamps it with the
// time and the count of the operator's notes, saves it and journals it.
func (s *Server) reportPost(_ context.Context, in reportPostIn) (any, error) {
	if in.Body == nil {
		in.Body = []map[string]any{}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	run, err := appliedEvents(s.runDir)
	if err != nil {
		return nil, err
	}
	res, err := gen.Check(raw, run)
	if err != nil {
		return nil, err
	}
	notes, err := s.folder.Notes()
	if err != nil {
		return nil, fmt.Errorf("reading notes.md: %w", err)
	}
	rep := res.Report
	rep.Posted, rep.Notes = s.clock().UTC(), len(notes)
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("report.post"), operator.TurnReport)
	if err != nil {
		return nil, err
	}
	posted := 0
	for _, e := range entries {
		if e.Kind == operator.EntryReport {
			posted++
		}
	}
	if posted >= mostPosts {
		return nil, fmt.Errorf("turn %d already posted %d reports, the most a turn posts: end the turn", t.N, mostPosts)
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
	return reportPostOut{Done: fmt.Sprintf("turn %d posted its report", t.N), Path: "operator/reports.jsonl",
		Dropped: res.Drops, Warnings: res.Warnings, Components: count(rep.Body)}, nil
}

func count(body []gen.Component) int {
	n := len(body)
	for _, c := range body {
		n += count(c.Body)
	}
	return n
}
