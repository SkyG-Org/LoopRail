// The simple page's script. The server renders the page, and each change
// of the run as the HTML of the parts it changed: this swaps those parts
// in, counts the clocks on and sets the run's title through the reply
// route; looprail.theme draws the Theme dialog. A part's first change
// that draws it as the server drew it in the page leaves it as it is.
// The header's path chips copy their paths as looprail.chips says, and the
// header is drawn anew once a chip's "copied" ends, with the tip under
// the chip the pointer is on. The Run details card and its folds stay open
// or closed as a person left them
// while their part is swapped, and each value's chip opens the value viewer
// of looprail.json, which is in no part. The focus and the scroll inside a
// part stay where they were, but for a Steps panel drawn for another pin,
// which starts at its top. A press on a stop pins it in the page, with no
// reload: the address takes its pin, the view stream follows the new
// address, and the focus moves to the Steps panel's heading once the
// stream's first change draws it, or back to the stop once the panel
// closes. The panel's times are written in the viewer's own time. Show log
// reads a step's whole output.log through the content route, as
// looprail.content names it. The header says whether the page hears the
// run; Follow live off holds the run's changes until it is on again; a
// click on the title, or its pencil, opens a field that sets the run's
// title, which the header's changes wait for. A press on a stop keeps the
// header's open sections in the address.
//
// What a person answers or does is not this script's: the Expert page's
// scripts, which the page carries, draw it from the run's events, in no
// part, so a change swapped in leaves it as it was, with what a person
// typed. They draw the "needs you" rows in #requests and the request,
// failure and migrate modals they open, which the Steps panel's row of a
// pinned step's request opens too; the run's Pause and Stop…, with its
// modal; the Outputs modal once the run ended; and the Ask Operator view.
// The operator's control, Ask Operator, shows that view in place of the
// run, as the address's #operator says, and its badge counts the updates
// new to this browser, which the view, once shown, counts as seen. While
// the view shows, the control reads Close Operator, which returns to the
// mode the view was opened from as looprail.opctl.closeTo says, and the
// selector's Simple shows the run and its Expert, Setup and State open
// the Expert page at those views.

type PartName = 'head' | 'ident' | 'state' | 'slots' | 'runclock' | 'inputs' | 'now' | 'op' | 'views' | 'time' | 'gen' | 'stack' | 'detail' | 'details' | 'end';

// Update is one change of the page, as simple.Update sends it.
interface Update {
  parts: Record<PartName, string>;
  title: string;
  icon: string;
  end: Std.End | '';
  needs: number;
  asking?: string;
}

// ReplyResult is what the reply route answers a post with.
interface ReplyResult {
  ok?: boolean;
  error?: string;
}

type TitlePost = { reply: 'title'; title: string };

const shown: Partial<Record<PartName, string>> = {};
const held: Partial<Record<PartName, string>> = {};
// drawn is each part as the server drew it in the page, as canon writes
// it, until its first change comes: a first change that draws it the same
// leaves it as it is.
const drawn: Partial<Record<PartName, string>> = {};
let needs = -1;
// asking is what the page last announced the run asks: a startup request
// that replaces another keeps needs as it was, so a change of these words
// is announced too.
let asking = '';
// opened is whether each <details data-keep> a person opened or closed is
// open, by its data-keep: the server draws them closed.
const opened: Record<string, boolean> = {};
// stream is the view stream the page follows, and focusTo where the focus
// goes once the next change is drawn: the Steps panel's heading, or the
// stop of a loop path.
let stream: EventSource | null = null;
let focusTo: { panel: true } | { loop: string } | null = null;
// drawnFor is the pin the Steps panel's part was drawn for: a panel drawn
// for another pin starts at its top, not where a person left the last.
let drawnFor = pinOf();
// logs holds each output.log a person read, by step and item, as its text
// or as null when there is none, so a redrawn panel shows it again.
const logs = new Map<string, string | null>();

// tipOpen says a click or a tap opened the estimate's tip, and tipHush that
// Escape hid it while the pointer or the focus stays on the estimate. Both
// outlive a redraw of the time part, and end when it is drawn with no tip.
let tipOpen = false;
let tipHush = false;

// redrawing says a part is being drawn again, so the focus it loses with
// its old nodes is no person's leaving the estimate.
let redrawing = false;

// keepOpen opens or closes each <details data-keep> in el, and the
// estimate's tip, as a person left it.
function keepOpen(el: HTMLElement): void {
  el.querySelectorAll<HTMLDetailsElement>('details[data-keep]').forEach((d) => {
    const open = opened[d.dataset.keep ?? ''];
    if (open !== undefined && d.open !== open) d.open = open;
  });
  if (el.dataset.part !== 'time') return;
  const tips = el.querySelectorAll<HTMLElement>('[data-eta-tip]');
  if (tips.length === 0) tipOpen = tipHush = false;
  tips.forEach(drawTip);
}

// drawTip puts the tip's open and hush state on the estimate b.
function drawTip(b: HTMLElement): void {
  b.setAttribute('aria-expanded', String(tipOpen));
  const wrap = b.closest<HTMLElement>('.etawrap');
  if (wrap && tipHush) wrap.dataset.hush = '';
  else if (wrap) delete wrap.dataset.hush;
}

// showTip opens or closes the estimate's tip. Escape, hush, hides it even
// while the pointer is on the estimate or it has the focus, until either
// leaves it.
function showTip(open: boolean, hush = false): void {
  tipOpen = open;
  tipHush = hush;
  document.querySelectorAll<HTMLElement>('[data-eta-tip]').forEach(drawTip);
}

// unhush lets the tip show again once the pointer or the focus left the
// estimate that Escape hid it on.
function unhush(e: Event): void {
  if (!tipHush || redrawing) return;
  const t = e.target instanceof Node ? e.target : null;
  document.querySelectorAll<HTMLElement>('.etawrap[data-hush]').forEach((w) => {
    if (e.type === 'focusout' || !t || !w.contains(t)) {
      delete w.dataset.hush;
      tipHush = false;
    }
  });
}

// toggled notes what a person opened or closed. A toggle event does not
// bubble, so the page hears it as it goes down.
function toggled(e: Event): void {
  const d = e.target;
  if (d instanceof HTMLDetailsElement && d.dataset.keep) opened[d.dataset.keep] = d.open;
}

function part(name: PartName): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-part="' + name + '"]');
}

// Mark finds an element again in its part drawn anew: the elements the
// selector sel matches in the part, and which of them it is.
interface Mark {
  sel: string;
  i: number;
}

// attr is a selector's test that attribute name is value.
function attr(name: string, value: string): string {
  return '[' + name + '="' + CSS.escape(value) + '"]';
}

// markOf is the mark of el in root: by what names it, its id, its chip,
// its log button, its entry of the selector of the views, its link or its
// fold, else by its tag and first class.
function markOf(el: HTMLElement, root: HTMLElement): Mark {
  const tag = el.tagName.toLowerCase();
  const keep = el.parentElement instanceof HTMLDetailsElement ? el.parentElement.dataset.keep : undefined;
  let sel = tag + (el.classList.length > 0 ? '.' + CSS.escape(el.classList[0]) : '');
  if (el.id) sel = tag + attr('id', el.id);
  else if (el.dataset.chip) sel = tag + attr('data-chip', el.dataset.chip);
  else if (el.dataset.log !== undefined) sel = tag + '[data-log]' + attr('data-step', el.dataset.step ?? '') + attr('data-item', el.dataset.item ?? '');
  else if (el.dataset.to) sel = tag + attr('data-to', el.dataset.to);
  else if (el instanceof HTMLAnchorElement && el.getAttribute('href')) sel = tag + attr('href', el.getAttribute('href') ?? '');
  else if (tag === 'summary' && keep) sel = 'details' + attr('data-keep', keep) + ' > summary';
  return { sel, i: Array.from(root.querySelectorAll(sel)).indexOf(el) };
}

function found(root: HTMLElement, m: Mark): HTMLElement | null {
  const el = root.querySelectorAll(m.sel)[m.i];
  return el instanceof HTMLElement ? el : null;
}

// scrollers are the boxes of a part that scroll on their own.
const scrollers = '.steps, .lv-feed, .lv-block, .hrail, .tablewrap, .jt-tree';

// Kept is where a person was in a part: the element with the focus, and
// how far each box was scrolled, and whether a feed was at its end.
interface Kept {
  focus: Mark | null;
  scrolls: { at: Mark; top: number; left: number; end: boolean }[];
}

function keepPlace(el: HTMLElement): Kept {
  const a = document.activeElement;
  const focus = a instanceof HTMLElement && a !== el && el.contains(a) ? markOf(a, el) : null;
  const scrolls: Kept['scrolls'] = [];
  el.querySelectorAll<HTMLElement>(scrollers).forEach((s) => {
    const end = s.scrollHeight > s.clientHeight && s.scrollTop + s.clientHeight >= s.scrollHeight - 2;
    if (s.scrollTop > 0 || s.scrollLeft > 0) scrolls.push({ at: markOf(s, el), top: s.scrollTop, left: s.scrollLeft, end: end && s.matches('.lv-feed') });
  });
  return { focus, scrolls };
}

// restorePlace puts a person back where they were in a part drawn anew: a
// feed they read to its end stays at its end as lines come.
function restorePlace(el: HTMLElement, k: Kept): void {
  k.scrolls.forEach((s) => {
    const box = found(el, s.at);
    if (!box) return;
    box.scrollTop = s.end ? box.scrollHeight : s.top;
    box.scrollLeft = s.left;
  });
  if (k.focus) found(el, k.focus)?.focus({ preventScroll: true });
}

// canon is html as the browser reads and writes it back, with the time of
// each running clock left out, as a change leaves it out: so the page the
// server drew and a change that draws it the same read alike.
function canon(html: string): string {
  const t = document.createElement('template');
  looprail.markup.put(t, html);
  t.content.querySelectorAll('time.tk[data-since]').forEach((c) => {
    c.textContent = '';
  });
  return t.innerHTML;
}

// keepDrawn notes each part as the server drew it, before the page's
// script writes a clock, a time or a badge in it.
function keepDrawn(): void {
  document.querySelectorAll<HTMLElement>('[data-part]').forEach((el) => {
    drawn[el.dataset.part as PartName] = canon(el.innerHTML);
  });
}

function swap(name: PartName, html: string): void {
  const el = part(name);
  // A page drawn before the run had an operator has no place for it.
  if (!el) {
    if (html) location.reload();
    return;
  }
  if (shown[name] === html) return;
  // A chip that flashes "copied" keeps it, and what a screen reader hears,
  // until the flash ends: the header is drawn then.
  if (name === 'head' && looprail.chips.flashing(el)) {
    held[name] = html;
    return;
  }
  delete held[name];
  shown[name] = html;
  // The first change of a part the server drew the same leaves it as it
  // is, and where a person was in it.
  const first = drawn[name];
  delete drawn[name];
  if (first !== undefined && first === canon(html)) return;
  // The focus and the scroll stay where a person left them as the part is
  // drawn again.
  const kept = keepPlace(el);
  // The Steps panel of another pin keeps nothing of the last one's place.
  const samePanel = name !== 'detail' || drawnFor === pinOf();
  if (name === 'detail') drawnFor = pinOf();
  const tree = looprail.json.held(el);
  redrawing = true;
  looprail.markup.put(el, html);
  redrawing = false;
  keepOpen(el);
  looprail.json.restore(el);
  if (name === 'detail') {
    showLogs(el);
    stamps(el);
  }
  if (samePanel) restorePlace(el, kept);
  // The tip stays under the chip the pointer is on, or that has the focus.
  if (name === 'head') looprail.chips.resync(el);
  // The chevron of Slots & totals shows once there is a limit slot or a
  // total, as on the Expert page.
  if (name === 'slots') {
    const fold = document.querySelector<HTMLElement>('.fold[data-fold="slots"]');
    if (fold) fold.hidden = !el.querySelector('.runmeters, .runstats');
  }
  tree(el);
  if (name === 'op') paintOperator();
  // The selector's entries carry the open sections, and the one current.
  if (name === 'views') looprail.header.paint();
  // The server leaves a running clock's time out of a part: write it now.
  tick();
}

// following says the page follows the run live, as Follow live says, and
// pending is the latest change it holds back while it does not.
let following = true;
let pending: Update | null = null;

function apply(u: Update): void {
  if (!following) {
    pending = u;
    return;
  }
  pending = null;
  // The title a person is writing keeps its field until they leave it.
  if (titling && u.parts.head !== undefined) held.head = u.parts.head;
  (Object.keys(u.parts) as PartName[]).forEach((name) => {
    if (name !== 'head' || !titling) swap(name, u.parts[name]);
  });
  connection(u.end ? 'Run ended' : 'Connected', true);
  document.title = u.title;
  const icon = document.querySelector<HTMLLinkElement>('link[data-favicon]');
  if (icon && icon.href !== u.icon) icon.href = u.icon;
  if (u.end) document.body.dataset.end = u.end;
  else delete document.body.dataset.end;
  const words = u.asking ?? '';
  if (needs >= 0 && u.needs > 0 && (u.needs > needs || (words !== '' && words !== asking))) {
    announce('Needs you' + (words ? ': ' + words : ''));
  }
  needs = u.needs;
  asking = words;
  moveFocus();
}

// pinOf is the pin of the page's address, '' for none.
function pinOf(): string {
  return new URLSearchParams(location.search).get('pin') ?? '';
}

// stamps writes each time in el in the viewer's own time, as the Expert
// page does: the server writes it in UTC.
function stamps(el: HTMLElement): void {
  el.querySelectorAll<HTMLTimeElement>('time[data-at]').forEach((t) => {
    const text = looprail.format.dayTime(t.dateTime);
    if (text) t.textContent = text;
  });
}

// moveFocus moves the focus where a press on a stop, or on Close, asked
// it to go, once the page draws the first change of the stream that
// follows the press. A pin that draws no panel moves it nowhere.
function moveFocus(): void {
  const to = focusTo;
  if (!to) return;
  focusTo = null;
  if ('panel' in to) {
    const h = document.querySelector<HTMLElement>('#steps-h');
    if (!h) return;
    h.focus();
    announce('Steps of ' + (document.querySelector('#steps .ttl')?.textContent ?? '') + ' open');
    return;
  }
  const stop = Array.from(document.querySelectorAll<HTMLElement>('[data-part="stack"] [data-loop]')).find((e) => e.dataset.loop === to.loop);
  stop?.focus();
  announce('Steps closed');
}

// pin follows the address of a link that pins a stop or unpins it,
// without a reload; false when the page cannot change its address, and
// the link is followed as it is.
function pin(a: HTMLAnchorElement): boolean {
  const before = new URLSearchParams(location.search).get('pin') ?? '';
  try {
    // A pin link changes the page's query alone, and the path stays the page's own.
    // The header's open sections stay open.
    const to = new URL(a.href).search;
    history.pushState(null, '', location.pathname + looprail.header.withOpen(to, looprail.header.opened(location.search)));
  } catch {
    return false;
  }
  focusTo = a.dataset.unpin !== undefined ? { loop: before } : { panel: true };
  showOperator(false);
  follow();
  return true;
}

function logKey(b: HTMLElement): string {
  return (b.dataset.step ?? '') + '|' + (b.dataset.item ?? '');
}

// showLog shows the output.log read for the Show log button b, or that
// there is none.
function showLog(b: HTMLElement, text: string | null): void {
  const pre = b.parentElement?.querySelector<HTMLElement>('[data-log-text]');
  if (!pre) return;
  pre.textContent = text === null ? 'no log for this step' : text || 'The output.log is empty.';
  pre.hidden = false;
  b.hidden = true;
}

// showLogs shows again each output.log read in el, as it is redrawn.
function showLogs(el: HTMLElement): void {
  el.querySelectorAll<HTMLElement>('[data-log]').forEach((b) => {
    const k = logKey(b);
    if (logs.has(k)) showLog(b, logs.get(k) ?? null);
  });
}

// readLog reads the output.log the Show log button b names: a log the
// run names no more, as one of a session before a resume, is none. The
// route leaves an empty log's output out of its reply, so a reply that
// reads with no output is an empty log.
async function readLog(b: HTMLButtonElement): Promise<void> {
  b.disabled = true;
  b.textContent = 'Reading the log…';
  let text: string | null = null;
  try {
    const res = await fetch(looprail.content.output(b.dataset.step ?? '', b.dataset.item));
    const body = (await res.json()) as { output?: string };
    text = res.ok ? (typeof body.output === 'string' ? body.output : '') : null;
  } catch {
    text = null;
  }
  logs.set(logKey(b), text);
  // The panel may have been drawn again while the log was read.
  const now = Array.from(document.querySelectorAll<HTMLElement>('[data-log]')).find((e) => logKey(e) === logKey(b));
  if (now) showLog(now, text);
}

function announce(text: string): void {
  const live = document.querySelector<HTMLElement>('[data-live]');
  if (live) live.textContent = text;
}

// releaseHeld swaps in the header held back while a chip of it flashed.
function releaseHeld(): void {
  const head = part('head');
  if (held.head !== undefined && head && !looprail.chips.flashing(head) && !titling) swap('head', held.head);
}

// tick counts each running clock on: its base, at the time it counts from,
// plus the time since.
function tick(): void {
  document.querySelectorAll<HTMLElement>('time.tk[data-since]').forEach((t) => {
    const since = Date.parse(t.dataset.since ?? '');
    const base = Number(t.dataset.base ?? '0');
    if (Number.isNaN(since)) return;
    const seconds = base + (Date.now() - since) / 1000;
    const text = t.dataset.words === undefined ? looprail.format.stopwatch(seconds) : words(seconds);
    if (t.dataset.drawn === text) return;
    t.dataset.drawn = text;
    if (t.dataset.big === undefined) {
      t.textContent = text;
      return;
    }
    // A fact's large value draws its units small.
    t.replaceChildren(
      ...text.split(/(\d+)/).filter((p) => p.trim() !== '').map((p) => {
        if (/^\d+$/.test(p)) return document.createTextNode(p);
        const u = document.createElement('span');
        u.className = 'u';
        u.textContent = p.trim();
        return u;
      }),
    );
  });
  hushed();
}

// words is a duration of seconds in words, as the Gen view writes it: 45 s,
// 7 min 05 s, 12 min, 1 h 05 min.
function words(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  const pad = (n: number) => (n < 10 ? '0' : '') + n;
  if (s < 60) return s + ' s';
  if (s < 600) return s % 60 === 0 ? s / 60 + ' min' : Math.floor(s / 60) + ' min ' + pad(s % 60) + ' s';
  if (s < 3600) return Math.floor((s + 30) / 60) + ' min';
  return Math.floor(s / 3600) + ' h ' + pad(Math.floor(s / 60) % 60) + ' min';
}

// hushKey is where this browser keeps the stall rows a person chose to
// keep waiting on, each until when, and hushFor how long.
const hushKey = 'looprail.gen.hush';
const hushFor = 5 * 60 * 1000;

function hushes(): Record<string, number> {
  try {
    return JSON.parse(localStorage.getItem(hushKey) ?? '{}') as Record<string, number>;
  } catch {
    return {};
  }
}

// hushed hides each stall row of the Gen view a person chose to keep
// waiting on, while that lasts.
function hushed(): void {
  const h = hushes();
  document.querySelectorAll<HTMLElement>('[data-hush]').forEach((row) => {
    const hide = (h[row.dataset.hush ?? ''] ?? 0) > Date.now();
    if (row.hidden !== hide) row.hidden = hide;
  });
}

// hush keeps waiting on the stall row key for hushFor in this browser.
function hush(key: string): void {
  const h = hushes();
  const now = Date.now();
  for (const k of Object.keys(h)) if ((h[k] ?? 0) < now) delete h[k];
  h[key] = now + hushFor;
  try {
    localStorage.setItem(hushKey, JSON.stringify(h));
  } catch {
    // A browser that keeps nothing hides the row until the page reloads.
  }
  hushed();
  document.querySelectorAll<HTMLElement>('[data-hush]').forEach((row) => {
    if (row.dataset.hush === key) row.hidden = true;
  });
}

// follow follows the view stream of the page's address, in place of the
// one it followed.
function follow(): void {
  stream?.close();
  const src = new EventSource('view' + location.search);
  stream = src;
  src.onmessage = (e: MessageEvent<string>) => apply(JSON.parse(e.data) as Update);
  src.onerror = () => {
    if (document.body.dataset.end) connection('Run ended · looprail stopped', false);
    else connection('Disconnected · reconnecting', false);
  };
}

// connection says in the run bar whether the page hears the run.
function connection(words: string, on: boolean): void {
  const conn = document.querySelector<HTMLElement>('[data-conn]');
  if (!conn) return;
  if (conn.textContent !== words) conn.textContent = words;
  conn.dataset.connected = on ? 'yes' : 'no';
}

// titling is whether a person writes the run's title in the header's
// field, which the header's changes wait for.
let titling = false;

// retitle opens the field that sets the run's title, in place of the
// title, with the title in it.
function retitle(): void {
  const head = part('head');
  const shown = head?.querySelector<HTMLElement>('.runtitle');
  if (!head || !shown || titling) return;
  titling = true;
  const form = document.createElement('form');
  form.className = 'titleedit';
  const field = document.createElement('input');
  field.className = 'titlefield';
  field.name = 'title';
  field.maxLength = 80;
  field.autocomplete = 'off';
  field.placeholder = 'A few words on what this run is doing';
  field.setAttribute('aria-label', "The run's title");
  field.value = shown.classList.contains('untitled') ? '' : (shown.textContent ?? '');
  const note = document.createElement('span');
  note.className = 'titlenote';
  note.hidden = true;
  form.append(field, note);
  shown.closest('.titlewrap')?.after(form);
  shown.closest('.titlewrap')?.setAttribute('hidden', '');
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    void saveTitle(form, field, note);
  });
  field.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    closeTitle();
  });
  field.focus();
  field.select();
}

async function saveTitle(form: HTMLFormElement, field: HTMLInputElement, note: HTMLElement): Promise<void> {
  field.disabled = true;
  const r = await post({ reply: 'title', title: field.value.trim() });
  field.disabled = false;
  if (r.ok) {
    closeTitle();
    return;
  }
  note.textContent = r.error ?? 'The run did not take the title.';
  note.hidden = false;
  if (form.isConnected) field.focus();
}

// closeTitle closes the title's field, and draws the header as it stands.
function closeTitle(): void {
  titling = false;
  const head = part('head');
  head?.querySelector('form.titleedit')?.remove();
  head?.querySelector('.titlewrap')?.removeAttribute('hidden');
  head?.querySelector<HTMLElement>('[data-retitle]')?.focus();
  if (held.head !== undefined) swap('head', held.head);
}

async function post(body: TitlePost): Promise<ReplyResult> {
  try {
    const res = await fetch('reply', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    return (await res.json()) as ReplyResult;
  } catch (e) {
    return { error: 'The page could not reach looprail: ' + String(e) };
  }
}

// operatorShown says the page shows the Ask Operator view, as the
// address's #operator says.
function operatorShown(): boolean {
  return document.body.dataset.mode === 'operator';
}

// paintOperator says on the operator's control and the selector of the views
// whether the view shows, and counts on the control's badge the updates
// new to this browser, of which what the view shows is seen.
function paintOperator(): void {
  looprail.opctl.paint(operatorShown());
}

// ranHere says the page showed its run since it loaded, so Close Operator
// returns to it; a page loaded at #operator did not.
let ranHere = false;

// closeOperator leaves the Operator view for the mode it was opened from,
// as looprail.opctl.closeTo says: the run in this page, or the Expert page.
function closeOperator(): void {
  const to = looprail.opctl.closeTo(ranHere ? 'simple' : null, looprail.opctl.lastUsed(), 'simple');
  const expert = looprail.opctl.switchLink('expert');
  if (to === 'expert' && expert) location.assign(expert.href);
  else showOperator(false, true);
}

// showOperator shows the Ask Operator view in place of the run, or the run
// again, and keeps the address's #operator to match. A run with no
// operator has no view to show. The run shown makes Simple the mode last
// used.
function showOperator(on: boolean, focus = false): void {
  if (on && !document.querySelector('[data-op-open]')) on = false;
  if (!on) {
    ranHere = true;
    looprail.opctl.used('simple');
  }
  if (on === operatorShown()) return;
  if (on) document.body.dataset.mode = 'operator';
  else delete document.body.dataset.mode;
  const hash = on ? '#operator' : '';
  if (location.hash !== hash) {
    try {
      history.replaceState(history.state, '', location.pathname + location.search + hash);
    } catch {
      // the address keeps its hash
    }
  }
  paintOperator();
  if (!focus) return;
  if (on) {
    const h = document.querySelector<HTMLElement>('.opview .lop-head');
    if (h) {
      h.tabIndex = -1;
      h.focus();
    }
    announce("The operator's view open");
  } else {
    document.querySelector<HTMLElement>('[data-op-open]')?.focus();
    announce('Back to the run');
  }
}

function start(): void {
  document.documentElement.classList.add('js');
  keepDrawn();
  looprail.chips.wire(releaseHeld);
  document.addEventListener('focusout', () => setTimeout(releaseHeld));
  document.addEventListener('toggle', toggled, true);
  document.addEventListener('click', (e: MouseEvent) => {
    const t = e.target instanceof Element ? e.target : null;
    if (t?.closest('[data-retitle]')) retitle();
    if (t?.closest('[data-op-open]')) {
      if (operatorShown()) closeOperator();
      else showOperator(true, true);
    }
    // The selector's Simple, or Gen on the Gen view, is this page: from the
    // Operator view it shows the run, and else it stays as it is.
    const self = document.body.dataset.view === 'gen' ? 'gen' : 'simple';
    if (t?.closest('header.top .pageswitch a[data-to="' + self + '"]') && looprail.header.plain(e)) {
      e.preventDefault();
      showOperator(false, true);
    }
    const wait = t?.closest<HTMLButtonElement>('button[data-hush-for]');
    if (wait) hush(wait.dataset.hushFor ?? '');
    const log = t?.closest<HTMLButtonElement>('button[data-log]');
    if (log) void readLog(log);
    const a = t?.closest<HTMLAnchorElement>('a[data-pin]');
    if (a && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && pin(a)) e.preventDefault();
    // The Now strip's "needs you" leads to the rows, out of the
    // operator's view.
    if (t?.closest('a.needs')) showOperator(false);
    // A click or a tap on the estimate opens or closes its tip, and one
    // outside the tip closes it.
    const eta = t?.closest<HTMLElement>('[data-eta-tip]');
    if (eta) showTip(eta.getAttribute('aria-expanded') !== 'true');
    else if (tipOpen && !t?.closest('.etatip')) showTip(false);
  });
  document.addEventListener('mouseover', unhush);
  document.addEventListener('focusout', unhush);
  document.addEventListener('keydown', (e: KeyboardEvent) => {
    const t = e.target instanceof HTMLElement ? e.target : null;
    if (e.key === 'Escape' && (tipOpen || document.querySelector('.etawrap:hover, .etatrig:focus-visible'))) showTip(false, true);
    if (t?.matches('.runtitle[data-retitle]') && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault();
      retitle();
    }
  });
  // Follow live off holds the run's changes, until it is on again.
  document.querySelector<HTMLInputElement>('[data-follow]')?.addEventListener('change', (e) => {
    following = (e.target as HTMLInputElement).checked;
    if (following && pending) apply(pending);
  });
  window.addEventListener('popstate', () => follow());
  window.addEventListener('hashchange', () => showOperator(location.hash === '#operator'));
  setInterval(tick, 1000);
  tick();
  stamps(document.body);
  showOperator(location.hash === '#operator');
  paintOperator();
  follow();
}

start();
