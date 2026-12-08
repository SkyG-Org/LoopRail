package web2

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

var update = flag.Bool("update", false, "rewrite testdata/no_operator.html")

// withEvents is an edit that adds evs after line n.
func withEvents(n int, evs ...any) edit {
	return func(at int, v any) []any {
		if at == n {
			return append([]any{v}, evs...)
		}
		return []any{v}
	}
}

// withoutOperator is an edit that takes the operator out of a run.
func withoutOperator(_ int, v any) []any {
	if r, ok := v.(*events.Run); ok {
		cp := *r
		cp.Operator = false
		return []any{&cp}
	}
	return []any{v}
}

var styleOrScript = regexp.MustCompile(`(?s)<(style|script)>.*?</(?:style|script)>`)

// markup is a page with the content of its styles and scripts left out.
func markup(page []byte) string {
	return styleOrScript.ReplaceAllString(string(page), "<$1></$1>")
}

// partsOf are the parts of the replay's page, as the server sends them.
func partsOf(t *testing.T, r *replay) map[string]string {
	t.Helper()
	u, err := UpdateOf(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	return u.Parts
}

func status(headline string, eta *events.ETA, confidence string, worries ...string) *events.Operator {
	return &events.Operator{Event: "operator", Kind: "status", Headline: headline, ETA: eta, Confidence: confidence, Worries: worries}
}

func ringWidth(t *testing.T, r Ring) float64 {
	t.Helper()
	w, err := strconv.ParseFloat(r.Width, 64)
	if err != nil || !r.Known {
		t.Fatalf("the ring has no end arc: %+v", r)
	}
	return w
}

// The three scenarios, from copies of real runs with the operator's events
// added: the line is where each stops.
const (
	smoothAt = 400
	longAt   = 2000
)

// smooth is single_ticket mid-run, with the operator started and two
// updates, the second with a narrow estimate it is sure of.
func smooth(t *testing.T) *replay {
	t.Helper()
	return replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt-50, smoothEvents(t)...))
}

func smoothEvents(t *testing.T) []any {
	t.Helper()
	now := replayRun(t, "single_ticket", atLine(smoothAt)).now
	return []any{
		&events.Operator{Event: "operator", Kind: "started", Text: "the operator started"},
		status("Planning the change", nil, "medium"),
		status("The coder is on round 2", &events.ETA{From: now.Add(10 * time.Minute), To: now.Add(12 * time.Minute), Basis: "round 1 took 19 min"}, "high"),
	}
}

// later is smooth once a third update came and the operator works on a
// question a person put to it.
func later(t *testing.T) *replay {
	t.Helper()
	return replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt-50, append(smoothEvents(t),
		status("Review is next", nil, "medium"),
		&events.OperatorWork{Event: "operator_work", Running: []events.Turn{{ID: "t3", Kind: "answer", Ask: "How long left?"}}})...))
}

// long is wave_tickets on a long step, with an update whose estimate is
// wide, that the operator is not sure of and that worries it twice.
func long(t *testing.T) *replay {
	t.Helper()
	now := replayRun(t, "wave_tickets", atLine(longAt)).now
	return replayEdited(t, "wave_tickets", atLine(longAt), withEvents(longAt-10,
		status("The tickets take long", &events.ETA{From: now.Add(5 * time.Minute), To: now.Add(90 * time.Minute), Basis: "one ticket of five passed"}, "low",
			"The review gate sent ticket 2 back twice", "The `e2e` suite is slow")))
}

// failing is single_ticket stopped at a failed step that the operator
// investigated, with a command it asks a person to run, and then more.
func failing(t *testing.T, more ...any) *replay {
	t.Helper()
	base := replayRun(t, "single_ticket", atLine(smoothAt))
	started := base.now.Add(-time.Minute)
	const step, path = "code[0]/implement[0]/code", "code@1[0]/implement@1[0]/code"
	return replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt, append([]any{
		&events.Step{Event: "step", Step: step, LoopPath: path, Status: "failed", Loops: 2, Started: &started, Error: "exit 1"},
		&events.Operator{Event: "operator", Kind: "investigation", Step: step, Text: "The fixture testdata/login.json was never copied", Verdict: "answer"},
		&events.Operator{Event: "operator", Kind: "proposal", Step: step, Text: "A fix step that copies the fixture"},
		&events.Question{Event: "question", ID: "qf", Step: step, Ask: "Step code failed.", Choices: []string{"retry", "skip", "stop", "fix"},
			Failure: &events.Failure{Error: "exit 1", Operator: &events.OperatorResponse{Verdict: "answer", WhatHappened: "The **fixture** was missing.",
				LikelyCause: "A stale cache", Confidence: "high", Recommended: &events.Recommendation{Choice: "fix", Text: "copy it first"},
				Fix: &events.FixProposal{Number: 1, Kind: "shell", Description: "Copy the fixture", Commands: []string{"cp a b", "make test"}}}}},
		&events.Question{Event: "question", ID: "qc", Ask: "Run make test to see the failure?", Choices: []string{"run", "run_edited", "decline"},
			About: events.AboutOperatorCommand, Command: &events.CommandAsk{Run: "make test", Cwd: "/w/proj", Why: "to see the failure"}}},
		more...)...))
}

// A question the sheet shows goes once it closes, though a person answers
// in the sheet: what they typed in another that is still open stays, and
// the one they type in goes as well once it closes.
func TestTheSheetDropsAClosedQuestion(t *testing.T) {
	browsertest.Chromium(t)
	page, err := Page(failing(t).view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	var updates []Update
	for _, closed := range [][]string{{"qf"}, {"qf", "qc"}} {
		var more []any
		for _, id := range closed {
			more = append(more, &events.Closed{Event: "closed", ID: id})
		}
		u, err := UpdateOf(failing(t, more...).view(Input{}))
		if err != nil {
			t.Fatal(err)
		}
		updates = append(updates, u)
	}
	check, err := json.Marshal(updates)
	if err != nil {
		t.Fatal(err)
	}
	script := `<script>
window.EventSource = class { constructor() { window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  try {
    var sheet = document.querySelector('dialog[data-op-sheet]');
    document.querySelector('[data-op-open]').click();
    await wait(50);
    var cmd = function () { return sheet.querySelector('form[data-reply-form][data-id="qc"]'); };
    var box = cmd().elements.namedItem('text');
    box.focus();
    box.value = 'make test -v';
    box.dispatchEvent(new Event('input', { bubbles: true }));
    window.stream.onmessage({ data: JSON.stringify(window.check[0]) });
    await wait(50);
    if (sheet.querySelector('form[data-id="qf"]')) return fail('the closed failure stays in the sheet');
    if (!cmd() || cmd().elements.namedItem('text').value !== 'make test -v' || cmd().dataset.dirty === undefined) return fail('the open command lost what was typed');
    if (document.activeElement !== cmd().elements.namedItem('text')) return fail('the focus went to ' + (document.activeElement && document.activeElement.outerHTML.slice(0, 120)));
    window.stream.onmessage({ data: JSON.stringify(window.check[1]) });
    await wait(50);
    if (cmd()) return fail('the closed command stays in the sheet while it is typed in');
    document.body.dataset.test = 'passed';
  } catch (e) { fail(String(e)); }
}, 0); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	html := strings.Replace(string(page), "<head>", "<head><script>window.check = "+string(check)+";</script>"+script, 1)
	if err := os.WriteFile(file, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 3*time.Second, "1200,900", "file://"+file)
}

// A run with no operator draws the page as before the operator had a
// place on it: its markup is the golden copy's.
func TestARunWithNoOperatorDrawsThePageAsBefore(t *testing.T) {
	r := replayEdited(t, "single_ticket", atLine(smoothAt), withoutOperator)
	if r.run.Operator != nil {
		t.Fatal("the run has an operator")
	}
	v := r.view(Input{Controls: true})
	if v.Operator != nil {
		t.Fatalf("a run with no operator shows one: %+v", v.Operator)
	}
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	got := markup(page)
	golden := filepath.Join("testdata", "no_operator.html")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the page of a run with no operator changed:\n%s", firstDiff(string(want), got))
	}
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	if u.Parts["op"] != "" || u.Parts["sheet"] != "" {
		t.Errorf("an update of a run with no operator draws it: %q %q", u.Parts["op"], u.Parts["sheet"])
	}
}

// Running smoothly: the control watches, with the latest headline and a
// narrow end arc; the sheet holds Now, with both updates, and Time left,
// and nothing needs a person or worries the operator. The update shows in
// the sheet, not in the Now strip.
func TestTheOperatorWhileTheRunGoesSmoothly(t *testing.T) {
	r := smooth(t)
	p := r.view(Input{}).Operator
	if p == nil || p.Word != "Watching" || p.Line != "The coder is on round 2" || p.Left != "about 10 to 12 min more" || len(strings.Fields(p.Updates)) != 2 {
		t.Fatalf("presence %+v", p)
	}
	if w := ringWidth(t, p.Ring); w > 10 {
		t.Errorf("the end arc of a narrow estimate is %v%% of the ring", w)
	}
	s := p.Sheet
	if s.Status == nil || len(s.Status.Earlier) != 1 || s.Time == nil || s.Time.Confidence != "high" || len(s.Needs) != 0 || len(s.Worries) != 0 || s.Ask == nil {
		t.Fatalf("sheet %+v", s)
	}
	parts := partsOf(t, r)
	for _, want := range []string{`class="opctl op-watching" data-op-open data-updates="` + p.Updates + `"`, `<span class="opline">The coder is on round 2</span>`, `stroke-dasharray=`} {
		if !strings.Contains(parts["op"], want) {
			t.Errorf("the control holds no %s:\n%s", want, parts["op"])
		}
	}
	for _, want := range []string{`id="sh-now-h"`, `id="sh-time-h"`, `id="sh-ask-h"`, "Planning the change"} {
		if !strings.Contains(parts["sheet"], want) {
			t.Errorf("the sheet holds no %s:\n%s", want, parts["sheet"])
		}
	}
	for _, not := range []string{`id="sh-needs-h"`, `id="sh-worries-h"`, `class="shstopped"`} {
		if strings.Contains(parts["sheet"], not) {
			t.Errorf("the sheet holds %s:\n%s", not, parts["sheet"])
		}
	}
	if strings.Contains(parts["now"], "The coder is on round 2") || strings.Contains(parts["now"], "opby") {
		t.Errorf("the Now strip shows the update the control shows:\n%s", parts["now"])
	}
}

// The control marks each update by what it says, not by how many a server
// saw come: a server that follows the run anew, as status --web or a
// resume does, marks the updates it keeps as the first did, so a browser
// counts what is new to it across both; a later update adds its mark after
// them, and an operator with no update marks none.
func TestTheUpdatesKeepTheirMarksAcrossServers(t *testing.T) {
	first := smooth(t)
	marks := first.view(Input{}).Operator.Updates
	// A Waits that saw the run come line by line, and one that found it
	// whole, as a server that starts on a run already going does.
	fresh := smooth(t)
	fresh.waits = NewWaits(fresh.now)
	fresh.waits.Observe(fresh.run, fresh.now)
	if again := fresh.view(Input{}).Operator.Updates; again != marks || len(strings.Fields(marks)) != 2 {
		t.Errorf("a new server marks the updates %q, not %q", again, marks)
	}
	if got := later(t).view(Input{}).Operator.Updates; !strings.HasPrefix(got, marks+" ") || len(strings.Fields(got)) != 3 {
		t.Errorf("a later update marks them %q, after %q", got, marks)
	}
	if got := replayRun(t, "single_ticket", atLine(smoothAt)).view(Input{}).Operator.Updates; got != "" {
		t.Errorf("no update is marked %q", got)
	}
}

// A long step with an estimate: the end arc is wide, the sheet's Time left
// shows the operator's range beside the page's own estimate, and its
// Worries list both.
func TestTheOperatorOnALongStep(t *testing.T) {
	r := long(t)
	p := r.view(Input{}).Operator
	if p == nil {
		t.Fatal("no presence")
	}
	if w := ringWidth(t, p.Ring); w < 40 {
		t.Errorf("the end arc of a wide estimate is %v%% of the ring", w)
	}
	tm := p.Sheet.Time
	if tm == nil || tm.Operator != "about 5 to 90 min more" || tm.Confidence != "low" || tm.Basis != "one ticket of five passed" || tm.Page != "unknown" || tm.Why == "" {
		t.Fatalf("time %+v", tm)
	}
	sheet := partsOf(t, r)["sheet"]
	for _, want := range []string{
		`<p class="shv">about 5 to 90 min more <span class="conf op">low confidence</span></p><p class="shb">Based on: one ticket of five passed</p>`,
		`<p class="shk">The page counted</p><p class="shv">unknown</p><p class="shb">` + tm.Why,
		`<li>The review gate sent ticket 2 back twice</li><li>The <code>e2e</code> suite is slow</li>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet holds no %s:\n%s", want, sheet)
		}
	}
}

// A failure the operator investigated: the control needs a person, and the
// sheet holds the failure's card, with the operator's response, and the
// command it asks to run, as the Ask area draws them.
func TestTheOperatorOnAFailure(t *testing.T) {
	r := failing(t)
	v := r.view(Input{})
	p := v.Operator
	if p == nil || p.Word != "Needs you" || p.Class != "op-needs" || len(p.Sheet.Needs) != 2 {
		t.Fatalf("presence %+v", p)
	}
	fail, cmd := p.Sheet.Needs[0], p.Sheet.Needs[1]
	if fail.ID != "qf" || !fail.Fail || len(fail.Buttons) != 4 || strings.Join(fail.OpLines, "|") != "The fixture testdata/login.json was never copied|A fix step that copies the fixture" {
		t.Errorf("the failure's card %+v", fail)
	}
	if cmd.ID != "qc" || cmd.Shape != shapeCommand || cmd.TextValue != "make test" || cmd.Cwd != "/w/proj" {
		t.Errorf("the command's card %+v", cmd)
	}
	parts := partsOf(t, r)
	sheet, ask := parts["sheet"], parts["ask"]
	card := regexp.MustCompile(`(?s)<form class="qc[^"]*" data-reply-form data-id="qf".*?</form>`).FindString(ask)
	if card == "" || !strings.Contains(sheet, card) {
		t.Errorf("the sheet does not hold the Ask area's card of the failure:\n%s\n---\n%s", card, sheet)
	}
	for _, want := range []string{
		`<span class="opby">Operator</span> investigated · high confidence</p><div class="md"><p>The <strong>fixture</strong> was missing.</p>`,
		`It recommends <b>fix</b>: copy it first`, "<pre class=\"opfix\">cp a b\nmake test\n</pre>",
		`<span class="opby">Operator</span> The fixture testdata/login.json was never copied`,
		`data-reply-form data-id="qc" data-shape="command"`, `<p class="qcons">Runs in <span class="opcwd">/w/proj</span></p>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet holds no %s:\n%s", want, sheet)
		}
	}
	if strings.Index(sheet, `id="sh-needs-h"`) > strings.Index(sheet, `id="sh-ask-h"`) {
		t.Error("Needs you is not the sheet's first part")
	}
}

// The sheet draws the operator's update as its own, its Markdown rendered
// and its HTML escaped, with the earlier ones newest first, each at the
// time the page saw it come; an update with no estimate says unknown.
func TestTheSheetDrawsTheOperatorsUpdates(t *testing.T) {
	now := replayRun(t, "single_ticket", atLine(smoothAt)).now
	first := status("Planning the change", nil, "low")
	second := &events.Operator{Event: "operator", Kind: "status", Headline: "**Tests** pass, review <b>next</b>",
		Detail: "The coder finished round 2.\n\nThe gate sent it back once.", Worries: []string{"The `lint` gate is slow", "Flaky <i>e2e</i>"},
		ETA: &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "the *last* two rounds"}, Confidence: "medium"}
	r := replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(100, first, second))
	seen, _ := r.waits.UpdateAt(1)
	at := seen.Local().Format("15:04")
	sheet := partsOf(t, r)["sheet"]
	for _, want := range []string{
		`<h3 id="sh-now-h"><span class="opby">Operator</span> Now</h3>`,
		`<b><strong>Tests</strong> pass, review &lt;b&gt;next&lt;/b&gt;</b>`,
		`<div class="opdetail md"><p>The coder finished round 2.</p>`,
		`<li>The <code>lint</code> gate is slow</li><li>Flaky &lt;i&gt;e2e&lt;/i&gt;</li>`,
		`<p class="shv">about 12 to 20 min more <span class="conf op">medium confidence</span></p><p class="shb">Based on: the last two rounds</p>`,
		`<h4 class="opsub">Earlier updates · 1</h4><ol class="opearlier"><li><p class="ophead"><time class="opat">` + at + `</time> Planning the change</p>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet holds no %s:\n%s", want, sheet)
		}
	}

	r = replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(100, first, second, status("Waiting on the gate", nil, "low")))
	p := r.view(Input{}).Operator
	if p.Left != "unknown" || p.Ring.Known || p.Sheet.Time.Operator != "unknown" || len(p.Sheet.Status.Earlier) != 2 || p.Sheet.Status.Earlier[0].Headline != second.Headline {
		t.Errorf("an update with no estimate, or the earlier ones newest first: %+v %+v", p, p.Sheet.Status)
	}

	ended := replayEdited(t, "single_ticket", nil, withEvents(100, first, second)).view(Input{}).Operator
	if ended.Word != "Done" || ended.Left != "" || ended.Sheet.Time != nil || ended.Sheet.Status == nil {
		t.Errorf("a run that ended: %+v", ended)
	}
}

// Before its first update the control shows the operator's note, and
// before either that it watches the run; an operator that works on a
// question is looking into it, and the sheet offers to stop that turn;
// an operator that failed has stopped, keeps its updates and is asked
// nothing.
func TestTheOperatorsWords(t *testing.T) {
	plainRun := replayRun(t, "single_ticket", atLine(smoothAt)).view(Input{}).Operator
	if plainRun == nil || plainRun.Word != "Watching" || plainRun.Line != "Watching the run" || plainRun.Left != "unknown" || plainRun.Ring.Known {
		t.Errorf("no update: %+v", plainRun)
	}
	noted := replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(100, &events.Operator{Event: "operator", Kind: "note", Text: "The run *looks* fine"})).view(Input{}).Operator
	if noted.Line != "The run looks fine" || noted.Sheet.Note == "" {
		t.Errorf("a note: %+v", noted)
	}

	busy := replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt, &events.OperatorWork{Event: "operator_work",
		Running: []events.Turn{{ID: "t3", Kind: "answer", Ask: "How long left?"}, {ID: "t4", Kind: "note"}}}))
	p := busy.view(Input{}).Operator
	if p.Word != "Looking into it" || len(p.Sheet.Ask.Working) != 1 || p.Sheet.Ask.Working[0].ID != "t3" {
		t.Errorf("a turn running: %+v", p)
	}
	if sheet := partsOf(t, busy)["sheet"]; !strings.Contains(sheet, `The operator is answering “How long left?”</span> <button type="button" class="kill" data-op-stop="t3">Stop</button>`) {
		t.Errorf("the sheet offers no Stop:\n%s", sheet)
	}

	failed := replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt-50, status("Planning the change", nil, "low"),
		&events.Operator{Event: "operator", Kind: "failed", Text: "the harness quit"}))
	p = failed.view(Input{}).Operator
	if p.Word != "Operator stopped" || p.Line != "the harness quit" || p.Sheet.Ask != nil || p.Sheet.Status == nil || p.Sheet.Stopped != "the harness quit" {
		t.Errorf("a failed operator: %+v", p)
	}
	if sheet := partsOf(t, failed)["sheet"]; strings.Contains(sheet, "data-op-ask") || !strings.Contains(sheet, "Planning the change") {
		t.Errorf("the sheet of a failed operator:\n%s", sheet)
	}
}

// opCheck is what the sheet's test script does, as check() in it says.
type opCheck struct {
	Run string `json:"run"`
	// Later is the change the view stream sends once the operator works on
	// the question and a third update came, as later draws it.
	Later *Update `json:"later,omitempty"`
}

// The control and the sheet in a browser, at a phone's width and on a
// desktop, in the light and the dark: the control is a button that says
// how many updates are new, and opens the sheet as a modal dialog named
// by its heading, with each part named by its own; nothing is wider than
// the screen, and at a phone's width the sheet sits at the bottom. Its
// chips and its box ask the operator, and its answer shows as the
// operator's. The turn's Stop and a new update come into the open sheet
// while the focus stays on the chip, which keeps it, with what the box
// holds; the badge counts none of what the sheet shows. Stop stops the
// turn, and the failure's and the command's cards answer through the
// page's answer path. Close gives the focus back to the control, whose
// badge is gone, and under reduced motion nothing moves.
func TestTheBriefingSheet(t *testing.T) {
	browsertest.Chromium(t)
	smoothPage, err := Page(smooth(t).view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	laterUpdate, err := UpdateOf(later(t).view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	busy := replayEdited(t, "single_ticket", atLine(smoothAt), withEvents(smoothAt, &events.OperatorWork{Event: "operator_work",
		Running: []events.Turn{{ID: "t3", Kind: "answer", Ask: "How long left?"}}}))
	busyPage, err := Page(busy.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	failPage, err := Page(failing(t).view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	const script = `<script>
window.posts = [];
window.EventSource = class { constructor() { window.stream = this; } close() {} };
window.fetch = function (url, init) {
  var body = JSON.parse(init.body);
  window.posts.push(body);
  var reply = body.operator === 'ask' ? { answer: 'About 10 min: the coder is on round 2.' } : { ok: true };
  return Promise.resolve({ json: function () { return Promise.resolve(reply); } });
};
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
function last() { return JSON.stringify(window.posts[window.posts.length - 1]); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  try {
    var run = window.check.run;
    var ctl = document.querySelector('[data-op-open]'), sheet = document.querySelector('dialog[data-op-sheet]');
    if (!(ctl instanceof HTMLButtonElement) || ctl.type !== 'button' || ctl.tabIndex < 0) return fail('the control is no button a key reaches');
    if (ctl.getAttribute('aria-haspopup') !== 'dialog') return fail('the control does not say it opens a dialog');
    var badge = ctl.querySelector('[data-op-new]');
    if (run === 'smooth' && (badge.hidden || badge.textContent !== '1 new')) return fail('the badge says ' + badge.textContent);
    if (document.documentElement.scrollWidth > innerWidth) return fail('the page is ' + document.documentElement.scrollWidth + 'px wide');
    ctl.focus();
    ctl.click();
    await wait(50);
    if (!sheet.open || !sheet.matches(':modal')) return fail('the sheet is not open as a modal');
    if (!sheet.contains(document.activeElement)) return fail('the focus is not in the sheet');
    var name = document.getElementById(sheet.getAttribute('aria-labelledby'));
    if (!name || name.textContent !== 'The operator') return fail('the sheet is named ' + (name && name.textContent));
    var secs = sheet.querySelectorAll('section');
    for (var i = 0; i < secs.length; i++) {
      var h = document.getElementById(secs[i].getAttribute('aria-labelledby'));
      if (!h || !/^H[34]$/.test(h.tagName) || !h.textContent) return fail('a part of the sheet has no heading');
    }
    if (!badge.hidden) return fail('the badge stays once the sheet opened');
    sheet.getAnimations().forEach(function (a) { a.finish(); });
    var box = sheet.getBoundingClientRect();
    if (box.right > innerWidth + 1 || sheet.scrollWidth > sheet.clientWidth + 1) return fail('the sheet is wider than the screen');
    if (innerWidth < 600 && Math.abs(box.bottom - innerHeight) > 1) return fail('the sheet ends at ' + box.bottom + ' of ' + innerHeight);
    var moving = getComputedStyle(sheet).animationName !== 'none';
    if (matchMedia('(prefers-reduced-motion: reduce)').matches === moving) return fail('the sheet moves: ' + getComputedStyle(sheet).animationName);
    var fg = getComputedStyle(sheet).color, bg = getComputedStyle(sheet).backgroundColor;
    if (fg === bg) return fail('the sheet draws its text in its background');
    if (run === 'smooth') {
      var form = sheet.querySelector('form[data-op-ask]');
      var chip = form.querySelector('button[value="How long left?"]');
      chip.focus();
      form.requestSubmit(chip);
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'operator', operator: 'ask', question: 'How long left?' })) return fail('the chip posted ' + last());
      var answer = sheet.querySelector('[data-op-answer]');
      if (!answer.textContent.includes('You asked: How long left?') || answer.querySelector('.opa .opby').textContent !== 'Operator' || !answer.textContent.includes('About 10 min')) return fail('the answer shows ' + answer.textContent);
      var box = form.elements.namedItem('question');
      box.value = 'Why is th';
      box.dispatchEvent(new Event('input', { bubbles: true }));
      chip.focus();
      window.stream.onmessage({ data: JSON.stringify(window.check.later) });
      await wait(50);
      if (!sheet.querySelector('[data-op-stop="t3"]')) return fail('the turn shows no Stop while the focus is on the Ask form');
      if (!sheet.textContent.includes('Review is next')) return fail('the sheet holds no new update');
      form = sheet.querySelector('form[data-op-ask]');
      if (document.activeElement !== form.querySelector('button[value="How long left?"]')) return fail('the focus moved to ' + (document.activeElement && document.activeElement.outerHTML));
      if (form.elements.namedItem('question').value !== 'Why is th') return fail('the box lost what was typed');
      ctl = document.querySelector('[data-op-open]');
      badge = ctl.querySelector('[data-op-new]');
      if (!badge.hidden) return fail('the badge counts an update the open sheet shows: ' + badge.textContent);
      var marks = ctl.dataset.updates.split(' ');
      if (marks.length !== 3 || localStorage.getItem('looprail-operator-seen:' + ctl.dataset.run) !== marks[2]) return fail('the browser keeps ' + localStorage.getItem('looprail-operator-seen:' + ctl.dataset.run) + ' of ' + marks);
      sheet.querySelector('[data-op-stop]').click();
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'operator', operator: 'stop', id: 't3' })) return fail('Stop posted ' + last());
      form.elements.namedItem('question').value = 'Why is the gate slow?';
      form.requestSubmit(form.querySelector('button.primary'));
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'operator', operator: 'ask', question: 'Why is the gate slow?' })) return fail('the box posted ' + last());
    }
    if (run === 'busy') {
      sheet.querySelector('[data-op-stop]').click();
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'operator', operator: 'stop', id: 't3' })) return fail('Stop posted ' + last());
    }
    if (run === 'failing') {
      if (ctl.querySelector('.opword').textContent !== 'Needs you') return fail('the control says ' + ctl.textContent);
      var cards = sheet.querySelectorAll('form[data-reply-form]');
      if (cards.length !== 2) return fail(cards.length + ' cards in the sheet');
      cards[0].requestSubmit(cards[0].querySelector('button[value="retry"]'));
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'answer', id: 'qf', action: 'retry' })) return fail('the failure posted ' + last());
      cards[1].elements.namedItem('text').value = 'make test -v';
      cards[1].requestSubmit(cards[1].querySelector('button[value="run_edited"]'));
      await wait(50);
      if (last() !== JSON.stringify({ reply: 'answer', id: 'qc', action: 'run_edited', text: 'make test -v' })) return fail('the command posted ' + last());
    }
    sheet.querySelector('[data-op-close]').click();
    await wait(50);
    if (sheet.open) return fail('Close did not close the sheet');
    if (document.activeElement !== document.querySelector('[data-op-open]')) return fail('the focus went to ' + (document.activeElement && document.activeElement.outerHTML.slice(0, 120)) + ', not back to the control');
    document.body.dataset.test = 'passed';
  } catch (e) { fail(String(e)); }
}, 0); });</script>`
	for _, c := range []struct {
		run  string
		page []byte
	}{{"smooth", smoothPage}, {"busy", busyPage}, {"failing", failPage}} {
		check, err := json.Marshal(opCheck{Run: c.run, Later: &laterUpdate})
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "page.html")
		html := strings.Replace(string(c.page), "<head>", "<head><script>window.check = "+string(check)+";</script>"+script, 1)
		if err := os.WriteFile(file, []byte(html), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, look := range []struct {
			size string
			opts []browsertest.Option
		}{{"390,844", nil}, {"390,844", []browsertest.Option{browsertest.Dark, browsertest.ReducedMotion}}, {"1200,900", []browsertest.Option{browsertest.Dark}}} {
			t.Run(c.run+" "+look.size, func(t *testing.T) {
				t.Parallel()
				browsertest.Browse(t, 3*time.Second, look.size, "file://"+file, look.opts...)
			})
		}
	}
}
