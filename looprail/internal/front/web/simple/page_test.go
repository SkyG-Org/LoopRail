package simple

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestMain(m *testing.M) { os.Exit(browsertest.Run(m)) }

// pageCheck is what the test script does on a page: an update the view
// stream sends, which it checks the page swaps in.
type pageCheck struct {
	Update any `json:"update,omitempty"`
}

// checkScript runs before the page's own: it stands in for the server's
// view stream, then does what window.check says.
const checkScript = `
window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; this.url = u; } close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var c = window.check, fail = function (why) { document.body.dataset.failure = why; };
  try {
    window.stream.onmessage({ data: JSON.stringify(c.update) });
    if (document.title !== c.update.title) return fail('title ' + document.title);
    if (!document.querySelector('[data-part="now"]').textContent.includes('swapped in')) return fail('the part was not swapped in');
    document.body.dataset.test = 'passed';
  } catch (e) { fail(String(e)); }
}, 0); });
`

// viewOf is the page of a run that went through evs, with the stop pin
// pinned.
func viewOf(t *testing.T, pin string, evs ...any) View {
	t.Helper()
	run := model.New()
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Controls: true})
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{
		{Step: "build", Kind: "shell", Description: "Builds it."},
		{Step: "ask", Kind: "agent", Description: "Asks a person.", Needs: []string{"build"}},
	}})
	for _, ev := range evs {
		run.Apply(ev)
	}
	return Build(Input{Run: run, Now: time.Now(), Pin: pin})
}

// An update of the view stream swaps the parts it holds in.
func TestAnUpdateSwapsThePartsIn(t *testing.T) {
	browsertest.Chromium(t)
	started := time.Now()
	running := &events.Step{Event: "step", Step: "ask", Status: "running", Loops: 1, Started: &started}
	page, err := Page(viewOf(t, "", running))
	if err != nil {
		t.Fatal(err)
	}
	check, err := json.Marshal(pageCheck{Update: map[string]any{"parts": map[string]string{"now": "<p>swapped in</p>"}, "title": "Needs you · demo", "icon": "", "end": "", "needs": 1}})
	if err != nil {
		t.Fatal(err)
	}
	html := strings.Replace(string(page), "<head>", "<head><script>window.check = "+string(check)+";"+checkScript+"</script>", 1)
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 2*time.Second, "1000,900", "file://"+file)
}

// The page answers the run through the Expert page's scripts, which it
// carries and which read the run's events, as testdata/simple-modals.js
// checks with render's stand-in for the server: the request and failure
// modals, a sign-in to agent harnesses, the Steps panel's row, Stop, the
// value viewer over an open modal, the +N chip's modal of every input and
// the Outputs modal.
func TestTheExpertModalsAnswerTheRunOnThePage(t *testing.T) {
	browsertest.Chromium(t)
	started := time.Now()
	evs := []any{
		&events.Run{Event: "run", State: events.RunRunning, Controls: true, Inputs: map[string]map[string]any{"": {
			"slug": "fix-login", "api_token": "hunter2", "files": []any{"a.go", "b.go"}, "notes": "short", "target": "unit"}}},
		&events.Step{Event: "step", Step: "build", Status: "failed", Loops: 1, Started: &started, Error: "exit 1"},
		&events.Question{Event: "question", ID: "f1", Step: "build", Ask: "Step build failed.", Choices: []string{"retry", "skip", "stop"}, Failure: &events.Failure{Error: "exit 1"}},
	}
	page, err := Page(viewOf(t, "build", evs...))
	if err != nil {
		t.Fatal(err)
	}
	var head strings.Builder
	head.WriteString(`<script>window.testDesign = {"looprail":"demo","steps":[{"step":"build","kind":"shell"},{"step":"ask","kind":"agent","needs":["build"]}]};</script>`)
	for _, name := range []string{filepath.Join("..", "..", "render", "testdata", "live-prelude.js"), filepath.Join("testdata", "simple-modals.js")} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		head.WriteString("<script>" + string(b) + "</script>")
	}
	html := strings.Replace(string(page), "<head>", "<head>"+head.String(), 1)
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1200,900"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browsertest.Browse(t, 6*time.Second, size, "file://"+file)
		})
	}
}

// Release… on the Steps panel of a wait on until.signal, which the server
// draws, asks in the Expert page's modal, which the page carries, and
// posts the signal, as testdata/simple-signal.js checks.
func TestReleaseOnThePageAsksAndPostsTheSignal(t *testing.T) {
	browsertest.Chromium(t)
	at := time.Now()
	run := model.New()
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "go", Kind: "wait", Wait: &events.DesignWait{Until: "signal"}}}})
	run.Apply(&events.Step{Event: "step", Step: "go", Status: "running", Loops: 1, Started: &at})
	run.Apply(&events.Question{Event: "question", ID: "w1", Step: "go", WaitingOn: events.WaitingOnWait, Description: "a go", Until: "signal", Since: &at, TakesSignal: true})
	page, err := Page(Build(Input{Run: run, Now: at, Pin: "go"}))
	if err != nil {
		t.Fatal(err)
	}
	head := `<script>window.testDesign = {"looprail":"demo","steps":[{"step":"go","kind":"wait"}]};</script>`
	for _, name := range []string{filepath.Join("..", "..", "render", "testdata", "live-prelude.js"), filepath.Join("testdata", "simple-signal.js")} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		head += "<script>" + string(b) + "</script>"
	}
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+head, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 6*time.Second, "1200,900", "file://"+file)
}

// The header fits a phone's width as a desktop's: no row of it runs past
// the window, the description keeps to one line until a press opens it
// whole and readable, the folded status bar holds its progress bar on a
// row of its own across its width, the button rows are centred, Pause and
// Stop… alike wide, and the status bar takes at most a third of the
// window. The title row holds Ask Operator, the selector of the views
// with its four entries, State with a count of three digits, in one row,
// each at least 44px high and none cut, and the theme button, none over
// another. Scrolled down, only the title row and the status bar under it
// are left at the top.
func TestTheHeaderAtAPhonesWidthAndADesktops(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "wave_tickets", atQuestion("q1")).named("/home/a/proj/.looprail/runs/20261206-0123456789ab", "checkpoint.json",
		"Ship the header of the simple page with its chips", "/home/a/proj/.looprail/wave_tickets.toml")
	r.run.Apply(&events.Operator{Event: "operator", Kind: "started", Text: "the operator started"})
	r.run.Apply(status("Watching the tickets", nil, "medium"))
	d := *r.run.Design
	d.State = []events.DesignState{{Name: "phase", Default: "plan"}}
	r.run.Apply(&d)
	v := r.view(Input{Root: "/home/a/proj", Gen: true})
	v.Changes = 123
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	// The run's events offer its controls, which the Expert page's script
	// draws in the status bar.
	probe := `<script>window.requestAnimationFrame = function (cb) { return setTimeout(function () { cb(performance.now()); }, 16); };
window.EventSource = class {
  constructor(u) { this.url = u; }
  set onmessage(fn) {
    if (this.url !== 'events') return;
    setTimeout(function () {
      fn({ data: JSON.stringify({ type: 'design', design: { looprail: 'wave_tickets', steps: [] } }) });
      fn({ data: JSON.stringify({ type: 'snapshot', run: { state: 'running', controls: true }, steps: [], requests: [], limits: {} }) });
    });
  }
  close() {}
};
function onPage(s) { var e = document.querySelector(s); return !!e && e.getClientRects().length > 0; }
document.addEventListener('DOMContentLoaded', function () { var tries = 0; (function ready() { if (!onPage('.runcontrols .runkill') && tries++ < 100) return setTimeout(ready, 20); if (!onPage('.runcontrols .runkill')) { document.body.dataset.failure = 'no controls: ' + (document.querySelector('.runcontrols') ? document.querySelector('.runcontrols').outerHTML : 'none'); return; } setTimeout(function () {
  var $ = function (s) { return document.querySelector(s); }, box = function (s) { return $(s).getBoundingClientRect(); };
  var fail = function (m) { if (!document.body.dataset.failure) document.body.dataset.failure = m; };
  var narrow = innerWidth < 700;
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + document.documentElement.clientWidth);
  ['.toprow', '.lrline', '.runbar', '.inrow', '.nowbox'].forEach(function (s) {
    var e = $(s);
    if (e.scrollWidth > e.clientWidth + 1 || box(s).right > innerWidth + 0.5) fail(s + ' runs past the window: ' + e.scrollWidth + ' > ' + e.clientWidth);
  });
  if (box('.top .lead').height > 30) fail('the description is ' + box('.top .lead').height + 'px high');
  var lead = $('.top .lead'), sum = $('.top .lead > summary');
  sum.click();
  if (!lead.open) fail('a press does not open the description');
  else if (box('.top .lead').height <= 30 || box('.top .lead').right > innerWidth + 0.5 || sum.scrollWidth > sum.clientWidth + 1 || sum.scrollHeight > sum.clientHeight + 1) fail('the open description is ' + box('.top .lead').height + 'px high, ' + sum.scrollWidth + 'px wide in ' + sum.clientWidth + ', ' + sum.scrollHeight + 'px of ' + sum.clientHeight);
  sum.click();
  if (document.querySelectorAll('.pathchip').length !== 3) fail('the header has ' + document.querySelectorAll('.pathchip').length + ' chips');
  var nav = $('.hdr-right .pageswitch'), entries = [].slice.call(nav.querySelectorAll('a')), boxes = entries.map(function (a) { return a.getBoundingClientRect(); });
  if (entries.map(function (a) { return a.firstChild.textContent; }).join() !== 'Gen,Simple,Expert,Setup,State' || $('.stcount', nav).textContent !== '123') fail('the selector is ' + nav.outerHTML);
  boxes.forEach(function (b, i) { if (Math.abs(b.top - boxes[0].top) > 1 || b.height < 44 || b.right > innerWidth + 0.5 || entries[i].scrollWidth > entries[i].clientWidth + 1) fail(entries[i].textContent + ' is at ' + b.left + '..' + b.right + ', ' + b.top + '+' + b.height + ', ' + entries[i].scrollWidth + 'px wide in ' + entries[i].clientWidth); });
  var row = ['.hdr-right .opctl', '.hdr-right .pageswitch', '.hdr-right .theme-open'].map(box);
  row.forEach(function (b, i) { if (b.height === 0 || (i && b.left < row[i - 1].right - 0.5) || Math.abs((b.top + b.bottom) / 2 - (row[0].top + row[0].bottom) / 2) > 2) fail('Ask Operator, the selector and the theme are ' + row.map(function (r) { return r.left + '..' + r.right + '@' + r.top; }).join(' ')); });
  if (box('.nowbox').height > innerHeight / 3 + 1) fail('the status bar is ' + box('.nowbox').height + 'px of ' + innerHeight);
  var segs = box('.nowmini .segs'), step = box('.nowmini .nowstep'), body = box('.nowbody');
  if (segs.width < body.width - 2 || segs.top < step.bottom - 1) fail('the folded progress bar is ' + segs.width + 'px of ' + body.width + ', at ' + segs.top + ' under ' + step.bottom);
  var pause = box('.runcontrols .runpause'), stop = box('.runcontrols .runkill');
  if (narrow) {
    if (Math.abs(pause.width - stop.width) > 1) fail('Pause is ' + pause.width + 'px and Stop… ' + stop.width);
    var ctl = box('.runcontrols'), row = box('.nowbox');
    if (Math.abs((ctl.left - row.left) - (row.right - ctl.right)) > 24) fail('the controls are not centred: ' + ctl.left + '..' + ctl.right + ' in ' + row.left + '..' + row.right);
    var right = box('.hdr-right');
    var w = document.documentElement.clientWidth;
    if (right.width < w * 0.85 || Math.abs(right.left - (w - right.right)) > 2) fail('the title row\'s buttons are ' + right.left + '..' + right.right + ' of ' + w);
  }
  var spacer = document.createElement('div');
  spacer.style.height = '4000px';
  document.body.append(spacer);
  scrollTo(0, 2000);
  setTimeout(function () {
    var top = box('.toprow'), now = box('.nowbox');
    if (Math.abs(top.top) > 1) fail('scrolled, the title row is at ' + top.top);
    if (Math.abs(now.top - top.bottom) > 1) fail('scrolled, the status bar is at ' + now.top + ', not under the title row at ' + top.bottom);
    ['.lrline', '.runbar', '.inrow'].forEach(function (s) { if (box(s).bottom > 0) fail('scrolled, ' + s + ' is still on the page at ' + box(s).bottom); });
    if (narrow && getComputedStyle($('.nowbody .sline')).display !== 'none') fail('scrolled on a phone, the status bar keeps its full form');
    if (!document.body.dataset.failure) document.body.dataset.test = 'passed';
  }, 50);
}, 0); })(); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1440,900"} {
		for _, opts := range [][]browsertest.Option{nil, {browsertest.Dark}} {
			browsertest.Browse(t, 4*time.Second, size, "file://"+file, opts...)
		}
	}
}

// A path chip of the header shows its relative path while it has the
// focus, copies its absolute path on a press, flashes "copied" and tells a
// screen reader, as the Expert page's chips do.
func TestTheHeaderChipsCopyTheirPaths(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "single_ticket", atLine(400)).named("/home/a/proj/.looprail/runs/x-0123456789ab", "checkpoint.json", "Home", "/home/a/proj/ship.toml")
	page, err := Page(r.view(Input{Root: "/home/a/proj"}))
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { close() {} };
window.copied = [];
Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: function (t) { window.copied.push(t); return Promise.resolve(); } } });
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var chip = document.querySelector('.pathchip[data-chip="run"]'), tip = document.querySelector('.chiptip'), said = document.querySelector('.chipsaid');
  if (!(chip instanceof HTMLButtonElement) || chip.type !== 'button') return fail('the run chip is no button');
  if (!chip.getAttribute('aria-label').startsWith('run: copy the absolute path of the run folder')) return fail('the chip is named ' + chip.getAttribute('aria-label'));
  chip.focus();
  if (tip.hidden || tip.textContent !== '.looprail/runs/x-0123456789ab') return fail('the tip shows ' + tip.textContent);
  chip.click();
  await wait(50);
  if (window.copied.join() !== '/home/a/proj/.looprail/runs/x-0123456789ab') return fail('copied ' + window.copied.join());
  if (chip.textContent !== 'copied' || !chip.classList.contains('copied')) return fail('the chip says ' + chip.textContent);
  if (said.textContent !== 'Copied the absolute path of the run folder.') return fail('a screen reader hears ' + said.textContent);
  await wait(1300);
  if (chip.textContent !== 'run' || said.textContent !== '') return fail('the chip still says ' + chip.textContent);
  chip.blur();
  if (!tip.hidden) return fail('the tip stays');
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 4*time.Second, "1000,900", "file://"+file)
}

// browseProbe opens page with probe run before the page's own script, as
// the tests above do, and waits up to wait for it to pass.
func browseProbe(t *testing.T, page []byte, probe string, wait time.Duration) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, wait, "1000,900", "file://"+file)
}

// The first change the view stream sends, which draws each part as the
// server drew the page, leaves every part as it is; a change of a part
// then draws it anew.
func TestAFirstUpdateThatDrawsThePageTheSameSwapsNothing(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "wave_tickets", atQuestion("q1")).named("/home/a/proj/.looprail/runs/20261206-0123456789ab", "checkpoint.json",
		"Ship the header", "/home/a/proj/.looprail/wave_tickets.toml")
	v := r.view(Input{Root: "/home/a/proj"})
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	same, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var swapped = [];
  var watch = new MutationObserver(function (ms) { ms.forEach(function (m) { swapped.push(m.target.dataset.part); }); });
  var parts = Array.from(document.querySelectorAll('[data-part]'));
  if (parts.length < 8) return fail('the page draws ' + parts.length + ' parts');
  parts.forEach(function (p) { watch.observe(p, { childList: true }); });
  var first = document.querySelector('[data-part="now"]').firstElementChild;
  window.stream.onmessage({ data: JSON.stringify(` + string(same) + `) });
  await wait(50);
  if (swapped.length > 0) return fail('the first change swapped ' + swapped.join(', '));
  var changed = ` + string(same) + `;
  changed.parts.now = '<p>swapped in</p>';
  window.stream.onmessage({ data: JSON.stringify(changed) });
  await wait(50);
  if (document.querySelector('[data-part="now"]').firstElementChild === first || swapped.join() !== 'now') return fail('the change swapped ' + swapped.join(', '));
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	browseProbe(t, page, probe, 2*time.Second)
}

// The time card shows the estimate with no text under it: what it is
// drawn from and leaves out shows in its tip while the estimate has the
// keyboard's focus, until Escape, which holds as the part is drawn anew,
// and once a click or a tap opens it, as the part is drawn anew, until a
// click outside closes it; drawn with no tip, it forgets it was open.
func TestTheEstimateExplainsItselfOnlyInItsTip(t *testing.T) {
	browsertest.Chromium(t)
	v := replayRun(t, "single_ticket", atLine(400)).view(Input{})
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	same, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var eta = function () { return document.querySelector('.time1 [data-eta-tip]'); };
  var tip = function () { return document.getElementById(eta().getAttribute('aria-describedby')); };
  var shown = function () { return tip().getClientRects().length > 0; };
  if (!eta() || !tip() || !tip().textContent.includes('Repeat of code')) return fail('the estimate has no tip that says where it comes from');
  if (shown()) return fail('the tip shows before anything asks for it');
  eta().focus();
  await wait(20);
  if (!shown()) return fail('the keyboard focus does not show the tip');
  eta().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await wait(20);
  if (shown()) return fail('Escape does not hide the tip');
  var hushed = ` + string(same) + `;
  hushed.parts.time = hushed.parts.time.replace('Excludes', 'Omits');
  window.stream.onmessage({ data: JSON.stringify(hushed) });
  await wait(20);
  if (!tip().textContent.includes('Omits')) return fail('the time part was not drawn anew while hushed');
  if (eta().closest('.etawrap').dataset.hush === undefined || shown()) return fail('the tip Escape hid shows again as the part is drawn anew');
  eta().blur();
  eta().click();
  await wait(20);
  if (!shown() || eta().getAttribute('aria-expanded') !== 'true') return fail('a click does not open the tip');
  var plain = ` + string(same) + `;
  plain.parts.time = '<section class="time1" aria-label="Time"><p class="eta1">Can’t tell yet</p></section>';
  window.stream.onmessage({ data: JSON.stringify(plain) });
  await wait(20);
  window.stream.onmessage({ data: JSON.stringify(hushed) });
  await wait(20);
  if (!eta() || shown()) return fail('a tip drawn away and back opens by itself');
  eta().click();
  await wait(20);
  if (!shown()) return fail('a click does not open the tip again');
  var changed = ` + string(same) + `;
  changed.parts.time = changed.parts.time.replace('Excludes', 'Leaves out');
  window.stream.onmessage({ data: JSON.stringify(changed) });
  await wait(20);
  if (!tip().textContent.includes('Leaves out')) return fail('the time part was not drawn anew');
  if (!shown()) return fail('the tip closed as the part was drawn anew');
  document.querySelector('.clockrow').click();
  await wait(20);
  if (shown() || eta().getAttribute('aria-expanded') !== 'false') return fail('a click outside does not close the tip');
  eta().click();
  eta().click();
  await wait(20);
  if (shown()) return fail('a second click does not close the tip');
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	browseProbe(t, page, probe, 2*time.Second)
}

// The header drawn anew keeps the tip under the chip the pointer is on;
// while a chip flashes "copied", it waits, so the chip and what a screen
// reader hears stay, and is drawn once the flash ends.
func TestTheHeaderKeepsItsChipsAsItIsDrawnAnew(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "single_ticket", atLine(400)).named("/home/a/proj/.looprail/runs/x-0123456789ab", "checkpoint.json", "Home", "/home/a/proj/ship.toml")
	page, err := Page(r.view(Input{Root: "/home/a/proj"}))
	if err != nil {
		t.Fatal(err)
	}
	heads := make([]string, 2)
	for i, title := range []string{"Second", "Third"} {
		u, err := UpdateOf(r.view(Input{Root: "/home/a/proj", Title: &title}))
		if err != nil {
			t.Fatal(err)
		}
		heads[i] = u.Parts["head"]
	}
	sent, err := json.Marshal(heads)
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; } close() {} };
window.copied = [];
Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: function (t) { window.copied.push(t); return Promise.resolve(); } } });
var heads = ` + string(sent) + `;
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
function send(html) { window.stream.onmessage({ data: JSON.stringify({ parts: { head: html }, title: 'demo', icon: '', end: '', needs: 0 }) }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var chip = function () { return document.querySelector('.pathchip[data-chip="run"]'); };
  var tip = function () { return document.querySelector('.chiptip'); };
  var said = function () { return document.querySelector('.chipsaid'); };
  var title = function () { var t = document.querySelector('.runtitle'); return t ? t.textContent : ''; };
  var before = chip();
  before.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
  if (tip().hidden || tip().textContent !== '.looprail/runs/x-0123456789ab') return fail('the tip shows ' + tip().textContent);
  send(heads[0]);
  await wait(50);
  if (chip() === before || title() !== 'Second') return fail('the header was not drawn anew');
  if (tip().hidden || tip().textContent !== '.looprail/runs/x-0123456789ab') return fail('the tip is gone as the header was drawn anew');
  chip().dispatchEvent(new MouseEvent('mouseout', { bubbles: true, relatedTarget: document.body }));
  if (!tip().hidden) return fail('the tip stays once the pointer left the chip drawn anew');
  var flashed = chip();
  flashed.click();
  await wait(50);
  if (flashed.textContent !== 'copied') return fail('the chip says ' + flashed.textContent);
  send(heads[1]);
  await wait(50);
  if (chip() !== flashed || chip().textContent !== 'copied' || title() !== 'Second') return fail('the header was drawn while the chip flashed');
  if (said().textContent !== 'Copied the absolute path of the run folder.') return fail('a screen reader hears ' + said().textContent);
  await wait(1300);
  if (title() !== 'Third' || chip() === flashed) return fail('the header was not drawn once the flash ended');
  if (chip().textContent !== 'run' || said().textContent !== '') return fail('the chip still says ' + chip().textContent);
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	browseProbe(t, page, probe, 4*time.Second)
}

// A long value of the Run details card is a chip that opens the value
// viewer: a tree with its folds, Expand all and Copy, its secrets masked,
// which a live update of the card leaves open and as it was, and Esc gives
// the focus back to the chip drawn since. A value its line holds shows
// inline, text shows as text, and a secret's value shows the mask on its
// chip and under Reveal in the viewer.
func TestAValueOpensInTheViewer(t *testing.T) {
	browsertest.Chromium(t)
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {
		"body":        strings.Repeat("a long body of text ", 30),
		"slug":        "fix-login",
		"api_key":     map[string]any{"id": "k1", "value": "s3cret-key", "note": strings.Repeat("z", 90)},
		"private_key": "-----BEGIN KEY----- " + strings.Repeat("pemsecret ", 40),
		"config":      map[string]any{"db": map[string]any{"host": "db.internal", "token": "s3cret", "pool": map[string]any{"min": 1.0, "max": 9.0, "note": strings.Repeat("p", 70)}}, "note": strings.Repeat("x", 60)},
	}}})
	v := Build(Input{Run: run, Now: time.Now()})
	run.Apply(&events.State{Event: "state", Values: map[string]any{"n": 1.0}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}})
	u, err := UpdateOf(Build(Input{Run: run, Now: time.Now()}))
	if err != nil {
		t.Fatal(err)
	}
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	for _, not := range []string{"data-value-dialog", "data-view-all", "Show all", "s3cret-key</"} {
		if strings.Contains(html, not) {
			t.Errorf("the page draws %s", not)
		}
	}
	changed, err := json.Marshal(u.Parts["details"])
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
async function until(ok) { for (var i = 0; i < 150 && !ok(); i++) await wait(20); }
function send(html) { window.stream.onmessage({ data: JSON.stringify({ parts: { details: html }, title: 'demo', icon: '', end: '', needs: 0 }) }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var chip = function (name) { return document.querySelector('#run-details .jv-chip[data-name="' + name + '"]'); };
  var dlg = function () { return document.querySelector('dialog.jv-dlg[open]'); };
  var folds = function () { return Array.from(dlg().querySelectorAll('details.jt-n')); };
  var button = function (cls) { return dlg().querySelector('.' + cls); };
  document.querySelector('details#run-details').open = true;
  await wait(50);
  if (!document.querySelector('#run-details .jv-line') || document.querySelector('#run-details .jv-line').textContent !== 'fix-login') return fail('a short value does not show inline');
  if (!chip('config') || chip('body').textContent.length > 81) return fail('a long value has no chip, or its line is longer than 80');
  chip('config').focus();
  chip('config').click();
  await wait(50);
  if (!dlg() || !dlg().matches(':modal') || !dlg().querySelector('.jt-tree')) return fail('the chip opened no viewer with a tree');
  if (document.getElementById(dlg().getAttribute('aria-labelledby')).textContent !== 'config') return fail('the viewer is not named by the value');
  if (dlg().innerText.includes('s3cret')) return fail('the viewer shows a secret');
  var expand = button('jv-expand');
  if (expand.hidden || folds().every(function (d) { return d.open; })) return fail('no Expand all, or nothing to expand');
  expand.click();
  await wait(50);
  if (!folds().every(function (d) { return d.open; }) || expand.textContent !== 'Collapse all') return fail('Expand all left a fold closed');
  if (dlg().innerText.includes('s3cret')) return fail('Expand all revealed a secret');
  var copied = [];
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: function (t) { copied.push(t); return Promise.resolve(); } } });
  button('jv-copy').click();
  await wait(50);
  if (copied.length !== 1 || copied[0].includes('s3cret') || !copied[0].includes('db.internal')) return fail('Copy copied ' + copied[0]);
  var open = dlg();
  send(` + string(changed) + `);
  await wait(50);
  if (!document.querySelector('details#run-details').textContent.includes('last set by build')) return fail('the card was not swapped');
  if (dlg() !== open || !folds().every(function (d) { return d.open; })) return fail('the update closed or reset the viewer');
  open.querySelector('.jv-close').click();
  await wait(20);
  if (dlg() || open.isConnected) return fail('Close left the viewer open');
  if (document.activeElement !== chip('config')) return fail('the focus did not go back to the chip drawn since, but to ' + (document.activeElement && document.activeElement.outerHTML.slice(0, 200)) + ' of ' + document.querySelectorAll('.jv-chip[data-name="config"]').length + ' open ' + document.querySelector('details#run-details').open);
  chip('body').click();
  await wait(50);
  if (!dlg() || !dlg().querySelector('pre.jv-text') || !dlg().textContent.includes('a long body of text') || !button('jv-expand').hidden) return fail('text does not show as text');
  button('jv-close').click();
  await wait(50);
  if (chip('api_key').textContent !== '••••') return fail('a secret\'s chip shows ' + chip('api_key').textContent);
  chip('api_key').click();
  await wait(50);
  var sec = dlg().querySelector('details.jt-sec');
  if (!sec || sec.open || dlg().innerText.includes('s3cret-key')) return fail('a secret shows in the viewer');
  copied.length = 0;
  button('jv-copy').click();
  await wait(50);
  if (copied[0] !== '••••') return fail('Copy of a secret copied ' + copied[0]);
  sec.querySelector('summary').click();
  await wait(50);
  if (!dlg().innerText.includes('s3cret-key')) return fail('Reveal shows nothing');
  button('jv-close').click();
  await wait(50);
  chip('api_key').click();
  await wait(50);
  if (dlg().innerText.includes('s3cret-key')) return fail('the viewer opened again shows the secret revealed before');
  button('jv-close').click();
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	browseProbe(t, page, probe, 4*time.Second)
}

// The Run details card is closed until a person opens it, and it stays
// open or closed as a person left it as it is swapped for a new one. The
// header's +N chip opens every input of the run in a modal of its own, a
// secret's masked, with no move of the page, and the open card fits a
// phone's width.
func TestTheRunDetailsCardAndEveryInput(t *testing.T) {
	browsertest.Chromium(t)
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {
		"a": "1", "b": "2", "body": strings.Repeat("a long body of text ", 30), "db_password": "hunter2", "labels": []any{"ui", "web"},
		"config": map[string]any{"db": map[string]any{"host": "db.internal", "token": "s3cret"}, "note": strings.Repeat("x", 60)},
	}}})
	run.Apply(&events.State{Event: "state", Values: map[string]any{"n": 0.0}})
	v := Build(Input{Run: run, Now: time.Now()})
	run.Apply(&events.State{Event: "state", Values: map[string]any{"n": 1.0}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}})
	u, err := UpdateOf(Build(Input{Run: run, Now: time.Now()}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u.Parts["details"], "last set by build") {
		t.Fatalf("the changed card does not show the change: %s", u.Parts["details"])
	}
	page, err := Page(v)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := json.Marshal(u.Parts["details"])
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor(u) { if (/^view/.test(u)) window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
async function until(ok) { for (var i = 0; i < 150 && !ok(); i++) await wait(20); }
function send(html) { window.stream.onmessage({ data: JSON.stringify({ parts: { details: html }, title: 'demo', icon: '', end: '', needs: 0 }) }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var card = function () { return document.querySelector('details#run-details'); };
  if (!card() || card().open) return fail('the card is not drawn closed');
  var more = document.querySelector('.inchip.more');
  if (!more || more.textContent !== '+3') return fail('no +3 chip');
  if (document.querySelector('.inchips').textContent.includes('hunter2')) return fail('a chip shows the secret');
  document.querySelector('.fold[data-fold="inputs"]').click();
  await wait(50);
  var y = scrollY;
  more.click();
  await wait(50);
  var dlg = document.querySelector('dialog.jv-dlg[open]');
  if (!dlg || card().open || scrollY !== y || location.hash) return fail('+3 did not open the inputs in a modal of their own, or moved the page');
  var names = Array.from(dlg.querySelectorAll('dt')).map(function (d) { return d.textContent; });
  if (names.length !== 6 || dlg.innerText.includes('hunter2') || !dlg.innerText.includes('••••')) return fail('the modal shows ' + names + ': ' + dlg.innerText);
  dlg.querySelector('.jv-chip[data-name="config"]').click();
  await wait(50);
  var all = document.querySelectorAll('dialog.jv-dlg[open]');
  if (all.length !== 2 || !all[1].querySelector('.jt-tree')) return fail('a chip in the modal did not open the viewer over it');
  all[1].querySelector('.jv-close').click();
  dlg.querySelector('.jv-close').click();
  await wait(20);
  if (document.activeElement !== document.querySelector('.inchip.more')) return fail('the focus did not go back to +3, but to ' + (document.activeElement && document.activeElement.outerHTML.slice(0, 200)));
  card().open = true;
  await wait(50);
  var before = card();
  send(` + string(changed) + `);
  await wait(50);
  if (card() === before || !card().textContent.includes('last set by build')) return fail('the card was not swapped');
  if (!card().open) return fail('the card closed as it was swapped');
  if (document.documentElement.scrollWidth > innerWidth) return fail('the page is ' + document.documentElement.scrollWidth + 'px wide');
  card().open = false;
  await wait(50);
  send(before.outerHTML);
  await wait(50);
  if (card().open) return fail('a card closed again opened as it was swapped');
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 4*time.Second, "390,844", "file://"+file)
}

// At a desktop's width the panel takes at least 90% of the window, and at
// a phone's it takes the window less its padding, as it always did. Prose
// keeps to about 80 characters a line. Run details' inputs have no column
// of their own for a default: an input left at its default is marked
// default after its value, one given in place of its default says its
// default under it, and a state entry's note is under its value.
func TestThePageAtADesktopsWidthAndAPhones(t *testing.T) {
	browsertest.Chromium(t)
	n := events.DesignState{Name: "n", Schema: map[string]any{"type": "integer"}, Default: 0.0}
	run, w := runOf(demoDesign(n),
		&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "issue", Default: 1.0, Value: 1.0, Source: "default"},
			{Name: "draft", Default: false, Value: true, Source: "given"}}},
		&events.Closed{Event: "closed", ID: "confirm"},
		running(map[string]map[string]any{"": {"issue": 1.0, "draft": true}}),
		&events.State{Event: "state", Values: map[string]any{"n": 0.0}},
		&events.State{Event: "state", Values: map[string]any{"n": 1.0}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}})
	page, err := Page(Build(Input{Run: run, Now: time.Now(), Waits: w}))
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { if (!document.body.dataset.failure) document.body.dataset.failure = why; };
  var $ = function (s) { return document.querySelector(s); }, box = function (e) { return e.getBoundingClientRect(); };
  var w = document.documentElement.clientWidth, panel = box($('.panel'));
  if (innerWidth > 600 && (Math.abs(panel.width - 0.8 * w) > 1 || Math.abs(panel.left - 0.1 * w) > 1)) {
    fail('the panel is ' + panel.width + 'px wide at ' + panel.left + 'px in a ' + w + 'px viewport');
  }
  if (innerWidth < 700 && Math.abs(panel.width - (w - 16)) > 1) fail('on a phone the panel is ' + panel.width + 'px of ' + w);
  var ruler = document.createElement('span'), md = document.createElement('div');
  ruler.style.cssText = 'display:inline-block;white-space:nowrap';
  ruler.textContent = '0'.repeat(80);
  $('.panel').append(ruler);
  var most = box(ruler).width;
  ruler.remove();
  md.className = 'md';
  md.textContent = 'Which of the two ways should the page take, now that it has the whole window to itself? '.repeat(6);
  $('.panel').append(md);
  if (box(md).width > most + 1) fail('prose runs ' + box(md).width + 'px wide, past 80ch, ' + most + 'px');
  md.remove();
  $('details#run-details').open = true;
  await wait(50);
  var rows = Array.from(document.querySelectorAll('.dtab tr'));
  if (rows.length !== 3 || rows.some(function (r) { return r.cells.length !== 2; })) return fail('the card\'s rows have ' + rows.map(function (r) { return r.cells.length; }) + ' cells');
  var row = function (name) { return rows.filter(function (r) { return r.querySelector('.dname').textContent === name; })[0]; };
  var tag = row('issue').querySelector('.dtag');
  if (!tag || tag.textContent !== 'default' || box(tag).left < box(row('issue').querySelector('.jv')).right) return fail('issue has no default marker after its value');
  if (row('draft').querySelector('.dtag')) return fail('a given value is marked default');
  var def = row('draft').querySelector('.dsub');
  if (!def || def.textContent !== 'default false') return fail('draft says ' + (def && def.textContent));
  var note = row('n').querySelector('.dsub');
  if (!note || note.textContent !== '1 change · last set by build' || box(note).top < box(row('n').querySelector('.jv')).bottom - 1) return fail('the state note is not under its value');
  if (document.documentElement.scrollWidth > w) fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + w);
  if (!document.body.dataset.failure) document.body.dataset.test = 'passed';
}, 0); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"2000,1000", "390,844"} {
		browsertest.Browse(t, 4*time.Second, size, "file://"+file)
	}
}
