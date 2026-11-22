// v2-live-prelude.js runs first on a live V2 page in a headless browser,
// in place of the server: a fake EventSource the scenario feeds with
// send and push, and a fake fetch that keeps what the page posts to answer
// and to control and answers search from the records a scenario sets. A
// scenario runs on DOMContentLoaded and calls pass() when every check
// holds; a thrown error marks the body data-failure, as testdata/v2.js
// does. It waits with until, never with a fixed sleep.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
const failed = message => { if (document.body && !document.body.dataset.failure) document.body.dataset.failure = message; };
window.addEventListener('error', e => failed(e.message + ' at ' + e.lineno));
window.addEventListener('unhandledrejection', e => failed(e.reason && e.reason.message ? e.reason.message : String(e.reason)));

window.EventSource = /** @type {any} */ (class {
 constructor(url) { this.url = url; this.readyState = 1; window.feed = this; }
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
  (!step || r.step === step || r.step.startsWith(step + '/') || r.step.startsWith(step + '[')) &&
  (!params.has('item') || r.item === +params.get('item')) && (!params.has('loop') || r.loop === +params.get('loop')));
 const older = hits.filter(h => h.i < at).reverse(), newer = hits.filter(h => h.i > at);
 let got;
 if (ways[0] === 'before') got = older.slice(0, limit);
 else if (ways[0] === 'after') got = newer.slice(0, limit);
 else if (ways[0] === 'around') {
  const from = hits.filter(h => h.i >= at);
  let n = Math.min(from.length, Math.ceil(limit / 2));
  const o = Math.min(older.length, limit - n);
  n = Math.min(from.length, limit - o);
  got = older.slice(0, o).concat(from.slice(0, n));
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

const answers = [], controls = [];
window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
 if (url === 'answer') answers.push(JSON.parse(init.body));
 if (url === 'control') controls.push(JSON.parse(init.body));
 if (url === 'search' || url.startsWith('search?')) {
  const params = new URLSearchParams(url.slice(7));
  searches.push(params);
  const { status, body } = search(params);
  return Promise.resolve({ ok: status === 200, status, json: () => Promise.resolve(body) });
 }
 return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true }) });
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

const pass = () => { if (!document.body.dataset.failure) document.body.dataset.test = 'passed'; };
