package simple

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// genRun is a run of an invented looprail with an operator, built event by
// event: a shell step, a looprail step per item with an agent step and a
// shell step of its own, a gate that sends the run back to the first, and
// a last step. agents are what each agent step's log says, and last the
// report posted last.
type genRun struct {
	t         *testing.T
	run       *model.Run
	w         *Waits
	at        time.Time
	agents    map[string]*gen.Activity
	decisions []Decision
	last      *gen.Report
	pictures  []gen.Focus
	seq       uint64
}

func genDesign() *events.Design {
	return &events.Design{Event: "design", Looprail: "demo", Description: "Does the work.", Steps: []events.DesignStep{
		{Step: "prepare", Kind: "shell", Description: "Gets ready."},
		{Step: "work", Kind: "looprail", Description: "Works on one part.", ForEach: "{{ inputs.parts }}", Needs: []string{"prepare"}, Runs: &events.DesignRuns{Looprail: "one-part", Description: "Works on a part."}},
		{Step: "work/do", Kind: "agent", Description: "Does it."},
		{Step: "work/verify", Kind: "shell", Description: "Verifies it.", Needs: []string{"work/do"}},
		{Step: "gate", Kind: "shell-gate", Description: "Passes when all is well.", Needs: []string{"work"}, OnFail: "prepare", MaxLoops: 3},
		{Step: "finish", Kind: "shell", Description: "Wraps up.", Needs: []string{"gate"}},
	}}
}

func newGenRun(t *testing.T) *genRun {
	return newGenRunOf(t, genDesign())
}

func newGenRunOf(t *testing.T, design *events.Design) *genRun {
	g := &genRun{t: t, run: model.New(), at: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC), agents: map[string]*gen.Activity{}}
	g.w = NewWaits(g.at)
	g.apply(design, &events.Run{Event: "run", State: events.RunRunning, Operator: true, Inputs: map[string]map[string]any{"": {"parts": "a,b"}}})
	return g
}

func (g *genRun) apply(evs ...any) {
	for _, ev := range evs {
		g.run.Apply(ev)
		g.w.Observe(g.run, g.at)
	}
}

// later moves the run's clock on by d.
func (g *genRun) later(d time.Duration) time.Time {
	g.at = g.at.Add(d)
	return g.at
}

func (g *genRun) step(name, status string, loops int, item *int, loopPath string, started, finished *time.Time) {
	g.apply(&events.Step{Event: "step", Step: name, Status: status, Loops: loops, Item: item, LoopPath: loopPath, Started: started, Finished: finished})
}

// sign adds a record of the agent step key's log, written now.
func (g *genRun) sign(key, kind, text string) {
	g.seq++
	a := g.agents[key]
	if a == nil {
		a = &gen.Activity{}
		g.agents[key] = a
	}
	s := gen.Sign{Seq: g.seq, At: g.at, Kind: kind, Block: strconv.FormatUint(g.seq, 10), Text: text}
	switch kind {
	case gen.SignCall:
		s.Tool = text
	case gen.SignFile:
		s.Path, s.Edited = text, true
	}
	a.Add(1, s)
}

// report posts body as report.post does on its last try: checked, with
// what it leaves out carried over from the last, and stamped.
func (g *genRun) report(body string) gen.Result {
	g.t.Helper()
	snap := progress.New(g.run, g.w.Waits, g.at, progress.Options{})
	logs := func(key string) *gen.Activity { return g.agents[key] }
	res, err := gen.Check([]byte(body), snap, gen.Options{Last: g.last, Pictures: g.pictures, Now: g.at, Logs: logs})
	if err != nil {
		g.t.Fatal(err)
	}
	rep := res.Report
	rep.Carry(g.last)
	rep.Posted, rep.Drawn = g.at, g.at
	if g.last != nil {
		if !rep.Redraws(*g.last) {
			rep.Drawn = g.last.Drawn
		}
		rep.Earlier = append(slices.Clone(g.last.Earlier), gen.Said{Now: g.last.Said, At: g.last.Posted})
	}
	v := &gen.Values{Find: gen.NewFinder(snap), Run: g.run, Now: g.at, Logs: logs, Waits: g.w.Waits}
	rep.Said = gen.Plain(v.Fill(rep.Now))
	b, err := json.Marshal(rep)
	if err != nil {
		g.t.Fatal(err)
	}
	g.apply(&events.Operator{Event: "operator", Kind: "report", Text: rep.Said, Report: b})
	g.last = &rep
	if rep.Focus != nil {
		g.pictures = append(g.pictures, *rep.Focus)
	}
	return res
}

// raw posts a report as it was recorded, of any version.
func (g *genRun) raw(body string) {
	g.apply(&events.Operator{Event: "operator", Kind: "report", Report: []byte(body)})
}

func (g *genRun) view() View {
	return Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen, Gen: true, Agents: g.agents, Decisions: g.decisions})
}

func (g *genRun) page() string {
	g.t.Helper()
	return pageOf(g.t, g.view())
}

func pageOf(t *testing.T, v View) string {
	t.Helper()
	b, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	return markup(b)
}

func ptr[T any](v T) *T { return &v }

// started runs prepare and the first item of work, whose agent step
// thinks, says, calls a tool and edits a file.
func (g *genRun) started() {
	s := g.at
	g.step("prepare", "running", 1, nil, "", &s, nil)
	f := g.later(40 * time.Second)
	g.step("prepare", "passed", 1, nil, "", &s, &f)
	w := g.later(time.Second)
	g.step("work", "running", 1, nil, "", &w, nil)
	g.step("work", "running", 1, ptr(0), "", &w, nil)
	g.step("work[0]/do", "running", 1, nil, "work@1[0]/do", &w, nil)
	g.later(10 * time.Second)
	g.sign("work[0]/do", gen.SignThought, "Reading the part before changing it.")
	g.later(10 * time.Second)
	g.sign("work[0]/do", gen.SignMessage, "I will change the part in two steps.")
	g.sign("work[0]/do", gen.SignCall, "Edit")
	g.later(time.Second)
	g.sign("work[0]/do", gen.SignResult, "")
	g.sign("work[0]/do", gen.SignFile, "part.txt")
	g.later(5 * time.Second)
}

// sentBack ends the first item, runs a second, and has the gate send the
// run back for a second pass.
func (g *genRun) sentBack() {
	d := g.later(2 * time.Minute)
	w := g.run.Step("work").Started
	g.step("work[0]/do", "passed", 1, nil, "work@1[0]/do", w, &d)
	g.step("work[0]/verify", "passed", 1, nil, "work@1[0]/verify", &d, &d)
	g.step("work", "passed", 1, ptr(0), "", w, &d)
	g.step("work", "running", 1, ptr(1), "", &d, nil)
	g.step("work[1]/do", "running", 1, nil, "work@1[1]/do", &d, nil)
	e := g.later(time.Minute)
	g.step("work[1]/do", "passed", 1, nil, "work@1[1]/do", &d, &e)
	g.step("work[1]/verify", "passed", 1, nil, "work@1[1]/verify", &e, &e)
	g.step("work", "passed", 1, ptr(1), "", &d, &e)
	g.step("work", "passed", 1, nil, "", w, &e)
	g.step("gate", "running", 1, nil, "", &e, nil)
	ff := g.later(5 * time.Second)
	g.apply(&events.Step{Event: "step", Step: "gate", Status: "failed", Loops: 1, Outcome: "rejected", Started: &e, Finished: &ff})
	again := g.later(time.Second)
	g.step("prepare", "running", 2, nil, "", &again, nil)
}

// elements counts what the view draws under its sentence of now: the
// rows of what asks a person, the picture, the agent's card or row.
func elements(gv *Gen) (asks int, picture, card, row bool) {
	return len(gv.Asks), gv.Picture != nil, gv.Agent != nil, gv.Row != nil
}

// With no report the view draws a sentence by rule and the live agent
// step's full card, and nothing else: no picture, no chip of the
// operator's.
func TestTheViewBeforeTheFirstReport(t *testing.T) {
	g := newGenRun(t)
	g.started()
	gv := g.view().Gen
	if asks, pic, card, row := elements(gv); asks != 0 || pic || !card || row {
		t.Fatalf("asks %d, picture %v, card %v, row %v", asks, pic, card, row)
	}
	if gv.Now.Op || partsText(gv.Now.Text) != "do: Does it." {
		t.Errorf("now by rule: %+v", gv.Now)
	}
	c := gv.Agent
	if partsText(c.Name) != "do" || c.Quote == nil || c.Quote.Text != "I will change the part in two steps." || c.Quote.Pinned ||
		c.Facts != "1 tool call · 1 file edited · 2 notes" || c.Said == nil || c.Touched == nil || c.Href != "simple?pin=work%401%5B0%5D%2Fdo" || c.Beat == nil || len(c.Beat.Ticks) != 3 {
		t.Errorf("the card %+v, quote %+v", c, c.Quote)
	}
	if slices.ContainsFunc(gv.Chips, func(c Chip) bool { return c.Key == "gen-why" || c.Key == "gen-said" }) {
		t.Errorf("chips before a report: %+v", gv.Chips)
	}
}

// A run of one short step draws now and one element.
func TestAShortRunDrawsNowAndOneElement(t *testing.T) {
	g := newGenRunOf(t, &events.Design{Event: "design", Looprail: "one", Steps: []events.DesignStep{{Step: "send", Kind: "shell", Description: "Sends the note."}}})
	s := g.at
	g.step("send", "running", 1, nil, "", &s, nil)
	g.later(3 * time.Second)
	g.report(`{"v": 3, "matters": "Whether the note goes out.", "now": "Sending the note", "focus": {"shape": "fact", "why": "One clock.", "ref": "send", "value": "{clock:send}", "label": "sending"}}`)
	gv := g.view().Gen
	if asks, pic, card, row := elements(gv); asks != 0 || !pic || card || row || gv.NotDrawn != 0 {
		t.Errorf("asks %d, picture %v, card %v, row %v, not drawn %d", asks, pic, card, row, gv.NotDrawn)
	}
	if f := gv.Picture.Fact; f == nil || len(f.Value) != 1 || f.Value[0].Clock == nil || !f.Value[0].Clock.Big || partsText(f.Label) != "sending" {
		t.Errorf("the fact %+v", gv.Picture.Fact)
	}
}

// With nothing that asks a person the view draws at most now, one
// picture and the agent card; a picture makes the card one row, and a
// fact on the live agent step holds that row inside it.
func TestTheBudget(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 3, "matters": "Whether both parts land.", "now": "The first part is being changed", "focus": {"shape": "flow", "why": "Three stages.",
		"places": [{"label": "Getting set", "refs": ["prepare"]}, {"label": "The parts", "refs": ["work"]}, {"label": "The check", "refs": ["gate"]}]}}`)
	gv := g.view().Gen
	if asks, pic, card, row := elements(gv); asks != 0 || !pic || card || !row {
		t.Fatalf("with a picture: asks %d, picture %v, card %v, row %v", asks, pic, card, row)
	}
	if fl := gv.Picture.Flow; len(fl) != 3 || fl[0].State != pDone || fl[1].State != pRun || fl[1].Clock == nil || fl[2].State != pTodo {
		t.Errorf("the flow %+v", fl)
	}
	if r := gv.Row; r.Word != "working" || r.Line != "I will change the part in two steps." || r.Tools != "1 call" {
		t.Errorf("the row %+v", r)
	}
	if !slices.ContainsFunc(gv.Chips, func(c Chip) bool { return c.Key == "gen-said" }) || !slices.ContainsFunc(gv.Chips, func(c Chip) bool { return c.Key == "gen-touched" }) {
		t.Errorf("what it said and touched are not chips under a picture: %+v", gv.Chips)
	}
	g.later(4 * time.Minute)
	g.report(`{"v": 3, "now": "The first part is being changed", "focus": {"shape": "fact", "why": "The agent is the run.", "ref": "work/do", "value": "{clock:work/do}", "label": "changing the first part"}}`)
	gv = g.view().Gen
	if asks, pic, card, row := elements(gv); asks != 0 || !pic || card || row || gv.Picture.Row == nil {
		t.Errorf("a fact on the agent step: asks %d, picture %v, card %v, row %v, inside %v", asks, pic, card, row, gv.Picture.Row)
	}
}

// An open request is always a row of what asks a person, with how long it
// waited, its question and options; the operator's note on it puts its
// crux in place of the question and marks its lean; the agent card is one
// row.
func TestARequestAsksYou(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "prepare", Ask: "Which way should the parts go? Left is shorter.", Choices: []string{"left", "right"}})
	g.later(20 * time.Second)
	gv := g.view().Gen
	if len(gv.Asks) != 1 || gv.Row == nil || gv.Agent != nil {
		t.Fatalf("asks %+v, row %v, card %v", gv.Asks, gv.Row, gv.Agent)
	}
	a := gv.Asks[0]
	if a.Kind != "request" || a.Head != "Needs you" || a.Op || partsText(a.Crux) != "Which way should the parts go?" || len(a.Options) != 2 || a.Waited == nil || a.Waited.Text != "20 s" || a.Ask == nil || a.Href != "simple?pin=prepare" {
		t.Errorf("the row %+v", a)
	}
	g.report(`{"v": 3, "now": "The parts wait on a way", "attention": [{"ref": "request:q1", "crux": "Short or safe?", "lean": "left", "sure": "some", "why": "The short way was enough last time."}]}`)
	a = g.view().Gen.Asks[0]
	if !a.Op || partsText(a.Crux) != "Short or safe?" || !a.Options[0].Lean || a.Options[0].Sure != "fairly sure" || a.Options[1].Lean || partsText(a.Why) == "" || a.Full == "" {
		t.Errorf("with a note: %+v", a)
	}
	page := g.page()
	for _, want := range []string{"Why the operator leans that way", "The full question", "the operator leans here", `class="btn primary lv-answer" data-path="prepare"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
}

// A live agent step quiet past its quiet_ok is a row of what asks a
// person, which a new record of it removes; quiet past its typical gap
// but within quiet_ok, only its pulse turns amber.
func TestAQuietAgentStepStalls(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.sign("work[0]/do", gen.SignCall, "Bash")
	g.report(`{"v": 3, "now": "The first part is being changed", "agent": {"ref": "work/do", "as": "the maker", "quiet_ok": "4m"}}`)
	g.later(2 * time.Minute)
	gv := g.view().Gen
	if len(gv.Asks) != 0 || gv.Agent == nil || gv.Agent.Class != "amber" || !strings.Contains(gv.Agent.Pulse.Tail, "inside one Bash call") {
		t.Fatalf("within quiet_ok: asks %+v, card %+v", gv.Asks, gv.Agent)
	}
	g.later(3 * time.Minute)
	gv = g.view().Gen
	if len(gv.Asks) != 1 || gv.Asks[0].Kind != "stall" || gv.Asks[0].QuietOK != "quiet_ok 4 min" || !strings.Contains(gv.Asks[0].Call, "inside one Bash call since") || gv.Asks[0].Hush == "" || gv.Row == nil {
		t.Fatalf("past quiet_ok: %+v", gv.Asks)
	}
	g.sign("work[0]/do", gen.SignResult, "")
	if gv := g.view().Gen; len(gv.Asks) != 0 || gv.Agent == nil || gv.Agent.Class != "" {
		t.Errorf("after a new record: %+v", gv.Asks)
	}
	// Past its call's result the agent thinks, and is not stuck, however
	// long it writes nothing.
	g.later(10 * time.Minute)
	if gv := g.view().Gen; len(gv.Asks) != 0 || gv.Agent == nil || gv.Agent.Class != "" {
		t.Errorf("thinking past its quiet_ok with no call open: asks %+v, card %+v", gv.Asks, gv.Agent)
	}
}

// A failed part is always a row of what asks a person, with its last
// lines, whatever the report says.
func TestAFailedPartAsksYou(t *testing.T) {
	g := newGenRun(t)
	s := g.at
	f := g.later(time.Minute)
	g.apply(&events.Step{Event: "step", Step: "prepare", Status: "failed", Loops: 1, Started: &s, Finished: &f, Error: "exit 2: no disk"})
	g.report(`{"v": 3, "now": "Getting set broke", "attention": [{"ref": "fault:prepare", "crux": "The disk is full"}]}`)
	gv := g.view().Gen
	if len(gv.Asks) != 1 || gv.Asks[0].Kind != "fault" || partsText(gv.Asks[0].Crux) != "The disk is full" || len(gv.Asks[0].Lines) == 0 {
		t.Errorf("asks %+v", gv.Asks)
	}
}

// The agent card shows the operator's words with their age, the parts the
// agent named, a pinned line of its own with the operator's reason and the
// newest under it, and what comes next.
func TestTheAgentCard(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 3, "now": "The first part is being changed", "agent": {"ref": "work/do", "as": "the maker", "doing": "Changing the first part.", "next": "Then {round:work/do} checks.",
		"plan": ["read", "change", "test"], "at": 1, "pin": {"seq": 1, "because": "Its plan for the part."}}}`)
	g.later(time.Minute)
	g.sign("work[0]/do", gen.SignThought, "Now the second step.")
	c := g.view().Gen.Agent
	if c == nil || partsText(c.Name) != "the maker" || !c.Op || partsText(c.Doing) != "Changing the first part." || c.DoingAge != "the operator wrote this 1 min ago · 1 agent note since" ||
		len(c.Parts) != 3 || c.Parts[1].Class != "cur" || partsText(c.Next) != "Then 1 checks." {
		t.Fatalf("the card %+v", c)
	}
	if q := c.Quote; !q.Pinned || q.Text != "Reading the part before changing it." || partsText(q.Because) != "Its plan for the part." || !strings.Contains(q.Newer, "Now the second step.") {
		t.Errorf("the quote %+v", q)
	}
}

// Each of the six shapes draws, at any depth of nested looprails, with
// live values.
func TestEachShapeDraws(t *testing.T) {
	run, w, now := nestedRun(t)
	draw := func(focus string) *Picture {
		t.Helper()
		g := &genRun{t: t, run: run, w: w, at: now, agents: map[string]*gen.Activity{}}
		res := g.report(`{"v": 3, "now": "Parts are written", "focus": ` + focus + `}`)
		if len(res.Drops) > 0 {
			t.Fatalf("%s: drops %q", focus, res.Drops)
		}
		return g.view().Gen.Picture
	}
	if p := draw(`{"shape": "fact", "why": "x", "ref": "edition/langs/parts", "value": "{count:edition/langs/parts}", "label": "parts done"}`); p == nil || p.Fact == nil || len(p.Fact.Value) != 3 ||
		p.Fact.Value[0].Text != "0" || !p.Fact.Value[1].Unit || p.Fact.Value[1].Text != "of" {
		t.Errorf("fact: %+v", p)
	}
	if p := draw(`{"shape": "flow", "why": "x", "places": [{"label": "Planning", "refs": ["plan"]}, {"label": "Writing", "refs": ["edition/langs/parts/write"]}, {"label": "Publishing", "refs": ["publish"]}]}`); p == nil ||
		len(p.Flow) != 3 || p.Flow[0].State != pDone || p.Flow[1].State != pAsk || p.Flow[2].State != pTodo {
		t.Errorf("flow: %+v", p)
	}
	if p := draw(`{"shape": "items", "why": "x", "of": "edition/langs/parts", "noun": "part", "each": [{"label": "Writing", "refs": ["edition/langs/parts/write"]}, {"label": "Set", "refs": ["edition/langs/parts/set"]}]}`); p == nil ||
		p.Items == nil || len(p.Items.Cards) != 4 || partsText(p.Caption) != "0 of 4 parts done · 4 in progress" || p.Items.Cards[0].Stops[0].Class != pRun || p.Items.Cards[0].Stops[1].Class != pTodo {
		t.Errorf("items: %+v", p)
	}
	if p := draw(`{"shape": "loop", "why": "x", "ref": "edition/langs/parts/check", "work": "edition/langs/parts/write", "judge": "edition/langs/parts/check", "noun": "draft"}`); p == nil ||
		len(p.Loop) != 1 || p.Loop[0].Class != "live" || !strings.Contains(p.Loop[0].Head, "draft 1:") {
		t.Errorf("loop: %+v", p)
	}
	if p := draw(`{"shape": "fork", "why": "x", "ref": "edition/langs/parts/check", "pass": "The part is set.", "fail": "It is written again."}`); p == nil || p.Fork == nil || p.Fork.Took != "" {
		t.Errorf("fork: %+v", p)
	}
	if p := draw(`{"shape": "scene", "why": "x", "frame": "edition/langs", "lanes": {"of": "edition/langs"}, "pieces": {"of": "edition/langs/parts", "noun": "part"},
		"places": [{"label": "Drafting", "refs": ["edition/langs/parts/write"]}, {"label": "Setting the pages", "refs": ["edition/langs/parts/set"]}]}`); p == nil || p.Scene == nil || len(p.Scene.Lanes) != 2 {
		t.Errorf("scene: %+v", p)
	}
	// Items of many tiles, with a legend.
	run, w, now = manyItems(t, 30)
	g := &genRun{t: t, run: run, w: w, at: now, agents: map[string]*gen.Activity{}}
	g.report(`{"v": 3, "now": "Items go through", "focus": {"shape": "items", "why": "x", "of": "each", "noun": "item", "each": [{"label": "Doing", "refs": ["each"]}, {"label": "Done", "refs": ["each"]}]}}`)
	if p := g.view().Gen.Picture; p.Items == nil || len(p.Items.Tiles) != 30 || len(p.Items.Legend) != 4 {
		t.Errorf("tiles: %+v", p.Items)
	}
}

// A gate that sent the run back draws a loop: the round it sent back,
// with its own words, and the live round.
func TestALoopDrawsItsRounds(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.sentBack()
	g.report(`{"v": 3, "now": "The check wants another pass", "focus": {"shape": "loop", "why": "x", "ref": "gate", "work": "prepare", "judge": "gate", "noun": "pass"}}`)
	p := g.view().Gen.Picture
	if len(p.Loop) != 2 || p.Loop[0].Class != "back" || p.Loop[0].Head != "pass 1: sent back" || p.Loop[1].Class != "live" || partsText(p.Caption) != "1 sent back so far" {
		t.Errorf("the loop %+v", p.Loop)
	}
	g.report(`{"v": 3, "now": "The check wants another pass", "focus": {"shape": "fork", "why": "x", "ref": "gate", "pass": "It wraps up.", "fail": "Another pass."}}`)
	if p := g.view().Gen.Picture; p.Fork == nil || p.Fork.Took != "fail" {
		t.Errorf("the fork %+v", p.Fork)
	}
}

// A picture whose steps all finished stays, drawn as done, and 30 s on
// the page draws a fact by rule on the longest-running live step in its
// place, and says so; once the run ended, a fact by rule on the run.
func TestAFinishedPictureAndTheEnd(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 3, "now": "Getting set", "focus": {"shape": "fact", "why": "x", "ref": "prepare", "value": "{clock:prepare}", "label": "getting set"}}`)
	g.later(10 * time.Second)
	if p := g.view().Gen.Picture; p.Note != "drawn as done" || p.State != pDone {
		t.Errorf("just done: %+v", p)
	}
	g.later(time.Minute)
	if p := g.view().Gen.Picture; !strings.Contains(p.Note, "the page shows the longest live step") || !p.Fact.By || partsText(p.Fact.Label) != "still running: do" {
		t.Errorf("after 30 s: %+v", p)
	}
	g.later(time.Minute)
	g.apply(&events.Done{Event: "done", Exit: 0, End: "passed"})
	v := Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen, Gen: true, Over: true, Exit: ptr(0), Agents: g.agents})
	gv := v.Gen
	if partsText(gv.Now.Text) != "Finished: everything that ran passed" || gv.Picture == nil || gv.Picture.Note != "the run, by rule" || gv.Agent != nil || gv.Row != nil || len(gv.Asks) != 0 {
		t.Errorf("the end: now %+v, picture %+v", gv.Now, gv.Picture)
	}
}

// A report of version 2 draws its title as now, its why, and its scene
// as a picture with the agent card as one row under it; one of version 1
// its title and why.
func TestOlderReportsStillDraw(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.raw(`{"v":2,"title":"Parts move one at a time","why":"Each needs a review.","scene":{"frame":"work","pieces":{"of":"work","noun":"part"},"places":[{"label":"Making the change","refs":["work/do"]}]},"posted":"2026-12-06T10:00:30Z"}`)
	gv := g.view().Gen
	if partsText(gv.Now.Text) != "Parts move one at a time" || partsText(gv.Now.Because) != "Each needs a review." || gv.Picture == nil || gv.Picture.Scene == nil || gv.Row == nil || gv.Agent != nil {
		t.Errorf("a v2 report: now %+v, picture %+v, row %v", gv.Now, gv.Picture, gv.Row)
	}
	if cs := cardsOf(gv.Picture.Scene); len(cs) != 1 {
		t.Errorf("the scene's cards %+v", cs)
	}
	g.raw(`{"v":1,"title":"Working","why":"Because.","lens":"flow"}`)
	if gv := g.view().Gen; partsText(gv.Now.Text) != "Working" || gv.Picture != nil {
		t.Errorf("a v1 report: %+v", gv.Now)
	}
}

// cardsOf are every card of a scene, row by row.
// onThePage checks that every live step of run is on its Gen view at at:
// a step that asks a person or failed is a row of what asks you, and each
// other running or waiting step is in the picture, is the agent's step,
// or is counted in the chip row. While the picture is the report's, that
// count is the one report.post answers the operator with as off_picture.
func onThePage(t *testing.T, name string, run *model.Run, w *Waits, at time.Time, agents map[string]*gen.Activity) {
	t.Helper()
	gv := Build(Input{Run: run, Now: at, Waits: w, View: ViewGen, Gen: true, Agents: agents}).Gen
	snap := progress.New(run, w.Waits, at, progress.Options{})
	agent := ""
	switch p := gv.Picture; {
	case gv.Agent != nil:
		agent = gv.Agent.Href
	case gv.Row != nil:
		agent = gv.Row.Href
	case p != nil && p.Row != nil:
		agent = p.Row.Href
	}
	counted := 0
	for _, l := range snap.Tree.Leaves {
		n := l.Node
		if !progress.Live(n.St) || n.D.Kind == spec.KindLooprail {
			continue
		}
		pin := pinOf(n.Loop)
		switch {
		case n.St == progress.Asking || n.St == progress.Failed:
			if !slices.ContainsFunc(gv.Asks, func(a AskRow) bool { return strings.HasPrefix(a.Href, pin) }) {
				t.Errorf("%s: %s, %s, is not in what asks you: %+v", name, n.Key, n.St, gv.Asks)
			}
		case gv.Picture != nil && gv.Picture.shows(n.Key), agent == pin:
		default:
			counted++
		}
	}
	if gv.NotDrawn != counted {
		t.Errorf("%s: the chip row counts %d not drawn, of %d", name, gv.NotDrawn, counted)
	}
	op := run.Operator
	if op == nil || op.Report == nil || gv.Picture == nil || gv.Picture.focus == nil {
		return
	}
	rep, err := gen.Parse(op.Report.Report)
	if err != nil {
		t.Fatal(err)
	}
	if off := rep.OffPicture(snap); len(off) != gv.NotDrawn {
		t.Errorf("%s: the page counts %d not drawn, report.post %d", name, gv.NotDrawn, len(off))
	}
}

// Every live step is on the page, at any depth, on a short run, a run
// with a long agent step, a nested for_each and a gate loop, with and
// without a report.
func TestEveryLiveStepIsOnThePage(t *testing.T) {
	g := newGenRun(t)
	g.started()
	onThePage(t, "a long agent step, no report", g.run, g.w, g.at, g.agents)
	g.report(`{"v": 3, "now": "Getting set", "focus": {"shape": "fact", "why": "x", "ref": "prepare", "value": "{clock:prepare}", "label": "getting set"}}`)
	onThePage(t, "a picture of a step done", g.run, g.w, g.at, g.agents)
	g.report(`{"v": 3, "now": "Parts move", "focus": {"shape": "items", "why": "x", "of": "work", "noun": "part", "each": [{"label": "making", "refs": ["work/do"]}, {"label": "checking", "refs": ["work/verify"]}]}}`)
	onThePage(t, "the items of the parts", g.run, g.w, g.at, g.agents)
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "prepare", Ask: "Which way?", Choices: []string{"left", "right"}})
	onThePage(t, "a request", g.run, g.w, g.at, g.agents)
	g.sentBack()
	g.report(`{"v": 3, "now": "Another pass", "focus": {"shape": "loop", "why": "x", "ref": "gate", "work": "prepare", "judge": "gate", "noun": "pass"}}`)
	onThePage(t, "a gate loop", g.run, g.w, g.at, g.agents)

	short := newGenRunOf(t, &events.Design{Event: "design", Looprail: "short", Steps: []events.DesignStep{{Step: "sort", Kind: "shell"}, {Step: "send", Kind: "shell", Needs: []string{"sort"}}}})
	s := short.at
	short.step("sort", "running", 1, nil, "", &s, nil)
	onThePage(t, "a short run", short.run, short.w, short.later(time.Second), nil)
	f := short.later(time.Second)
	short.apply(&events.Step{Event: "step", Step: "sort", Status: "failed", Loops: 1, Started: &s, Finished: &f, Error: "exit 1"})
	onThePage(t, "a failed step", short.run, short.w, short.at, nil)

	run, w, at := nestedRun(t)
	onThePage(t, "a nested for_each", run, w, at, nil)
	run.Apply(&events.Operator{Event: "operator", Kind: "report", Report: []byte(`{"v":3,"now":"Parts are written","focus":{"shape":"fact","why":"x","ref":"edition/langs[0]/parts[1]/write","value":"{clock:edition/langs[0]/parts[1]/write}","label":"writing"}}`)})
	onThePage(t, "a nested for_each, a fact on one part", run, w, at, nil)
	run.Apply(&events.Operator{Event: "operator", Kind: "report", Report: []byte(`{"v":3,"now":"Parts are written","agent":{"ref":"edition/langs[0]/parts[0]/write"}}`)})
	onThePage(t, "a nested for_each, an agent named", run, w, at, nil)
	run, w, at = manyItems(t, 31)
	onThePage(t, "many items", run, w, at, nil)
}

func cardsOf(sv *SceneView) []Card {
	var out []Card
	for _, l := range sv.Lanes {
		for _, c := range l.Cells {
			out = append(out, c.Cards...)
		}
	}
	return out
}

// The chip row draws a chip only when it holds something: why this view,
// the earlier sentences, the decisions, and an earlier picture more
// names; each opens with no script, and links to the Simple page.
func TestTheChips(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.report(`{"v": 3, "matters": "Whether both parts land.", "now": "The first part is being changed", "because": "It is the larger part.", "focus": {"shape": "items", "why": "Parts.", "of": "work", "noun": "part",
		"each": [{"label": "Making", "refs": ["work/do"]}, {"label": "Proving", "refs": ["work/verify"]}]}}`)
	g.later(5 * time.Minute)
	g.sign("work[0]/do", gen.SignThought, "Still on the first part.")
	g.decisions = []Decision{{ID: "q0", Step: "prepare", Ask: "Go ahead?", Answer: "yes", Asked: g.at.Add(-time.Minute), At: g.at.Add(-30 * time.Second)}}
	g.report(`{"v": 3, "now": "Still the first part", "focus": {"shape": "fact", "why": "x", "ref": "work/do", "value": "{clock:work/do}", "label": "changing"}, "more": ["items:work"]}`)
	gv := g.view().Gen
	var keys []string
	for _, c := range gv.Chips {
		keys = append(keys, c.Key)
	}
	if !slices.Equal(keys, []string{"gen-why", "gen-said", "gen-touched", "gen-more-0", "gen-earlier", "gen-decisions"}) {
		t.Fatalf("chips %q", keys)
	}
	why := gv.Chips[0].Panel.Rows
	if len(why) != 3 || why[0].Gutter != "matters" || partsText(why[0].Text) != "Whether both parts land." || why[1].Gutter != "picture" {
		t.Errorf("why this view %+v", why)
	}
	if p := gv.Chips[3].Panel.Picture; p == nil || p.Items == nil {
		t.Errorf("more: %+v", gv.Chips[3])
	}
	if e := gv.Chips[4].Panel.Rows; len(e) != 1 || partsText(e[0].Text) != "The first part is being changed" || e[0].Gutter != "5 min ago" {
		t.Errorf("earlier %+v", e)
	}
	if d := gv.Chips[5].Panel.Rows; len(d) != 1 || !strings.Contains(partsText(d[0].Text), "“yes” after 30 s") {
		t.Errorf("decisions %+v", d)
	}
	if gv.Now.Stamp == nil || gv.Now.Stamp.Answer != "yes" {
		t.Errorf("the answer's stamp %+v", gv.Now.Stamp)
	}
	page := g.page()
	if n := strings.Count(page, `<details class="gn-chip" data-keep="gen-`); n != 6 {
		t.Errorf("%d chips are details", n)
	}
	if strings.Contains(page, `<details class="gn-chip" data-keep="gen-why" open`) {
		t.Error("a chip is drawn open")
	}
}

// The view puts the run's own values in the operator's text: no token
// reaches the page as written, and no text of a report or of an agent
// reaches it as markup.
func TestTokensAreFilledAndNoTextIsMarkup(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.sign("work[0]/do", gen.SignMessage, "I found <script>alert(1)</script> in the part.")
	g.report(`{"v": 3, "matters": "<b>bold</b> parts", "now": "Part {count:work} done after {clock:work}", "agent": {"ref": "work/do", "as": "<i>maker</i>", "doing": "Making <img src=x>."}}`)
	page := g.page()
	if strings.Contains(page, "{count:") || strings.Contains(page, "{clock:") || !strings.Contains(page, `<span class="gn-ink">0 of 2</span>`) {
		t.Errorf("the tokens are not filled")
	}
	for _, bad := range []string{"<script>alert", "<b>bold", "<i>maker", "<img src=x>"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %q as markup", bad)
		}
	}
}

// Every row, picture, card and panel of the view links to the step on the
// Simple page.
func TestEveryPartLinksToSimple(t *testing.T) {
	g := newGenRun(t)
	g.started()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "work[0]/do", Ask: "Which way?", Choices: []string{"left", "right"}})
	g.report(`{"v": 3, "now": "Waiting", "focus": {"shape": "flow", "why": "x", "places": [{"label": "Getting set", "refs": ["prepare"]}, {"label": "The parts", "refs": ["work"]}]}}`)
	gv := g.view().Gen
	hrefs := []string{gv.Asks[0].Href, gv.Picture.Href, gv.Row.Href}
	for _, f := range gv.Picture.Flow {
		hrefs = append(hrefs, f.Href)
	}
	for _, c := range gv.Chips {
		hrefs = append(hrefs, c.Panel.Href)
	}
	for _, h := range hrefs {
		if !strings.HasPrefix(h, "simple") {
			t.Errorf("a link to %q", h)
		}
	}
	if gv.Row.Href != "simple?pin=work%401%5B0%5D%2Fdo" {
		t.Errorf("the row links to %q", gv.Row.Href)
	}
}

// The view uses only the page's theme tokens and the icons of its sprite:
// every colour of its CSS is a var() of a token the page defines, and
// every icon it names is in the sprite.
func TestTheViewUsesThePagesTokensAndIcons(t *testing.T) {
	css := string(pageCSS)
	i := strings.Index(css, "/* The Gen view")
	if i < 0 {
		t.Fatal("no Gen block in page.css")
	}
	block := css[i:]
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(`).FindString(block); m != "" {
		t.Errorf("the Gen CSS holds the colour %q", m)
	}
	defined := string(render.Tokens()+render.SimpleStyle()+render.HeaderStyle()) + css
	for _, m := range regexp.MustCompile(`var\(--([a-z0-9-]+)`).FindAllStringSubmatch(block, -1) {
		if !strings.Contains(defined, "--"+m[1]+":") && m[1] != "st" && m[1] != "k" {
			t.Errorf("the Gen CSS uses --%s, which the page does not define", m[1])
		}
	}
	sprite := string(render.Sprite())
	src, err := os.ReadFile("genpicture.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"gen.go", "genagent.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, b...)
	}
	for _, m := range regexp.MustCompile(`icon\("([a-z-]+)"`).FindAllStringSubmatch(string(src), -1) {
		if !strings.Contains(sprite, `id="icon-`+m[1]+`"`) {
			t.Errorf("the view names the icon %s, which the sprite has not", m[1])
		}
	}
}

func TestGenIsOfferedOnlyWithAnOperator(t *testing.T) {
	g := newGenRun(t)
	g.started()
	if s := g.view().Selector(); s.Gen != GenURL || s.Here != ViewGen {
		t.Errorf("on the Gen view the selector is %+v", s)
	}
	if s := Build(Input{Run: g.run, Now: g.at, Waits: g.w, Gen: true}).Selector(); s.Gen != GenURL || s.Here != "simple" {
		t.Errorf("on the Simple page the selector is %+v", s)
	}
	run, w := runOf(genDesign(), &events.Run{Event: "run", State: events.RunRunning})
	v := Build(Input{Run: run, Now: g.at, Waits: w, View: ViewGen, Gen: true})
	if v.Gen != nil || v.Selector().Gen != "" || v.Selector().Here != "simple" {
		t.Errorf("with no operator: gen %v, selector %+v", v.Gen, v.Selector())
	}
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), `data-to="gen"`) || strings.Contains(string(page), `data-part="gen"`) {
		t.Errorf("a run with no operator offers Gen")
	}
	// With the flag features.gen off, a run with an operator, even one that
	// recorded a report, offers no Gen, and the Gen view is the Simple page.
	g.report(`{"v":3,"now":"Working"}`)
	off := Build(Input{Run: g.run, Now: g.at, Waits: g.w, View: ViewGen})
	if off.Gen != nil || off.OffersGen || off.Selector().Gen != "" || off.Selector().Here != "simple" || off.Layers == nil {
		t.Errorf("with the flag off: gen %v, selector %+v", off.Gen, off.Selector())
	}
}

// nestedRun is an invented looprail with a for_each inside a for_each
// inside a nested looprail, its first phase ended: two languages of two
// parts each, every part writing, one of them asking.
func nestedRun(t *testing.T) (*model.Run, *Waits, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	design := &events.Design{Event: "design", Looprail: "handbook", Steps: []events.DesignStep{
		{Step: "plan", Kind: "agent"},
		{Step: "edition", Kind: "looprail", Needs: []string{"plan"}, Runs: &events.DesignRuns{Looprail: "edition"}},
		{Step: "edition/collect", Kind: "shell"},
		{Step: "edition/langs", Kind: "looprail", ForEach: "{{ inputs.langs }}", Needs: []string{"edition/collect"}, Runs: &events.DesignRuns{Looprail: "one-language"}},
		{Step: "edition/langs/parts", Kind: "looprail", ForEach: "{{ inputs.parts }}", Runs: &events.DesignRuns{Looprail: "one-part"}},
		{Step: "edition/langs/parts/write", Kind: "agent"},
		{Step: "edition/langs/parts/check", Kind: "agent-gate", Needs: []string{"edition/langs/parts/write"}, OnFail: "edition/langs/parts/write"},
		{Step: "edition/langs/parts/set", Kind: "shell", Needs: []string{"edition/langs/parts/check"}},
		{Step: "edition/langs/bind", Kind: "shell", Needs: []string{"edition/langs/parts"}},
		{Step: "publish", Kind: "shell", Needs: []string{"edition"}},
	}}
	st := func(key, loop, status string, item int) *events.Step {
		ev := &events.Step{Event: "step", Step: key, LoopPath: loop, Status: status, Loops: 1, Started: &at}
		if item >= 0 {
			ev.Item = ptr(item)
		}
		if status != "running" {
			ev.Finished = &at
		}
		return ev
	}
	evs := []any{&events.Run{Event: "run", State: events.RunRunning, Operator: true},
		st("plan", "", "passed", -1), st("edition", "", "running", -1),
		st("edition/collect", "edition@1/collect", "passed", -1), st("edition/langs", "edition@1/langs", "running", -1)}
	for l := range 2 {
		ls := strconv.Itoa(l)
		evs = append(evs, st("edition/langs", "edition@1/langs", "running", l), st("edition/langs["+ls+"]/parts", "edition@1/langs@1["+ls+"]/parts", "running", -1))
		for p := range 2 {
			ps := strconv.Itoa(p)
			evs = append(evs, st("edition/langs["+ls+"]/parts", "edition@1/langs@1["+ls+"]/parts", "running", p),
				st("edition/langs["+ls+"]/parts["+ps+"]/write", "edition@1/langs@1["+ls+"]/parts@1["+ps+"]/write", "running", -1))
		}
	}
	evs = append(evs, &events.Question{Event: "question", ID: "q1", Step: "edition/langs[1]/parts[0]/write", Ask: "Which term?"})
	run, w := runOf(design, evs...)
	return run, w, at.Add(time.Minute)
}

// manyItems is a run whose one step runs per item, n of them, with one
// failed and one asking among those that passed.
func manyItems(t *testing.T, n int) (*model.Run, *Waits, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	evs := []any{&events.Run{Event: "run", State: events.RunRunning, Operator: true},
		&events.Step{Event: "step", Step: "each", Status: "running", Loops: 1, Started: &at}}
	for i := range n {
		st := "passed"
		switch {
		case i == 5:
			st = "failed"
		case i == 7 || i >= n-20:
			st = "running"
		}
		var fin *time.Time
		if st != "running" {
			fin = &at
		}
		evs = append(evs, &events.Step{Event: "step", Step: "each", Status: st, Loops: 1, Item: ptr(i), Started: &at, Finished: fin})
	}
	evs = append(evs, &events.Question{Event: "question", ID: "q7", Step: "each", Item: ptr(7), Ask: "Keep it?"})
	run, w := runOf(&events.Design{Event: "design", Looprail: "many", Steps: []events.DesignStep{{Step: "each", Kind: "shell", ForEach: "{{ inputs.list }}"}}}, evs...)
	return run, w, at.Add(time.Minute)
}

// The Gen view of each shape, and of each recorded run that has an
// operator, draws in the light and the dark theme, at a phone's 380 px and
// at a desktop's 1280 px: the page is never wider than the window, and
// the view fits one screen on a desktop and two on a phone.
func TestTheGenViewAtAPhonesWidthInEachTheme(t *testing.T) {
	browsertest.Chromium(t)
	g := newGenRun(t)
	g.started()
	g.sentBack()
	g.apply(&events.Question{Event: "question", ID: "q1", Step: "prepare", Ask: "Which way?", Choices: []string{"left", "right"}})
	g.report(`{"v": 3, "matters": "Whether the parts hold.", "now": "Parts wait on one answer", "because": "The answer sets the way for every part.",
		"focus": {"shape": "loop", "why": "x", "ref": "gate", "work": "prepare", "judge": "gate", "noun": "pass"},
		"attention": [{"ref": "request:q1", "crux": "Short or safe?", "lean": "left", "sure": "some", "why": "Short was enough last time."}]}`)
	views := []View{g.view()}
	a := newGenRun(t)
	a.started()
	a.report(`{"v": 3, "matters": "Whether the part lands.", "now": "The first part is being changed", "agent": {"ref": "work/do", "as": "the maker", "doing": "Changing it.", "next": "Then the check.", "plan": ["read", "change", "test"], "at": 1, "pin": {"seq": 1, "because": "Its plan."}}}`)
	views = append(views, a.view())
	nested, nw, nnow := nestedRun(t)
	n := &genRun{t: t, run: nested, w: nw, at: nnow, agents: map[string]*gen.Activity{}}
	n.report(`{"v": 3, "now": "Parts are written", "focus": {"shape": "scene", "why": "x", "frame": "edition/langs", "lanes": {"of": "edition/langs"}, "pieces": {"of": "edition/langs/parts", "noun": "part"},
		"places": [{"label": "Drafting", "refs": ["edition/langs/parts/write"]}, {"label": "Setting the pages", "refs": ["edition/langs/parts/set"]}]}}`)
	views = append(views, n.view())
	many, mw, mnow := manyItems(t, 300)
	m := &genRun{t: t, run: many, w: mw, at: mnow, agents: map[string]*gen.Activity{}}
	m.report(`{"v": 3, "now": "Items go through", "focus": {"shape": "items", "why": "x", "of": "each", "noun": "item", "each": [{"label": "Doing", "refs": ["each"]}, {"label": "Done", "refs": ["each"]}]}}`)
	views = append(views, m.view())
	for _, name := range []string{"gen_ci_fix", "gen_file_issue"} {
		views = append(views, replayRun(t, name, atLine(1000)).view(Input{View: ViewGen, Gen: true}))
	}
	probe := `<script>window.EventSource = class { close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(function () {
  var fail = function (why) { if (!document.body.dataset.failure) document.body.dataset.failure = why; };
  var w = document.documentElement.clientWidth, h = window.innerHeight;
  ['.gen', '.gn-chips'].forEach(function (s) { if (!document.querySelector(s)) fail('no ' + s); });
  if (document.documentElement.scrollWidth > w) { var wide = Array.from(document.querySelectorAll('body *')).filter(function (e) { return e.getBoundingClientRect().right > w + 1; }).slice(0, 4).map(function (e) { return e.tagName + '.' + e.className + ' ' + Math.round(e.getBoundingClientRect().right); }); fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + w + ': ' + wide.join(', ')); }
  var gen = document.querySelector('.gen'), foot = document.querySelector('.gn-chips');
  if (gen && foot) { var tall = foot.getBoundingClientRect().bottom - gen.getBoundingClientRect().top, screens = w < 600 ? 2 : 1; if (tall > screens * h) fail('the view is ' + Math.round(tall) + 'px tall, over ' + screens + ' screens of ' + h); }
  if (!document.body.dataset.failure) document.body.dataset.test = 'passed';
}, 0); });</script>`
	for i, v := range views {
		b, err := Page(v)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "gen-"+strconv.Itoa(i)+".html")
		if err := os.WriteFile(file, []byte(strings.Replace(string(b), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, size := range []string{"1280,800", "380,800"} {
			for _, opts := range [][]browsertest.Option{nil, {browsertest.Dark}} {
				browsertest.Browse(t, 4*time.Second, size, "file://"+file, opts...)
			}
		}
	}
}
