package web2

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

func TestMain(m *testing.M) { os.Exit(browsertest.Run(m)) }

// pageCheck is what the test script does on a page: fill fields, click
// the button value of the form, and compare what the page posted to post;
// with reply, the server answers that instead of ok, and errs are the
// texts the page shows then, by data-err. With blocked, the browser holds
// the click, and the page posts nothing; with stop, the page confirms
// Stop, then opens the dialog again and dismisses it.
type pageCheck struct {
	Blocked bool              `json:"blocked,omitempty"`
	Stop    bool              `json:"stop,omitempty"`
	Fill    map[string]string `json:"fill,omitempty"`
	Tick    []string          `json:"tick,omitempty"`
	Click   string            `json:"click,omitempty"`
	Post    any               `json:"post,omitempty"`
	Reply   any               `json:"reply,omitempty"`
	Errs    map[string]string `json:"errs,omitempty"`
	Update  any               `json:"update,omitempty"`
}

// checkScript runs before the page's own: it stands in for the server's
// reply route and its view stream, then does what window.check says.
const checkScript = `
window.posts = [];
window.EventSource = class { constructor(u) { window.stream = this; this.url = u; } close() {} };
window.fetch = function (url, init) {
  window.posts.push({ url: url, body: JSON.parse(init.body) });
  return Promise.resolve({ json: function () { return Promise.resolve(window.check.reply || { ok: true }); } });
};
function sorted(v) {
  if (Array.isArray(v)) return v.map(sorted);
  if (v && typeof v === 'object') { var o = {}; Object.keys(v).sort().forEach(function (k) { o[k] = sorted(v[k]); }); return o; }
  return v;
}
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var c = window.check, fail = function (why) { document.body.dataset.failure = why; };
  try {
    if (c.update) {
      window.stream.onmessage({ data: JSON.stringify(c.update) });
      if (document.title !== c.update.title) return fail('title ' + document.title);
      if (!document.querySelector('[data-part="now"]').textContent.includes('swapped in')) return fail('the part was not swapped in');
      document.body.dataset.test = 'passed';
      return;
    }
    if (c.stop) {
      var dlg = document.querySelector('[data-stop-dialog]');
      document.querySelector('[data-stop]').click();
      if (!dlg.open) return fail('the dialog did not open');
      dlg.querySelector('button[value="kill"]').click();
      await wait(50);
      if (dlg.open) return fail('Stop the run left the dialog open');
      document.querySelector('[data-stop]').click();
      if (!dlg.open) return fail('the dialog did not open again');
      dlg.close();
      await wait(200);
    } else {
    var form = document.querySelector('form[data-reply-form]');
    Object.keys(c.fill || {}).forEach(function (n) { var f = form.elements.namedItem(n); f.value = c.fill[n]; f.dispatchEvent(new Event('input', { bubbles: true })); });
    (c.tick || []).forEach(function (v) { form.querySelector('input[value="' + v + '"]').checked = true; });
    var b = document.querySelector('[data-control="' + c.click + '"], button[name="pick"][value="' + c.click + '"]');
    if (!b) return fail('no button ' + c.click);
    if (b.dataset.control) b.click(); else form.requestSubmit(b);
    await wait(50);
    if (c.blocked) {
      if (window.posts.length !== 0) return fail('the page posted ' + JSON.stringify(window.posts[0].body) + ' past a blank required field');
      document.body.dataset.test = 'passed';
      return;
    }
    }
    if (window.posts.length !== 1) return fail(window.posts.length + ' posts');
    var got = JSON.stringify(sorted(window.posts[0].body)), want = JSON.stringify(sorted(c.post));
    if (window.posts[0].url !== 'reply' || got !== want) return fail('posted ' + window.posts[0].url + ' ' + got + ', want ' + want);
    var errs = c.errs || {};
    for (var k in errs) {
      var form = document.querySelector('form[data-reply-form]');
      var e = form.querySelector('[data-err="' + k + '"]');
      if (!e || e.textContent !== errs[k]) return fail('error ' + k + ': ' + (e && e.textContent));
    }
    document.body.dataset.test = 'passed';
  } catch (e) { fail(String(e)); }
}, 0); });
`

// viewOf is the page of a run that went through evs.
func viewOf(t *testing.T, evs ...any) View {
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
	return Build(Input{Run: run, Now: time.Now(), Controls: true})
}

func TestTheScriptAnswersEachRequest(t *testing.T) {
	browsertest.Chromium(t)
	started := time.Now()
	running := &events.Step{Event: "step", Step: "ask", Status: "running", Loops: 1, Started: &started}
	agent := func(kind string, more func(q *events.Question)) []any {
		q := &events.Question{Event: "question", ID: "q1", Step: "ask", Ask: "Which?", Source: events.SourceAgent, Kind: kind,
			Options: []events.Option{{ID: "a", Label: "A"}, {ID: "b"}}}
		if more != nil {
			more(q)
		}
		return []any{running, q}
	}
	required := func(q *events.Question) {
		q.Options = nil
		q.Schema = json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`)
	}
	for _, c := range []struct {
		name  string
		evs   []any
		check pageCheck
	}{
		{"an agent's choice", agent("choice", nil), pageCheck{Click: "b", Post: map[string]any{"reply": "answer", "id": "q1", "values": "b"}}},
		{"an agent's confirm", agent("confirm", nil), pageCheck{Click: "no", Post: map[string]any{"reply": "answer", "id": "q1", "values": false}}},
		{"an agent's free text", agent("text", nil), pageCheck{Fill: map[string]string{"text": "go on"}, Click: "send",
			Post: map[string]any{"reply": "answer", "id": "q1", "values": "go on"}}},
		{"an agent's multi_choice", agent("multi_choice", nil), pageCheck{Tick: []string{"a", "b"}, Click: "send",
			Post: map[string]any{"reply": "answer", "id": "q1", "values": []string{"a", "b"}}}},
		{"an agent's form, refused", agent("form", func(q *events.Question) {
			q.Options = nil
			q.Schema = json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`)
		}), pageCheck{Fill: map[string]string{"n": "x"}, Click: "send", Post: map[string]any{"reply": "answer", "id": "q1", "values": map[string]any{"n": "x"}},
			Reply: map[string]any{"errors": []any{map[string]any{"field": "n", "msg": "is not a whole number"}}}, Errs: map[string]string{"n": "is not a whole number"}}},
		{"left to the agent", agent("choice", nil), pageCheck{Click: "decline", Post: map[string]any{"reply": "answer", "id": "q1", "action": "decline"}}},
		{"an agent's form left to the agent, blank", agent("form", required), pageCheck{Click: "decline", Post: map[string]any{"reply": "answer", "id": "q1", "action": "decline"}}},
		{"an agent's form sent blank", agent("form", required), pageCheck{Click: "send", Blocked: true}},
		{"an agent's form of text and option", agent("form", func(q *events.Question) {
			q.Options = nil
			q.Schema = json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},"option":{"type":"string"}}}`)
		}), pageCheck{Fill: map[string]string{"text": "a", "option": "b"}, Click: "send",
			Post: map[string]any{"reply": "answer", "id": "q1", "values": map[string]any{"text": "a", "option": "b"}}}},
		{"the confirmation, cancelled", []any{&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "slug"}}}},
			pageCheck{Click: "cancel", Post: map[string]any{"reply": "answer", "id": "confirm", "confirm": map[string]any{"start": false}}}},
		{"stop once", []any{running}, pageCheck{Stop: true, Post: map[string]any{"reply": "control", "action": "kill"}}},
		{"a human step's text", []any{running, &events.Question{Event: "question", ID: "q2", Step: "ask", Ask: "Why?"}},
			pageCheck{Fill: map[string]string{"text": "because"}, Click: "send", Post: map[string]any{"reply": "answer", "id": "q2", "text": "because"}}},
		{"a failure's retry", []any{&events.Step{Event: "step", Step: "build", Status: "failed", Loops: 1, Started: &started},
			&events.Question{Event: "question", ID: "q3", Step: "build", Ask: "Step build failed.", Choices: []string{"retry", "skip", "stop"}, Failure: &events.Failure{Error: "exit 1"}}},
			pageCheck{Click: "retry", Post: map[string]any{"reply": "answer", "id": "q3", "action": "retry"}, Reply: map[string]any{"error": "the run is not waiting for that"},
				Errs: map[string]string{"": "the run is not waiting for that"}}},
		{"the operator's queue", []any{&events.Question{Event: "question", ID: "q4", Ask: "Finish?", Choices: []string{"finish", "close"}, About: events.AboutOperatorQueue}},
			pageCheck{Click: "close", Post: map[string]any{"reply": "answer", "id": "q4", "action": "close"}}},
		{"the operator's command, edited", []any{&events.Question{Event: "question", ID: "q5", Ask: "Run make test?", Choices: []string{"run", "run_edited", "decline"},
			About: events.AboutOperatorCommand, Command: &events.CommandAsk{Run: "make test", Cwd: "/w"}}},
			pageCheck{Fill: map[string]string{"text": "make test -v"}, Click: "run_edited", Post: map[string]any{"reply": "answer", "id": "q5", "action": "run_edited", "text": "make test -v"}}},
		{"the confirmation", []any{&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "slug", Value: "a"}}}},
			pageCheck{Fill: map[string]string{"slug": "b"}, Click: "start", Post: map[string]any{"reply": "answer", "id": "confirm", "confirm": map[string]any{"start": true, "inputs": map[string]any{"slug": "b"}}}}},
		{"the inputs, cancelled", []any{&events.Inputs{Event: "inputs", Fields: []events.Field{{Name: "slug"}}}},
			pageCheck{Click: "cancel", Post: map[string]any{"reply": "answer", "id": "inputs", "cancel": true}}},
		{"the inputs", []any{&events.Inputs{Event: "inputs", Fields: []events.Field{{Name: "slug"}}}},
			pageCheck{Fill: map[string]string{"slug": "c"}, Click: "start", Post: map[string]any{"reply": "answer", "id": "inputs", "values": map[string]any{"slug": "c"}}}},
		{"the offer to update", []any{&events.Migrate{Event: "migrate", File: "a.toml", From: "1.0.0", To: "2.0.0"}},
			pageCheck{Click: "update", Post: map[string]any{"reply": "answer", "id": "migrate", "migrate": map[string]any{"update": true}}}},
		{"the checkpoint", []any{&events.Checkpoint{Event: "checkpoint", Dir: "/r"}},
			pageCheck{Click: "yes", Post: map[string]any{"reply": "answer", "id": "checkpoint", "continue": true}}},
		{"pause", []any{running}, pageCheck{Click: "pause", Post: map[string]any{"reply": "control", "action": "pause"}}},
		{"an update swaps the parts in", []any{running}, pageCheck{Update: map[string]any{"parts": map[string]string{"now": "<p>swapped in</p>"},
			"title": "Needs you · demo", "icon": "", "end": "", "needs": 1}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			page, err := Page(viewOf(t, c.evs...))
			if err != nil {
				t.Fatal(err)
			}
			check, err := json.Marshal(c.check)
			if err != nil {
				t.Fatal(err)
			}
			html := strings.Replace(string(page), "<head>", "<head><script>window.check = "+string(check)+";"+checkScript+"</script>", 1)
			file := filepath.Join(t.TempDir(), "page.html")
			if err := os.WriteFile(file, []byte(html), 0o600); err != nil {
				t.Fatal(err)
			}
			browsertest.Browse(t, 2*time.Second, "1000,900", "file://"+file)
		})
	}
}

// The header fits a phone's width as a desktop's: no row of it runs past
// the window, the description keeps to one line, the folded status bar
// holds its progress bar on a row of its own across its width, the button
// rows are centred, Pause and Stop… alike wide, and the status bar takes
// at most a third of the window. Scrolled down, only the title row and the
// status bar under it are left at the top.
func TestTheHeaderAtAPhonesWidthAndADesktops(t *testing.T) {
	browsertest.Chromium(t)
	r := replayRun(t, "wave_tickets", atQuestion("q1")).named("/home/a/proj/.looprail/runs/20261206-0123456789ab", "checkpoint.json",
		"Ship the header of the simple page with its chips", "/home/a/proj/.looprail/wave_tickets.toml")
	page, err := Page(r.view(Input{Controls: true, Root: "/home/a/proj"}))
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { close() {} };
document.addEventListener('DOMContentLoaded', function () { setTimeout(function () {
  var $ = function (s) { return document.querySelector(s); }, box = function (s) { return $(s).getBoundingClientRect(); };
  var fail = function (m) { if (!document.body.dataset.failure) document.body.dataset.failure = m; };
  var narrow = innerWidth < 700;
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) fail('the page is ' + document.documentElement.scrollWidth + 'px wide in ' + document.documentElement.clientWidth);
  ['.toprow', '.lrline', '.runbar', '.inrow', '.nowbox'].forEach(function (s) {
    var e = $(s);
    if (e.scrollWidth > e.clientWidth + 1 || box(s).right > innerWidth + 0.5) fail(s + ' runs past the window: ' + e.scrollWidth + ' > ' + e.clientWidth);
  });
  if (box('.top .lead').height > 30) fail('the description is ' + box('.top .lead').height + 'px high');
  if (document.querySelectorAll('.pathchip').length !== 3) fail('the header has ' + document.querySelectorAll('.pathchip').length + ' chips');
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
}, 0); });</script>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+probe, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1440,900"} {
		for _, opts := range [][]browsertest.Option{nil, {browsertest.Dark}} {
			browsertest.Browse(t, 2*time.Second, size, "file://"+file, opts...)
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
	v := r.view(Input{Controls: true, Root: "/home/a/proj"})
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
	probe := `<script>window.EventSource = class { constructor() { window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var swapped = [];
  var watch = new MutationObserver(function (ms) { ms.forEach(function (m) { swapped.push(m.target.dataset.part); }); });
  var parts = Array.from(document.querySelectorAll('[data-part]'));
  if (parts.length < 8 || !document.querySelector('[data-part="ask"] form[data-reply-form]')) return fail('the page draws ' + parts.length + ' parts, or no request');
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
	probe := `<script>window.EventSource = class { constructor() { window.stream = this; } close() {} };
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
	probe := `<script>window.EventSource = class { constructor() { window.stream = this; } close() {} };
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

// A large value's View all opens the value dialog: a tree with its folds,
// its Copy and Expand all, its secrets masked, which a live update leaves
// open and as it was, and Close gives the focus back to the View all drawn
// since. Text shows as text, and a secret's value under a reveal. Without
// the script, each value keeps its Show all.
func TestViewAllOpensTheValueInADialog(t *testing.T) {
	browsertest.Chromium(t)
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {
		"body":        strings.Repeat("a long body of text ", 30),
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
	if !strings.Contains(html, `<details class="dmore dall" data-keep="in:config"><summary>Show all</summary><div class="jt jt-tree"`) ||
		!strings.Contains(html, `<details class="dmore dall" data-keep="in:body"><summary>Show all</summary><pre>`) ||
		!strings.Contains(html, `.dview { display: none`) {
		t.Fatal("a value has no Show all to fall back on without the script")
	}
	changed, err := json.Marshal(u.Parts["details"])
	if err != nil {
		t.Fatal(err)
	}
	probe := `<script>window.EventSource = class { constructor() { window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
function send(html) { window.stream.onmessage({ data: JSON.stringify({ parts: { details: html }, title: 'demo', icon: '', end: '', needs: 0 }) }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var dlg = document.querySelector('dialog[data-value-dialog]');
  var body = dlg.querySelector('[data-value-body]');
  var expand = dlg.querySelector('[data-value-expand]');
  var view = function (k) { return document.querySelector('[data-view-all="' + k + '"]'); };
  var folds = function () { return Array.from(body.querySelectorAll('details.jt-n')); };
  document.querySelector('details#run-details').open = true;
  await wait(50);
  view('in:config').focus();
  view('in:config').click();
  await wait(50);
  var tree = body.querySelector('.jt-tree');
  if (!dlg.open || !tree || !tree.querySelector('.jt-copy')) return fail('View all opened no dialog with a tree and its Copy');
  if (dlg.querySelector('[data-value-name]').textContent !== 'config') return fail('the dialog is not named by the value');
  if (dlg.innerText.includes('s3cret')) return fail('the dialog shows a secret');
  if (expand.hidden || folds().every(function (d) { return d.open; })) return fail('no Expand all, or nothing to expand');
  expand.click();
  await wait(50);
  if (!folds().every(function (d) { return d.open; }) || expand.textContent !== 'Collapse all') return fail('Expand all left a fold closed');
  if (dlg.innerText.includes('s3cret')) return fail('Expand all revealed a secret');
  if (tree.dataset.jt === document.querySelector('[data-keep="in:config"] .jt-tree').dataset.jt) return fail('the dialog\'s tree shares the card\'s tree id');
  send(` + string(changed) + `);
  await wait(50);
  if (!document.querySelector('details#run-details').textContent.includes('last set by build')) return fail('the card was not swapped');
  if (!dlg.open || body.querySelector('.jt-tree') !== tree || !folds().every(function (d) { return d.open; })) return fail('the update closed or reset the dialog');
  if (Array.from(document.querySelectorAll('[data-keep="in:config"] details.jt-n')).every(function (d) { return d.open; })) return fail('Expand all in the dialog opened the card\'s tree');
  dlg.querySelector('[data-value-close]').click();
  await wait(50);
  if (dlg.open) return fail('Close left the dialog open');
  if (document.activeElement !== view('in:config')) return fail('the focus did not go back to View all');
  view('in:body').click();
  await wait(50);
  if (!dlg.open || !body.querySelector('pre') || !body.textContent.includes('a long body of text') || !expand.hidden) return fail('text does not show as text');
  dlg.close();
  view('in:api_key').click();
  await wait(50);
  var sec = body.querySelector('details.vdsec');
  if (!dlg.open || !sec || sec.open || dlg.innerText.includes('s3cret-key')) return fail('a secret shows in the dialog');
  sec.querySelector('summary').click();
  await wait(50);
  if (!dlg.innerText.includes('s3cret-key')) return fail('the reveal shows nothing');
  dlg.close();
  if (!view('in:private_key')) return fail('a long secret text has no View all');
  view('in:private_key').click();
  await wait(50);
  sec = body.querySelector('details.vdsec');
  if (!dlg.open || !sec || sec.open || dlg.innerText.includes('pemsecret') || !sec.querySelector('pre')) return fail('a long secret text does not show as text under a reveal');
  document.body.dataset.test = 'passed';
}, 0); });</script>`
	browseProbe(t, page, probe, 4*time.Second)
}

// The Run details card is closed until a person opens it, here through
// the header's +N chip. With the script it shows View all, not Show all;
// laid out as without the script, it and a Show all opened in it stay
// open as the card is swapped for a new one, as do the folds and reveals
// of a value's tree in it, a reveal left closed stays closed, a card
// closed again stays closed, and the open card fits a phone's width.
func TestTheRunDetailsCardStaysOpenAcrossUpdates(t *testing.T) {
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
	probe := `<script>window.EventSource = class { constructor() { window.stream = this; } close() {} };
function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
function send(html) { window.stream.onmessage({ data: JSON.stringify({ parts: { details: html }, title: 'demo', icon: '', end: '', needs: 0 }) }); }
document.addEventListener('DOMContentLoaded', function () { setTimeout(async function () {
  var fail = function (why) { document.body.dataset.failure = why; };
  var card = function () { return document.querySelector('details#run-details'); };
  var keep = function (k) { return document.querySelector('details[data-keep="' + k + '"]'); };
  if (!card() || card().open) return fail('the card is not drawn closed');
  if (!document.querySelector('.inchip.more') || document.querySelector('.inchip.more').textContent !== '+3') return fail('no +3 chip');
  if (document.querySelector('.inchips').textContent.includes('hunter2')) return fail('a chip shows the secret');
  document.querySelector('.inchip.more').click();
  await wait(50);
  if (!card().open) return fail('+3 did not open the card');
  var shown = function (el) { return !!el && el.getClientRects().length > 0; };
  if (shown(keep('in:body')) || !shown(document.querySelector('[data-view-all="in:body"]'))) return fail('the script shows Show all in place of View all');
  // Show all, as a page without the script shows it, from here on.
  document.documentElement.classList.remove('js');
  keep('in:body').open = true;
  keep('in:config').open = true;
  await wait(50);
  var tree = function () { return keep('in:config').querySelector('.jt-tree'); };
  var jk = function (k) { return Array.from(tree().querySelectorAll('[data-jk]')).filter(function (d) { return d.dataset.jk === k; })[0]; };
  if (!tree() || tree().innerText.includes('s3cret')) return fail('the value is no tree, or shows its secret');
  jk('s/db/token').querySelector('summary').click();
  await wait(50);
  if (!tree().innerText.includes('s3cret')) return fail('Reveal shows nothing');
  jk('f/db').querySelector('summary').click();
  await wait(50);
  var before = card();
  send(` + string(changed) + `);
  await wait(50);
  if (card() === before || !card().textContent.includes('last set by build')) return fail('the card was not swapped');
  if (!card().open) return fail('the card closed as it was swapped');
  if (!keep('in:body').open) return fail('Show all closed as the card was swapped');
  if (keep('in:db_password').open) return fail('a reveal opened');
  if (!keep('in:config').open || jk('f/db').open || !jk('s/db/token').open) return fail('the tree lost a fold a person closed, or a secret they revealed');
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
// a phone's it takes the window less its padding, as it always did. Prose,
// a field's description among it, keeps to about 80 characters a line. Run details' inputs have no column
// of their own for a default: an input left at its default is marked
// default after its value, one given in place of its default has view
// default, which shows it, and a state entry's note is under its value.
func TestThePageAtADesktopsWidthAndAPhones(t *testing.T) {
	browsertest.Chromium(t)
	n := events.DesignState{Name: "n", Schema: map[string]any{"type": "integer"}, Default: 0.0}
	run, w := runOf(demoDesign(n),
		&events.Confirm{Event: "confirm", Inputs: []events.ConfirmInput{{Name: "issue", Default: 1.0, Value: 1.0, Source: "default"},
			{Name: "draft", Default: false, Value: true, Source: "given"}}},
		&events.Closed{Event: "closed", ID: "confirm"},
		running(map[string]map[string]any{"": {"issue": 1.0, "draft": true}}),
		&events.State{Event: "state", Values: map[string]any{"n": 0.0}},
		&events.State{Event: "state", Values: map[string]any{"n": 1.0}, Change: &events.StateChange{Step: "build", Loop: 1, Op: "set", Name: "n"}},
		&events.Question{Event: "question", ID: "q1", Step: "ask", Source: events.SourceAgent, Kind: "text",
			Ask: strings.Repeat("Which of the two ways should the page take, now that it has the whole window to itself? ", 6)})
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
  var sum = $('details.qtxt > summary'), ruler = document.createElement('span');
  if (!sum) return fail('a long question is not folded');
  ruler.style.cssText = 'display:inline-block;white-space:nowrap';
  ruler.textContent = '0'.repeat(80);
  sum.append(ruler);
  var most = box(ruler).width;
  ruler.remove();
  if (box(sum).width > most + 1) fail('the long question\'s summary runs ' + box(sum).width + 'px wide, past 80ch, ' + most + 'px');
  var fld = document.createElement('label'), desc = document.createElement('small');
  fld.className = 'fld';
  desc.textContent = sum.textContent;
  fld.append(desc);
  $('.panel').append(fld);
  if (box(desc).width > most + 1) fail('a field\'s description runs ' + box(desc).width + 'px wide, past 80ch, ' + most + 'px');
  fld.remove();
  $('details#run-details').open = true;
  await wait(50);
  var rows = Array.from(document.querySelectorAll('.dtab tr'));
  if (rows.length !== 3 || rows.some(function (r) { return r.cells.length !== 2; })) return fail('the card\'s rows have ' + rows.map(function (r) { return r.cells.length; }) + ' cells');
  var row = function (name) { return rows.filter(function (r) { return r.querySelector('.dname').textContent === name; })[0]; };
  var tag = row('issue').querySelector('.dtag');
  if (!tag || tag.textContent !== 'default' || box(tag).left < box(row('issue').querySelector('.dv')).right) return fail('issue has no default marker after its value');
  if (row('draft').querySelector('.dtag')) return fail('a given value is marked default');
  var def = row('draft').querySelector('details.ddef');
  if (!def || def.querySelector('summary').textContent !== 'view default' || def.open) return fail('draft has no closed view default');
  def.querySelector('summary').click();
  await wait(50);
  if (!def.open || def.querySelector('pre').innerText !== 'false') return fail('view default shows ' + def.innerText);
  var note = row('n').querySelector('.dsub');
  if (!note || note.textContent !== '1 change · last set by build' || box(note).top < box(row('n').querySelector('.dv')).bottom - 1) return fail('the state note is not under its value');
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
