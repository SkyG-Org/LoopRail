// The simple page's script. The server renders the page, and each change
// of the run as the HTML of the parts it changed: this swaps those parts
// in, counts the clocks on, posts what a person answers and does through
// the reply route, and keeps the theme. A part's first change that draws
// it as the server drew it in the page leaves it as it is. The header's
// path chips copy their paths as looprail.chips says, and the header is
// drawn anew once a chip's "copied" ends, with the tip under the chip the
// pointer is on. The Run details card, its Show all and its
// reveals stay open or closed as a person left them while their part is
// swapped. With the script, a value's Show all gives way to View all, which
// opens a copy of the value's tree or text in the value dialog, with its
// folds, its Copy and Expand all, and a secret's under a reveal; the dialog
// is in no part, so a change swapped in leaves it open and as it was. The
// focus and the scroll inside a part stay where they
// were, but for a Steps panel drawn for another pin, which starts at its
// top. A press on a stop pins it in the page, with no reload: the address
// takes its pin, the view stream follows the new address, and the focus
// moves to the Steps panel's heading once the stream's first change draws
// it, or back to the stop once the panel closes. The panel's times are
// written in the viewer's own time. Show log reads a step's whole
// output.log through the content route, as looprail.content names it.
// The operator's control opens its briefing sheet, whose badge counts the
// updates new to this browser, and whose Ask puts a question to the
// operator and shows its answer. The header says whether the page hears
// the run; Follow live off holds the run's changes until it is on again;
// a click on the title, or its pencil, opens a field that sets the run's
// title, which the header's changes wait for. A press on a stop keeps the
// header's open sections in the address. It never builds the page from the
// run's events.

type PartName = 'head' | 'ident' | 'state' | 'slots' | 'runclock' | 'inputs' | 'now' | 'ctl' | 'op' | 'sheet' | 'ask' | 'time' | 'stack' | 'detail' | 'details' | 'end';

// Update is one change of the page, as web2.Update sends it.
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
  answer?: string;
  errors?: { field: string; msg: string }[];
}

type Answer =
  | { action: string; text?: string }
  | { text: string }
  | { values: unknown }
  | { continue: boolean }
  | { confirm: { start: boolean; inputs?: Record<string, string> } }
  | { migrate: { update: boolean } }
  | { cancel: true };

type AnswerPost = { reply: 'answer'; id: Std.Question['id'] } & Answer;
type ControlPost = { reply: 'control'; action: Std.Control };
type OperatorPost = { reply: 'operator'; operator: 'ask'; question: string } | { reply: 'operator'; operator: 'stop'; id: string };
type TitlePost = { reply: 'title'; title: string };

const shown: Partial<Record<PartName, string>> = {};
const held: Partial<Record<PartName, string>> = {};
// drawn is each part as the server drew it in the page, as canon writes
// it, until its first change comes: a first change that draws it the same
// leaves it as it is.
const drawn: Partial<Record<PartName, string>> = {};
let needs = -1;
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

// openDetails opens the Run details card, for its +N chip in the header.
function openDetails(): void {
  const card = document.querySelector<HTMLDetailsElement>('details#run-details');
  if (!card) return;
  card.open = true;
  opened[card.dataset.keep ?? ''] = true;
}

// viewedFrom is the data-view-all of the View all that opened the value
// dialog, so the focus goes back to it, though a change drew it again.
let viewedFrom = '';

function valueDialog(): { dlg: HTMLDialogElement; body: HTMLElement; name: HTMLElement; expand: HTMLButtonElement } | null {
  const dlg = document.querySelector<HTMLDialogElement>('[data-value-dialog]');
  const body = dlg?.querySelector<HTMLElement>('[data-value-body]');
  const name = dlg?.querySelector<HTMLElement>('[data-value-name]');
  const expand = dlg?.querySelector<HTMLButtonElement>('[data-value-expand]');
  return dlg && body && name && expand ? { dlg, body, name, expand } : null;
}

// views counts the openings of the value dialog, so each names its trees
// anew.
let views = 0;

// ownTrees draws each tree under into again, as the server drew it, with
// an id of its own: what a person opens, reveals or shows more of in the
// value dialog then stays out of the card's tree, which the card's next
// swap would draw again with it, and each opening starts as the server
// drew the value.
function ownTrees(into: HTMLElement): void {
  views++;
  into.querySelectorAll<HTMLElement>('.jt-tree').forEach((t) => {
    const d = t.dataset;
    const o: looprail.json.Opts = { id: 'view' + views + '|' + (d.jt ?? '') };
    if (d.name !== undefined) o.name = d.name;
    if (d.open !== undefined) o.open = +d.open;
    if (d.more !== undefined) o.more = +d.more;
    if (d.copy === '0') o.copy = false;
    t.replaceWith(looprail.json.view(looprail.json.parse(d.v ?? 'null'), o));
  });
}

// viewAll opens the value dialog on the whole value of the View all button
// b: a copy of the tree or the text the server drew in its row's Show all
// or reveal, so the tree keeps its folds, its Copy and its masked secrets,
// under ids of its own. A secret's value stays under a reveal of its own.
function viewAll(b: HTMLElement): void {
  const v = valueDialog();
  const keep = b.dataset.viewAll ?? '';
  const from = b.parentElement?.querySelector<HTMLDetailsElement>('details' + attr('data-keep', keep));
  if (!v || !from) return;
  const kids = Array.from(from.children)
    .filter((c) => c.tagName !== 'SUMMARY')
    .map((c) => c.cloneNode(true));
  v.body.replaceChildren();
  let into: HTMLElement = v.body;
  if (b.dataset.secret !== undefined) {
    const sec = document.createElement('details');
    sec.className = 'vdsec';
    const sum = document.createElement('summary');
    const mask = document.createElement('span');
    mask.className = 'dmask';
    mask.textContent = looprail.values.mask;
    sum.append(mask, 'reveal');
    sec.append(sum);
    v.body.append(sec);
    into = sec;
  }
  into.append(...kids);
  ownTrees(v.body);
  v.name.textContent = b.dataset.name ?? '';
  v.expand.hidden = !v.body.querySelector('details.jt-n');
  v.expand.textContent = 'Expand all';
  viewedFrom = keep;
  if (!v.dlg.open) v.dlg.showModal();
}

// expandAll opens every fold of the value dialog's tree, or closes all
// but its root once they are open.
function expandAll(): void {
  const v = valueDialog();
  if (!v) return;
  const open = v.expand.textContent === 'Expand all';
  v.body.querySelectorAll<HTMLDetailsElement>('details.jt-n').forEach((d) => {
    if (open || !d.parentElement?.classList.contains('jt-tree')) d.open = open;
  });
  v.expand.textContent = open ? 'Collapse all' : 'Expand all';
}

// valueClosed gives the focus back to the View all that opened the value
// dialog, or to the one drawn in its place since.
function valueClosed(): void {
  const v = valueDialog();
  const a = document.activeElement;
  if (!v || v.dlg.open) return;
  if (!(a instanceof HTMLElement) || a === document.body || !a.isConnected || v.dlg.contains(a)) {
    document.querySelector<HTMLElement>('[data-view-all]' + attr('data-view-all', viewedFrom))?.focus();
  }
}

function part(name: PartName): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-part="' + name + '"]');
}

// questionOf is the id of the request an ask part's HTML answers.
function questionOf(html: string): string {
  const m = /data-id="([^"]*)"/.exec(html);
  return m ? m[1] : '';
}

// busy says a person is answering in el: it holds the focus or what they
// typed, so a change that leaves the same request open waits.
function busy(el: HTMLElement): boolean {
  if (el.contains(document.activeElement) && document.activeElement !== document.body) return true;
  return el.querySelector('form[data-dirty]') !== null;
}

// answering says a person answers a request in el: one of its reply forms
// holds the focus, or what they typed. The open sheet always holds the
// focus, so only a reply form's counts; its Ask form is carried over as
// the sheet is drawn again, so a turn's Stop and a new card show at once.
function answering(el: HTMLElement): boolean {
  const a = document.activeElement;
  if (a instanceof HTMLElement && el.contains(a) && a.closest('form[data-reply-form]')) return true;
  return el.querySelector('form[data-reply-form][data-dirty]') !== null;
}

// replyIDs are the ids of the requests the reply forms under root answer.
function replyIDs(root: ParentNode): string[] {
  return Array.from(root.querySelectorAll<HTMLFormElement>('form[data-reply-form]')).map((f) => f.dataset.id ?? '');
}

// closes says html leaves out a request a reply form in el answers: it was
// answered elsewhere, or withdrawn.
function closes(el: HTMLElement, html: string): boolean {
  const t = document.createElement('template');
  t.innerHTML = html;
  const open = new Set(replyIDs(t.content));
  return replyIDs(el).some((id) => !open.has(id));
}

// Draft is what a person typed in a reply form: each named field's value,
// and whether it is checked, by its name and its place among those of the
// name.
type Draft = { name: string; i: number; value: string; checked: boolean }[];

function controls(form: HTMLFormElement): (HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement)[] {
  return Array.from(form.elements).filter(
    (c): c is HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement =>
      (c instanceof HTMLInputElement || c instanceof HTMLTextAreaElement || c instanceof HTMLSelectElement) && c.name !== '',
  );
}

// keepDrafts keeps what a person typed in each reply form under el, by the
// id of the request it answers.
function keepDrafts(el: HTMLElement): Map<string, Draft> {
  const out = new Map<string, Draft>();
  el.querySelectorAll<HTMLFormElement>('form[data-reply-form][data-dirty]').forEach((f) => {
    const seen: Record<string, number> = {};
    out.set(
      f.dataset.id ?? '',
      controls(f).map((c) => {
        const i = seen[c.name] ?? 0;
        seen[c.name] = i + 1;
        return { name: c.name, i, value: c.value, checked: c instanceof HTMLInputElement && c.checked };
      }),
    );
  });
  return out;
}

// restoreDrafts puts what a person typed back in the reply forms drawn anew
// for the requests still open.
function restoreDrafts(el: HTMLElement, drafts: Map<string, Draft>): void {
  el.querySelectorAll<HTMLFormElement>('form[data-reply-form]').forEach((f) => {
    const d = drafts.get(f.dataset.id ?? '');
    if (!d) return;
    const all = controls(f);
    d.forEach((v) => {
      const c = all.filter((x) => x.name === v.name)[v.i];
      if (!c) return;
      if (c instanceof HTMLInputElement && (c.type === 'checkbox' || c.type === 'radio')) c.checked = v.checked;
      else c.value = v.value;
    });
    f.dataset.dirty = '';
  });
}

// Question is what a person typed in the sheet's Ask box, and where in it.
interface Question {
  value: string;
  start: number;
  end: number;
  dirty: boolean;
}

function askBox(el: HTMLElement): { form: HTMLFormElement; box: HTMLTextAreaElement } | null {
  const form = el.querySelector<HTMLFormElement>('form[data-op-ask]');
  const box = form?.elements.namedItem('question');
  return form && box instanceof HTMLTextAreaElement ? { form, box } : null;
}

function keepQuestion(el: HTMLElement): Question | null {
  const a = askBox(el);
  if (!a) return null;
  return { value: a.box.value, start: a.box.selectionStart, end: a.box.selectionEnd, dirty: a.form.dataset.dirty !== undefined };
}

// restoreQuestion puts what a person typed back in the Ask box of the sheet
// drawn anew.
function restoreQuestion(el: HTMLElement, q: Question | null): void {
  const a = askBox(el);
  if (!a || !q) return;
  a.box.value = q.value;
  a.box.setSelectionRange(q.start, q.end);
  if (q.dirty) a.form.dataset.dirty = '';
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
// its name in the Ask form or a reply form, its log button, its link or
// its reveal, else by its tag and first class.
function markOf(el: HTMLElement, root: HTMLElement): Mark {
  const tag = el.tagName.toLowerCase();
  const keep = el.parentElement instanceof HTMLDetailsElement ? el.parentElement.dataset.keep : undefined;
  const form = el.closest('form');
  const scope = form?.dataset.opAsk !== undefined ? 'form[data-op-ask] ' : form?.dataset.id ? 'form' + attr('data-id', form.dataset.id) + ' ' : '';
  const name = el.getAttribute('name');
  let sel = tag + (el.classList.length > 0 ? '.' + CSS.escape(el.classList[0]) : '');
  if (el.id) sel = tag + attr('id', el.id);
  else if (el.dataset.chip) sel = tag + attr('data-chip', el.dataset.chip);
  else if (scope && name) sel = scope + tag + attr('name', name) + (el instanceof HTMLButtonElement ? attr('value', el.value) : '');
  else if (el.dataset.log !== undefined) sel = tag + '[data-log]' + attr('data-step', el.dataset.step ?? '') + attr('data-item', el.dataset.item ?? '');
  else if (el.dataset.viewAll !== undefined) sel = tag + attr('data-view-all', el.dataset.viewAll);
  else if (el instanceof HTMLAnchorElement && el.getAttribute('href')) sel = tag + attr('href', el.getAttribute('href') ?? '');
  else if (tag === 'summary' && keep) sel = 'details' + attr('data-keep', keep) + ' > summary';
  return { sel, i: Array.from(root.querySelectorAll(sel)).indexOf(el) };
}

function found(root: HTMLElement, m: Mark): HTMLElement | null {
  const el = root.querySelectorAll(m.sel)[m.i];
  return el instanceof HTMLElement ? el : null;
}

// scrollers are the boxes of a part that scroll on their own.
const scrollers = '.steps, .lv-feed, .lv-block, .hrail, .tablewrap, .dmore pre, .jt-tree';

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
  t.innerHTML = html;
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
  const now = el.querySelector<HTMLFormElement>('form[data-reply-form]');
  if (name === 'ask' && now && busy(el) && questionOf(html) === (now.dataset.id ?? '')) {
    held[name] = html;
    return;
  }
  // The sheet waits while a person answers in it, until a question it
  // shows closes: it goes, and what they typed in the others stays.
  if (name === 'sheet' && answering(el) && !closes(el, html)) {
    held[name] = html;
    return;
  }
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
  // drawn again; the action area draws another request's form in its place.
  const kept = keepPlace(el);
  // The open sheet keeps the focus, and what a person typed in its Ask
  // box, as it is drawn again.
  const inSheet = name === 'sheet' && el.contains(document.activeElement);
  const question = name === 'sheet' ? keepQuestion(el) : null;
  const drafts = name === 'sheet' ? keepDrafts(el) : null;
  // The Steps panel of another pin keeps nothing of the last one's place.
  const samePanel = name !== 'detail' || drawnFor === pinOf();
  if (name === 'detail') drawnFor = pinOf();
  const tree = looprail.json.held(el);
  redrawing = true;
  el.innerHTML = html;
  redrawing = false;
  keepOpen(el);
  looprail.json.restore(el);
  restoreQuestion(el, question);
  if (drafts) restoreDrafts(el, drafts);
  if (name === 'detail') {
    showLogs(el);
    stamps(el);
  }
  if (name !== 'ask' && samePanel) restorePlace(el, kept);
  // The tip stays under the chip the pointer is on, or that has the focus.
  if (name === 'head') looprail.chips.resync(el);
  // The chevron of Slots & totals shows once there is a limit slot or a
  // total, as on the Expert page.
  if (name === 'slots') {
    const fold = document.querySelector<HTMLElement>('.fold[data-fold="slots"]');
    if (fold) fold.hidden = !el.querySelector('.runmeters, .runstats');
  }
  tree(el);
  if (name === 'sheet') {
    drawAnswer();
    if (inSheet && !el.contains(document.activeElement)) el.querySelector<HTMLElement>('[data-op-close]')?.focus();
  }
  if (name === 'op' || name === 'sheet') fresh();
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
  if (needs >= 0 && u.needs > needs) announce('Needs you' + (u.asking ? ': ' + u.asking : ''));
  needs = u.needs;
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

// releaseHeld swaps in the changes held back while a person answered, or
// while a chip of the header flashed.
function releaseHeld(): void {
  const head = part('head');
  if (held.head !== undefined && head && !looprail.chips.flashing(head) && !titling) swap('head', held.head);
  const ask = part('ask');
  if (held.ask !== undefined && ask && !busy(ask)) swap('ask', held.ask);
  const sheet = part('sheet');
  if (held.sheet !== undefined && sheet && !answering(sheet)) swap('sheet', held.sheet);
}

// tick counts each running clock on: its base, at the time it counts from,
// plus the time since.
function tick(): void {
  document.querySelectorAll<HTMLElement>('time.tk[data-since]').forEach((t) => {
    const since = Date.parse(t.dataset.since ?? '');
    const base = Number(t.dataset.base ?? '0');
    if (Number.isNaN(since)) return;
    const text = looprail.format.stopwatch(base + (Date.now() - since) / 1000);
    if (t.textContent !== text) t.textContent = text;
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

async function post(body: AnswerPost | ControlPost | OperatorPost | TitlePost): Promise<ReplyResult> {
  try {
    const res = await fetch('reply', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    return (await res.json()) as ReplyResult;
  } catch (e) {
    return { error: 'The page could not reach looprail: ' + String(e) };
  }
}

function text(v: FormDataEntryValue | null): string {
  return typeof v === 'string' ? v : '';
}

// fields are a form's typed fields, by name: each the form, the inputs or
// the confirmation names, text and option as well, as FormData holds no
// button.
function fields(data: FormData): Record<string, string> {
  const out: Record<string, string> = {};
  data.forEach((v, k) => {
    if (typeof v === 'string') out[k] = v;
  });
  return out;
}

// answerOf is the reply that answers the request of form with the button
// pick.
function answerOf(form: HTMLFormElement, pick: string): Answer {
  const data = new FormData(form);
  switch (form.dataset.shape) {
    case 'agent':
      if (pick === 'decline') return { action: 'decline' };
      switch (form.dataset.kind as Std.QuestionKind) {
        case 'choice':
          return { values: pick };
        case 'confirm':
          return { values: pick === 'yes' };
        case 'multi_choice':
          return { values: data.getAll('option').filter((v): v is string => typeof v === 'string') };
        case 'form':
          return { values: fields(data) };
      }
      return { values: text(data.get('text')) };
    case 'inputs':
      return pick === 'cancel' ? { cancel: true } : { values: fields(data) };
    case 'confirm':
      return pick === 'start' ? { confirm: { start: true, inputs: fields(data) } } : { confirm: { start: false } };
    case 'migrate':
      return { migrate: { update: pick === 'update' } };
    case 'continue':
      return { continue: pick === 'yes' };
    case 'command':
      return pick === 'run_edited' ? { action: pick, text: text(data.get('text')) } : { action: pick };
  }
  return pick === 'send' ? { text: text(data.get('text')) } : { action: pick };
}

function showErrors(form: HTMLFormElement, r: ReplyResult): void {
  form.querySelectorAll<HTMLElement>('[data-err]').forEach((e) => {
    e.textContent = '';
  });
  const general = form.querySelector<HTMLElement>('[data-err=""]');
  (r.errors ?? []).forEach((fe) => {
    const at = form.querySelector<HTMLElement>('[data-err="' + CSS.escape(fe.field) + '"]') ?? general;
    if (at) at.textContent = (at === general ? fe.field + ': ' : '') + fe.msg;
  });
  if (r.error && general) general.textContent = r.error;
}

async function answer(form: HTMLFormElement, pick: string): Promise<void> {
  const buttons = form.querySelectorAll<HTMLButtonElement>('button');
  buttons.forEach((b) => {
    b.disabled = true;
  });
  const r = await post({ reply: 'answer', id: form.dataset.id ?? '', ...answerOf(form, pick) });
  buttons.forEach((b) => {
    b.disabled = false;
  });
  showErrors(form, r);
  if (r.ok) {
    delete form.dataset.dirty;
    announce('Answer sent');
    if (document.activeElement instanceof HTMLElement && form.contains(document.activeElement)) document.activeElement.blur();
    releaseHeld();
  }
}

// openStop opens the dialog that asks whether to stop the run, with no
// choice made yet: what the last opening chose is gone.
function openStop(): void {
  const dlg = document.querySelector<HTMLDialogElement>('[data-stop-dialog]');
  if (!dlg || dlg.open) return;
  dlg.returnValue = '';
  dlg.showModal();
}

async function control(action: Std.Control): Promise<void> {
  const r = await post({ reply: 'control', action });
  if (r.error) announce(r.error);
}

// asked is the latest question this page put to the operator, and what
// came of it: its answer, or why there is none; neither while it waits.
let asked: { question: string; answer?: string; error?: string } | null = null;
// seen is the mark of the latest update this page counts as seen while the
// browser stores none: null for none, undefined until the page finds the
// control.
let seen: string | null | undefined;

// fresh writes how many of the operator's updates are new to this browser
// on the control's badge. While the sheet is open and drawn, what it shows
// is seen.
function fresh(): void {
  const ctl = document.querySelector<HTMLElement>('[data-op-open]');
  const badge = ctl?.querySelector<HTMLElement>('[data-op-new]');
  if (!ctl || !badge) return;
  const updates = looprail.operator.marks(ctl.dataset.updates ?? '');
  const key = looprail.operator.seenKey(ctl.dataset.run ?? '');
  if (seen === undefined) seen = looprail.operator.firstSeen(updates);
  if (document.querySelector<HTMLDialogElement>('[data-op-sheet]')?.open && held.sheet === undefined) {
    seen = updates.length > 0 ? updates[updates.length - 1] : null;
    try {
      if (seen !== null) localStorage.setItem(key, seen);
    } catch {
      // no storage: the mark lasts until the page reloads
    }
  }
  const k = looprail.operator.unread(updates, storedSeen(key) ?? seen);
  badge.hidden = k === 0;
  badge.textContent = k > 0 ? k + ' new' : '';
}

function storedSeen(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

// openSheet opens the briefing sheet, and counts the updates it shows as
// seen.
function openSheet(): void {
  const sheet = document.querySelector<HTMLDialogElement>('[data-op-sheet]');
  if (!sheet) return;
  if (!sheet.open) sheet.showModal();
  fresh();
}

// sheetClosed gives the focus to the control once the sheet closed. The
// dialog gives it back to the control it opened from, but that control
// may have been drawn again while the sheet was open: the focus then goes
// to the one drawn now.
function sheetClosed(): void {
  const sheet = document.querySelector<HTMLDialogElement>('[data-op-sheet]');
  const a = document.activeElement;
  if (!sheet || sheet.open) return;
  if (!(a instanceof HTMLElement) || a === document.body || !a.isConnected || sheet.contains(a)) document.querySelector<HTMLElement>('[data-op-open]')?.focus();
}

// drawAnswer writes the latest question put to the operator, and what came
// of it, under the sheet's Ask: the server draws the sheet without them.
function drawAnswer(): void {
  const slot = document.querySelector<HTMLElement>('[data-op-answer]');
  if (!slot) return;
  slot.replaceChildren();
  if (!asked) return;
  const a = document.createElement('p');
  if (asked.error !== undefined) {
    a.className = 'err';
    a.textContent = asked.error;
  } else if (asked.answer !== undefined) {
    a.className = 'opa';
    const by = document.createElement('span');
    by.className = 'opby';
    by.textContent = 'Operator';
    a.append(by, ' ', asked.answer);
  } else {
    a.className = 'opa';
    a.textContent = 'Waiting for the operator’s answer…';
  }
  if (asked.question) {
    const q = document.createElement('p');
    q.className = 'opq';
    q.textContent = 'You asked: ' + asked.question;
    slot.append(q);
  }
  slot.append(a);
}

// askOperator puts a question to the operator: the chip's, else what the
// form's box holds.
async function askOperator(form: HTMLFormElement, chip: string): Promise<void> {
  const box = form.elements.namedItem('question');
  const question = (chip || (box instanceof HTMLTextAreaElement ? box.value : '')).trim();
  if (!question) {
    asked = { question: '', error: 'Write a question, or pick one.' };
    drawAnswer();
    return;
  }
  if (!chip && box instanceof HTMLTextAreaElement) box.value = '';
  delete form.dataset.dirty;
  asked = { question };
  drawAnswer();
  const r = await post({ reply: 'operator', operator: 'ask', question });
  if (asked?.question !== question) return;
  asked = r.error !== undefined ? { question, error: r.error } : { question, answer: r.answer ?? '' };
  drawAnswer();
  announce('The operator answered');
  releaseHeld();
}

// stopTurn stops the operator's turn id, which answers a question.
async function stopTurn(id: string): Promise<void> {
  const r = await post({ reply: 'operator', operator: 'stop', id });
  if (r.error) announce(r.error);
}

const themeKey = 'looprail-theme';

function dark(): boolean {
  const root = document.documentElement;
  if (root.dataset.theme) return root.dataset.theme === 'dark';
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function labelTheme(button: HTMLElement): void {
  button.setAttribute('aria-label', dark() ? 'Switch to the light theme' : 'Switch to the dark theme');
}

function toggleTheme(button: HTMLElement): void {
  document.documentElement.dataset.theme = dark() ? 'light' : 'dark';
  try {
    localStorage.setItem(themeKey, document.documentElement.dataset.theme);
  } catch {
    // no storage: the choice lasts until the page reloads
  }
  labelTheme(button);
}

function start(): void {
  // The page's CSS shows View all, in place of Show all, once the script
  // runs.
  document.documentElement.classList.add('js');
  keepDrawn();
  looprail.chips.wire(releaseHeld);
  document.addEventListener('submit', (e: SubmitEvent) => {
    const form = e.target;
    if (!(form instanceof HTMLFormElement)) return;
    const pick = e.submitter instanceof HTMLButtonElement ? e.submitter.value : '';
    // Only a press on Stop the run stops the run, as the dialog closes: a
    // closing by Escape keeps the value of the press before it.
    if (form.closest('[data-stop-dialog]')) {
      if (pick === 'kill') void control('kill');
      return;
    }
    if (form.matches('[data-op-ask]')) {
      e.preventDefault();
      void askOperator(form, pick);
      return;
    }
    if (!form.matches('[data-reply-form]')) return;
    e.preventDefault();
    void answer(form, pick);
  });
  document.addEventListener('input', (e: Event) => {
    const form = e.target instanceof Element ? e.target.closest<HTMLFormElement>('form[data-reply-form], form[data-op-ask]') : null;
    if (form) form.dataset.dirty = '';
  });
  document.addEventListener('focusout', () => setTimeout(releaseHeld));
  document.addEventListener('toggle', toggled, true);
  document.addEventListener('click', (e: MouseEvent) => {
    const t = e.target instanceof Element ? e.target : null;
    const ctl = t?.closest<HTMLElement>('[data-control]');
    if (ctl) void control(ctl.dataset.control as Std.Control);
    if (t?.closest('[data-stop]')) openStop();
    const theme = t?.closest<HTMLElement>('[data-theme-toggle]');
    if (theme) toggleTheme(theme);
    if (t?.closest('[data-open-details]')) openDetails();
    if (t?.closest('[data-retitle]')) retitle();
    if (t?.closest('[data-op-open]')) openSheet();
    if (t?.closest('[data-op-close]')) {
      document.querySelector<HTMLDialogElement>('[data-op-sheet]')?.close();
      sheetClosed();
    }
    const stop = t?.closest<HTMLElement>('[data-op-stop]');
    if (stop) void stopTurn(stop.dataset.opStop ?? '');
    const view = t?.closest<HTMLElement>('[data-view-all]');
    if (view) viewAll(view);
    if (t?.closest('[data-value-expand]')) expandAll();
    if (t?.closest('[data-value-close]')) {
      document.querySelector<HTMLDialogElement>('[data-value-dialog]')?.close();
      valueClosed();
    }
    const log = t?.closest<HTMLButtonElement>('button[data-log]');
    if (log) void readLog(log);
    const a = t?.closest<HTMLAnchorElement>('a[data-pin]');
    if (a && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && pin(a)) e.preventDefault();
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
  // The Expert page links to every input in Run details.
  if (location.hash === '#run-details') openDetails();
  // Escape closes the sheet too.
  document.querySelector<HTMLDialogElement>('[data-op-sheet]')?.addEventListener('close', sheetClosed);
  document.querySelector<HTMLDialogElement>('[data-value-dialog]')?.addEventListener('close', valueClosed);
  const theme = document.querySelector<HTMLElement>('[data-theme-toggle]');
  if (theme) labelTheme(theme);
  setInterval(tick, 1000);
  tick();
  stamps(document.body);
  fresh();
  follow();
}

start();
