package optools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

type logReadIn struct {
	Step string `json:"step" jsonschema:"The step, as run_status names it; a step of a looprail step is <step>/<name>, or <step>[<item>]/<name> in a for_each item."`
	Loop *int   `json:"loop,omitempty" jsonschema:"Which loop of the step, from 0; its latest by default. A person's retry of a loop writes on in the same loop's log."`
	Item *int   `json:"item,omitempty" jsonschema:"Which item of a for_each step, from 0."`
	From int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max  int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type logSearchIn struct {
	Step    string `json:"step,omitempty" jsonschema:"Only this step's log, every loop and item of it; every step's log by default."`
	Pattern string `json:"pattern" jsonschema:"A regular expression (RE2 syntax, as Go reads it) the line's text must match; (?i) at its start ignores case."`
	Offset  int    `json:"offset,omitempty" jsonschema:"How many matches to pass over, 0 by default."`
	Max     int    `json:"max,omitempty" jsonschema:"The most matches to return: 50 by default, at most 200."`
}

type fixLogIn struct {
	N    int `json:"n" jsonschema:"The fix step's number: fix-<n> runs operator/proposals/<n>.toml."`
	From int `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max  int `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

func (s *Server) logTools() []tool {
	return []tool{
		{"log.read", typed(s.logRead),
			"A step run's log by lines, numbered from 1, at most 500 lines a call: what its agent thought, said and called, its commands and their output, as the run's own log holds them, one record a line."},
		{"log.search", typed(s.logSearch),
			"The lines of the step runs' logs whose text matches a pattern, each with its step, loop, item and line number for log_read."},
		{"log.summary", typed(s.logSummary),
			"The failure summaries the run wrote for a step: what its agent's live session said failed, from the open question and from each failed run's failure-summary.md."},
		{"log.fix", typed(s.logFix),
			"The log of fix step fix-<n>, by lines, as log_read gives a step's."},
	}
}

func (s *Server) sessionTools() []tool {
	return []tool{
		{"session.transcript", typed(s.transcript),
			"What a step's agent said and did, by lines: its thoughts, messages, tool calls and their results, and the files it read and edited. No harness looprail runs keeps a transcript looprail can find, so this reads the agent's records in the run's own log."},
	}
}

// runKinds are the kinds only the run's own log holds; a step run's log
// holds the others.
var runKinds = []string{logs.KindStep, logs.KindQuestion, logs.KindAnswer, logs.KindOperator, logs.KindResolution}

// stepRecords are the records of the step runs' logs, oldest first: of the
// step named so, exactly, or of every step for "".
func (s *Server) stepRecords(step string) ([]logs.Record, error) {
	q := logs.Query{Filter: logs.Filter{Step: step, Kind: logs.OneOf{Values: runKinds, Not: true}}}
	page, err := logs.Search(s.runDir, q)
	if err != nil {
		return nil, err
	}
	out := make([]logs.Record, 0, len(page.Records))
	for _, r := range slices.Backward(page.Records) {
		if step == "" || r.Step == step {
			out = append(out, r)
		}
	}
	return out, nil
}

// unit names one step run: a loop of a step, and its for_each item.
type unit struct {
	step string
	loop int
	item *int
}

func unitOf(r logs.Record) unit { return unit{step: r.Step, loop: r.Loop, item: r.Item} }

func (u unit) same(o unit) bool {
	return u.step == o.step && u.loop == o.loop && (u.item == nil) == (o.item == nil) && (u.item == nil || *u.item == *o.item)
}

func (u unit) String() string {
	s := fmt.Sprintf("loop %d", u.loop)
	if u.item != nil {
		s += fmt.Sprintf(" item %d", *u.item)
	}
	return s
}

// unitRecords are the records of one run of step: loop, its latest when
// nil, and item.
func (s *Server) unitRecords(step string, loop, item *int, keep func(logs.Record) bool) (unit, []logs.Record, error) {
	if step == "" {
		return unit{}, nil, errors.New("name a step")
	}
	all, err := s.stepRecords(step)
	if err != nil {
		return unit{}, nil, err
	}
	var units []unit
	for _, r := range all {
		u := unitOf(r)
		if !slices.ContainsFunc(units, u.same) {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return unit{}, nil, fmt.Errorf("step %q has no log yet", step)
	}
	want := unit{step: step, item: item}
	if loop != nil {
		want.loop = *loop
	} else {
		for _, u := range units {
			want.loop = max(want.loop, u.loop)
		}
	}
	if !slices.ContainsFunc(units, want.same) {
		slices.SortFunc(units, func(a, b unit) int {
			return cmp.Or(cmp.Compare(a.loop, b.loop), cmp.Compare(itemNumber(a.item), itemNumber(b.item)))
		})
		var have []string
		for _, u := range units {
			have = append(have, u.String())
		}
		return unit{}, nil, fmt.Errorf("step %q has no log for %s; it has one for %s", step, want, strings.Join(have, ", "))
	}
	var out []logs.Record
	for _, r := range all {
		if want.same(unitOf(r)) && (keep == nil || keep(r)) {
			out = append(out, r)
		}
	}
	return want, out, nil
}

func itemNumber(i *int) int {
	if i == nil {
		return -1
	}
	return *i
}

// lineOf is a record as one line of a log page.
func lineOf(r logs.Record) string {
	return fmt.Sprintf("%s %s %s: %s", r.At.UTC().Format("15:04:05.000"), r.Source, r.Kind, r.Text)
}

type logOut struct {
	Step string `json:"step"`
	Loop int    `json:"loop"`
	Item *int   `json:"item,omitempty"`
	Lines
}

func (s *Server) readUnit(call, step string, loop, item *int, from, max int, keep func(logs.Record) bool) (any, error) {
	u, recs, err := s.unitRecords(step, loop, item, keep)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(recs))
	for i, r := range recs {
		lines[i] = lineOf(r)
	}
	page, err := pageLines(lines, from, max, call)
	if err != nil {
		return nil, err
	}
	return logOut{Step: u.step, Loop: u.loop, Item: u.item, Lines: page}, nil
}

func (s *Server) logRead(_ context.Context, in logReadIn) (any, error) {
	return s.readUnit(Name("log.read"), in.Step, in.Loop, in.Item, in.From, in.Max, nil)
}

func (s *Server) logFix(_ context.Context, in fixLogIn) (any, error) {
	if in.N < 1 {
		return nil, errors.New("n is a fix step's number, from 1")
	}
	return s.readUnit(Name("log.fix"), "fix-"+strconv.Itoa(in.N), nil, nil, in.From, in.Max, nil)
}

func (s *Server) transcript(_ context.Context, in logReadIn) (any, error) {
	agent := func(r logs.Record) bool { return r.Source == logs.SourceAgent }
	return s.readUnit(Name("session.transcript"), in.Step, in.Loop, in.Item, in.From, in.Max, agent)
}

type match struct {
	Step string `json:"step"`
	Loop int    `json:"loop"`
	Item *int   `json:"item,omitempty"`
	N    int    `json:"n"`
	Text string `json:"text"`
}

type searchOut struct {
	Matches []match `json:"matches"`
	Next    int     `json:"next_offset,omitempty"`
	More    string  `json:"more,omitempty"`
}

// maxPattern bounds the length of a search's pattern.
const maxPattern = 1000

func (s *Server) logSearch(_ context.Context, in logSearchIn) (any, error) {
	if in.Pattern == "" || len(in.Pattern) > maxPattern {
		return nil, fmt.Errorf("pattern is a regular expression of 1 to %d bytes", maxPattern)
	}
	re, err := regexp.Compile(in.Pattern)
	if err != nil {
		return nil, fmt.Errorf("pattern: %w", err)
	}
	if in.Offset < 0 || in.Max < 0 || in.Max > maxItems {
		return nil, fmt.Errorf("offset is not negative, and max is at most %d", maxItems)
	}
	limit := cmp.Or(in.Max, defaultItems)
	recs, err := s.stepRecords(in.Step)
	if err != nil {
		return nil, err
	}
	// Each step run's lines are numbered from 1, as log_read numbers them.
	var runs []unit
	var counts []int
	out := searchOut{Matches: []match{}}
	seen, bytes := 0, 0
	for _, r := range recs {
		u := unitOf(r)
		i := slices.IndexFunc(runs, u.same)
		if i < 0 {
			runs, counts, i = append(runs, u), append(counts, 0), len(runs)
		}
		counts[i]++
		if !re.MatchString(r.Text) {
			continue
		}
		seen++
		if seen <= in.Offset {
			continue
		}
		text := cut(lineOf(r), maxLineBytes)
		if len(out.Matches) == limit || bytes+len(text) > maxPageBytes {
			out.Next = seen - 1
			out.More = fmt.Sprintf("call %s again with offset = %d for the next matches", Name("log.search"), out.Next)
			break
		}
		bytes += len(text)
		out.Matches = append(out.Matches, match{Step: r.Step, Loop: r.Loop, Item: r.Item, N: counts[i], Text: text})
	}
	return out, nil
}

type summaryView struct {
	From string `json:"from"`
	Text string `json:"text"`
}

type summaryOut struct {
	Step      string        `json:"step"`
	Summaries []summaryView `json:"summaries"`
	Note      string        `json:"note,omitempty"`
}

// maxSummaries bounds how many failure-summary.md files log.summary reads.
const maxSummaries = 20

func (s *Server) logSummary(_ context.Context, in struct {
	Step string `json:"step" jsonschema:"The step, as run_status names it."`
}) (any, error) {
	_, dir, err := s.findStep(in.Step)
	if err != nil {
		return nil, err
	}
	out := summaryOut{Step: in.Step, Summaries: []summaryView{}}
	a, err := rundir.ReadActivity(s.runDir)
	if err != nil {
		return nil, err
	}
	for _, q := range a.Open {
		if q.Step == in.Step && q.Failure != nil && q.Failure.Summary != "" {
			out.Summaries = append(out.Summaries, summaryView{From: "open question " + q.ID, Text: cut(q.Failure.Summary, maxTextBytes)})
		}
	}
	base := in.Step[strings.LastIndex(in.Step, "/")+1:]
	stepDir := filepath.Join(dir, "steps", url.PathEscape(base))
	var found []string
	err = filepath.WalkDir(stepDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		// A looprail step's run folder holds its own steps' summaries.
		if d.IsDir() && d.Name() == "run" {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == engine.FailureSummaryFile {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sortByTime(found)
	if len(found) > maxSummaries {
		found = found[len(found)-maxSummaries:]
	}
	for _, path := range found {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(s.runDir, path)
		out.Summaries = append(out.Summaries, summaryView{From: filepath.ToSlash(rel), Text: cut(string(b), maxTextBytes)})
	}
	if len(out.Summaries) == 0 {
		out.Note = "the run wrote no failure summary for this step"
	}
	return out, nil
}

// sortByTime orders paths oldest first by when they were written.
func sortByTime(paths []string) {
	at := map[string]time.Time{}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil {
			at[p] = info.ModTime()
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return cmp.Or(at[a].Compare(at[b]), strings.Compare(a, b)) })
}
