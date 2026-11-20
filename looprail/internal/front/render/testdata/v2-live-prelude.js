// v2-live-prelude.js runs first on a live V2 page in a headless browser,
// in place of the server: a fake EventSource the scenario feeds with
// send, and a fake fetch that keeps what the page posts to answer. A
// scenario runs on DOMContentLoaded and calls pass() when every check
// holds; a thrown error marks the body data-failure, as testdata/v2.js
// does. It waits with until, never with a fixed sleep.
window.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
const failed = message => { if (document.body && !document.body.dataset.failure) document.body.dataset.failure = message; };
window.addEventListener('error', e => failed(e.message + ' at ' + e.lineno));
window.addEventListener('unhandledrejection', e => failed(e.reason && e.reason.message ? e.reason.message : String(e.reason)));

window.EventSource = class {
 constructor(url) { this.url = url; this.readyState = 1; window.feed = this; }
 close() { this.readyState = 2; }
};
Object.assign(window.EventSource, { CONNECTING: 0, OPEN: 1, CLOSED: 2 });

const answers = [];
window.fetch = (url, init) => {
 if (url === 'answer') answers.push(JSON.parse(init.body));
 return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true }) });
};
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

const pass = () => { if (!document.body.dataset.failure) document.body.dataset.test = 'passed'; };
