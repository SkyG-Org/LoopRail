package simple

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// count writes a number as looprail.kit.count does on the Expert page.
func TestCountWritesNumbersAsTheExpertPage(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1.0k", 459300: "459.3k", 39700000: "39.70M", 2_500_000_000: "2.50B"} {
		if got := count(n); got != want {
			t.Errorf("count(%d) = %q, want %q", n, got, want)
		}
	}
}

// The run bar shows what the Expert page's does: the limits that cap,
// saturated first and then by name, the agent. prefix dropped; the tokens
// of every step added up; the code changed; and, folded, the busy slots,
// the context and the code on one line.
func TestTheRunBarShowsTheSlotsAndTotals(t *testing.T) {
	waiting := 19
	run := &model.Run{State: events.RunRunning, Limits: map[string]events.Limit{
		"agent.claude-agent-acp": {Max: 8, InUse: 3}, "agent.codex-acp": {Max: 8}, "operator": {Max: 5}, "shell": {Max: 4, InUse: 4, Waiting: &waiting}, "nocap": {InUse: 2},
	}, Changes: &events.Changes{Added: 2677, Removed: 196, FilesEdited: 59, FilesRead: 95},
		Steps:   []*model.Step{{Tokens: &events.Tokens{In: 39_000_000, Out: 459_300, Context: 419_500}}, {Tokens: &events.Tokens{In: 700_000}}, {}},
		Earlier: []*model.Step{{Tokens: &events.Tokens{Context: 1}}}}
	b := &builder{run: run}
	r := b.runBar(&View{})
	var names []string
	for _, m := range r.Meters {
		names = append(names, m.Name)
	}
	if !slices.Equal(names, []string{"shell", "claude-agent-acp", "codex-acp", "operator"}) || !r.Meters[0].Full || r.Meters[0].Waiting != 19 || r.Meters[1].Fill != "width:38%" || !r.Meters[2].Idle {
		t.Errorf("the meters %+v", r.Meters)
	}
	if r.State != "st-running" || r.Words != "running" || r.Busy != 7 || r.Slots != 25 {
		t.Errorf("the pill %s %s, busy %d of %d", r.State, r.Words, r.Busy, r.Slots)
	}
	var tokens []string
	for _, p := range r.Tokens {
		tokens = append(tokens, p.N+" "+p.W)
	}
	if strings.Join(tokens, ", ") != "39.70M in, 459.3k out, 419.5k ctx" || r.TokSum == nil || *r.TokSum != (Piece{"419.5k", "ctx"}) {
		t.Errorf("the tokens %v, folded %v", tokens, r.TokSum)
	}
	if r.Changed == nil || *r.Changed != (Changed{Added: 2677, Removed: 196, Edited: 59, Read: 95}) {
		t.Errorf("the code %+v", r.Changed)
	}
	page, err := UpdateOf(View{RunBar: r})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<span class="sn">7</span><span class="sw">/25 busy</span><span class="sw"> · </span><span class="sn">419.5k</span><span class="sw"> ctx</span><span class="sw"> · </span><span class="add">+2677</span><span class="del"> −196</span>`,
		`<span class="mcount" aria-hidden="true">4/4</span><span class="mwait" aria-hidden="true">+19</span>`, `data-stat="tokens"`, `data-stat="code"`} {
		if !strings.Contains(page.Parts["slots"], want) {
			t.Errorf("the slots part has no %s:\n%s", want, page.Parts["slots"])
		}
	}
	if ended := b.runBar(&View{End: "passed"}); ended.State != "st-passed" || len(ended.Meters) != 0 {
		t.Errorf("an ended run's bar %+v", ended)
	}
}

// The chevron of Slots & totals is hidden while the run has no limit slot
// and no total, as on the Expert page, and shows once it has one.
func TestTheSlotsChevronHidesWhileThereIsNothingToShow(t *testing.T) {
	const chevron = `<button type="button" class="fold" data-fold="slots" aria-expanded="false"`
	for _, c := range []struct {
		name   string
		run    *model.Run
		hidden bool
	}{
		{"an empty run", &model.Run{State: events.RunRunning}, true},
		{"a run with a limit", &model.Run{State: events.RunRunning, Limits: map[string]events.Limit{"shell": {Max: 4, InUse: 1}}}, false},
		{"a run with tokens", &model.Run{State: events.RunRunning, Steps: []*model.Step{{Tokens: &events.Tokens{In: 10}}}}, false},
		{"a run with changes", &model.Run{State: events.RunRunning, Changes: &events.Changes{Added: 1}}, false},
	} {
		r := (&builder{run: c.run}).runBar(&View{})
		if r.Empty() != c.hidden {
			t.Errorf("%s: Empty() = %v", c.name, r.Empty())
		}
		page, err := Page(View{RunBar: r})
		if err != nil {
			t.Fatal(err)
		}
		want := chevron + " title"
		if c.hidden {
			want = chevron + " hidden title"
		}
		if !strings.Contains(string(page), want) {
			t.Errorf("%s: the page has no %s", c.name, want)
		}
	}
}
