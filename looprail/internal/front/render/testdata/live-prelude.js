// live-prelude.js runs first on a live page in a headless browser,
// in place of the server: a fake EventSource the scenario feeds with
// send and push, which hands the page the run's design, window.testDesign,
// as soon as the page follows it, and a fake fetch that keeps the answers
// and controls the page posts to reply, answers a search of content from
// the records a scenario sets, a brief from window.testBriefs, an
// output.log from window.testOutputs and the state a step run saw at its
// start from window.testStates. A
// scenario that fakes more of the server reads what the page asks with
// route. A scenario runs on DOMContentLoaded and calls pass() when every
// check holds; a thrown error marks the body data-failure, as
// testdata/page.js does. It waits with until, never with a fixed sleep.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
const failed = message => { if (document.body && !document.body.dataset.failure) document.body.dataset.failure = message; };
window.addEventListener('error', e => failed(e.message + ' at ' + e.lineno));
window.addEventListener('unhandledrejection', e => failed(e.reason && e.reason.message ? e.reason.message : String(e.reason)));

window.EventSource = /** @type {any} */ (class {
 // The scenario feeds the run's events; a stream of the Simple page's
 // changes, at view, gets nothing unless the scenario sends it parts.
 constructor(url) { this.url = url; this.readyState = 1; this.handler = null; if (!String(url).startsWith('view')) window.feed = this; else window.viewFeed = this; }
 // The server sends the design first, so the page draws the looprail
 // before the scenario sends anything.
 set onmessage(fn) {
  this.handler = fn;
  if (window.testDesign && this === window.feed) fn({ data: JSON.stringify({ type: 'design', design: window.testDesign }) });
 }
 get onmessage() { return this.handler; }
 close() { this.readyState = 2; }
});
Object.assign(window.EventSource, { CONNECTING: 0, OPEN: 1, CLOSED: 2 });

// The fake search answers GET search from window.searchRecords, the run's
// records oldest first, as the search contract says, and keeps each query
// the page made, as URLSearchParams, in searches. It stops counting at
// window.searchCap, as the server does at 10000.
window.searchRecords = [];
window.searchCap = 10000;
const searches = [];
// within says a record's step, or its loop path, is step or lies within
// it, as the server's filter does: a step with its loops, as
// checks@2[1]/probe, picks by the loop path.
const within = (name, step) => !!name && (name === step || name.startsWith(step + '/') || name.startsWith(step + '['));
const search = params => {
 const bad = error => ({ status: 400, body: { error } });
 const list = v => { const not = v.startsWith('!'), set = v.replace(/^!/, '').split(','); return x => set.includes(x) !== not; };
 const num = k => !params.has(k) || /^\d+$/.test(params.get(k));
 if (!num('item') || !num('loop') || !num('count')) return bad('item, loop and count are numbers');
 const limit = params.has('limit') ? +params.get('limit') : 100;
 if (!(limit >= 1 && limit <= 1000)) return bad('limit is a number from 1 to 1000');
 const ways = ['before', 'after', 'around'].filter(k => params.has(k));
 if (ways.length > 1) return bad('at most one of before, after and around');
 const all = window.searchRecords, at = ways.length ? all.findIndex(r => r.id === params.get(ways[0])) : -1;
 if (ways.length && at < 0) return bad(ways[0] + ' is no record id');
 const q = (params.get('q') || '').toLowerCase(), step = params.get('step') || '';
 const src = params.has('source') ? list(params.get('source')) : () => true, kind = params.has('kind') ? list(params.get('kind')) : () => true;
 const hits = all.map((r, i) => ({ r, i })).filter(({ r }) => (!q || r.text.toLowerCase().includes(q)) && src(r.source) && kind(r.kind) &&
  (!step || within(r.step, step) || within(r.loop_path, step)) &&
  (!params.has('item') || r.item === +params.get('item')) && (!params.has('loop') || r.loop === +params.get('loop')));
 const older = hits.filter(h => h.i < at).reverse(), newer = hits.filter(h => h.i > at);
 let got;
 if (ways[0] === 'before') got = older.slice(0, limit);
 else if (ways[0] === 'after') got = newer.slice(0, limit);
 else if (ways[0] === 'around') {
  // The record and the older matches take the larger half, the newer
  // matches the rest, and each side takes what the other leaves.
  const upto = hits.filter(h => h.i <= at).reverse();
  let o = Math.min(upto.length, Math.ceil(limit / 2));
  const n = Math.min(newer.length, limit - o);
  o = Math.min(upto.length, limit - n);
  got = upto.slice(0, o).concat(newer.slice(0, n));
 } else got = hits.slice(-limit);
 got.sort((a, b) => b.i - a.i);
 const oldest = got.length ? got[got.length - 1].i : -1, newest = got.length ? got[0].i : -1;
 const body = {
  records: got.map(h => h.r),
  before: got.length && hits.some(h => h.i < oldest) ? got[got.length - 1].r.id : '',
  after: got.length && hits.some(h => h.i > newest) ? got[0].r.id : ''
 };
 if (params.get('count') === '1') Object.assign(body, { count: Math.min(hits.length, window.searchCap), capped: hits.length > window.searchCap });
 return { status: 200, body };
};

// route names what the page asks of the server with url and init: a reply
// it posts to reply, as answer, control, ask, reflect or stop, with body,
// the post without the fields that name the reply; or what it reads from
// content, as search, note, transcript, lines, output, brief or state, with its
// params.
const route = (/** @type {string} */ url, /** @type {{ body: string } | undefined} */ init) => {
 if (url === 'reply') {
  const { reply, operator, ...body } = JSON.parse(init.body);
  return { is: reply === 'operator' ? operator : reply, body, params: new URLSearchParams() };
 }
 if (url.startsWith('content?')) {
  const params = new URLSearchParams(url.slice(8));
  return { is: params.get('of'), body: null, params };
 }
 return { is: url, body: null, params: new URLSearchParams() };
};
const respond = (status, body) => Promise.resolve({ ok: status === 200, status, json: () => Promise.resolve(body) });

window.testBriefs = window.testBriefs || {};
// testStates are what each run of a step saw of the state at its start, by
// the start_state its step view names, that content answers.
window.testStates = window.testStates || {};
// testOutputs are the output.log of each step, by its name, that content
// answers.
window.testOutputs = {};
const answers = [], controls = [];
window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
 const r = route(url, init);
 if (r.is === 'answer') answers.push(r.body);
 if (r.is === 'control') controls.push(r.body);
 if (r.is === 'search') {
  searches.push(r.params);
  const { status, body } = search(r.params);
  return respond(status, body);
 }
 if (r.is === 'output') {
  const text = window.testOutputs[r.params.get('step')];
  return text === undefined ? respond(404, { error: 'no output.log' }) : respond(200, { output: text });
 }
 if (r.is === 'brief') {
  const text = window.testBriefs[r.params.get('path')];
  return text === undefined ? respond(404, { error: 'no such brief' }) : respond(200, { brief: text });
 }
 if (r.is === 'state') {
  const state = window.testStates[r.params.get('path')];
  return state === undefined ? respond(404, { error: 'no step event names ' + r.params.get('path') }) : respond(200, { state });
 }
 return respond(200, { ok: true });
});
const posted = () => answers.slice();

let updates = 0;
document.addEventListener('looprail-update', () => updates++);

const check = (ok, message) => { if (!ok) throw Error(message); };
const until = async (ok, what) => {
 for (const end = Date.now() + 3000; !ok();) {
  if (Date.now() > end) throw Error('timed out waiting for ' + what);
  await new Promise(resolve => setTimeout(resolve, 10));
 }
};
const $ = (sel, el) => (el || document).querySelector(sel);
const $$ = (sel, el) => [...(el || document).querySelectorAll(sel)];
const click = e => { check(e, 'nothing to click'); e.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window })); };

// send delivers one message from the server and waits until the page
// painted it.
const send = async message => {
 await until(() => window.feed, 'the event source');
 const n = updates;
 window.feed.onmessage({ data: JSON.stringify(message) });
 await until(() => updates > n, 'a ' + message.type + ' painted');
};

// push delivers one message from the server that paints nothing, as a
// record, and waits a frame for its listeners.
const push = async message => {
 await until(() => window.feed, 'the event source');
 window.feed.onmessage({ data: JSON.stringify(message) });
 await new Promise(resolve => requestAnimationFrame(resolve));
};

// sendParts delivers one change of the Simple page, the HTML of each of
// parts by its name, to the header of an Expert page served beside it, and
// waits until the header drew each.
const sendParts = async parts => {
 await until(() => window.viewFeed && window.viewFeed.onmessage, 'the view stream');
 const drawn = new Set();
 const mark = e => drawn.add(e.detail);
 document.addEventListener('looprail-header', mark);
 window.viewFeed.onmessage({ data: JSON.stringify({ parts }) });
 await until(() => Object.keys(parts).every(n => drawn.has(n)), 'the parts drawn');
 document.removeEventListener('looprail-header', mark);
};

const pass = () => { if (!document.body.dataset.failure) document.body.dataset.test = 'passed'; };

// MARKDOWN is agent text with each block the page renders, and
// markdownShows checks that box shows it as elements: a table, a nested
// list, a hard break, strikethrough, fenced code and a link that opens in
// a new tab, with the raw HTML as text, the image as its alt text and the
// javascript: link as its text.
const MARKDOWN = '**Found** two bugs.\n\n| file | bug |\n|---|---|\n| a.go | nil |\n\n- one\n  - nested\n\nfirst\nsecond ~~old~~\n\n```\nx := 1\n```\n\n' +
 '<b>raw</b> ![chart](http://example.invalid/c.png) [bad](javascript:alert(1)) [doc](https://example.com/doc)';
const markdownShows = (box, what) => {
 check(box, what + ' is not there');
 const missing = ['strong', 'table th', 'td', 'ul ul li', 'br', 's', 'pre code'].filter(sel => !$(sel, box));
 const links = $$('a', box), t = box.textContent;
 check(!missing.length && !$('b, img, script', box) && t.includes('<b>raw</b> chart [bad](javascript:alert(1))') && box.closest('.md') &&
  links.length === 1 && links[0].getAttribute('href') === 'https://example.com/doc' && links[0].target === '_blank' && links[0].rel === 'noopener noreferrer',
 what + ' does not show its Markdown' + (missing.length ? ', lacking ' + missing.join(', ') : '') + ': ' + box.innerHTML.slice(0, 600));
};
