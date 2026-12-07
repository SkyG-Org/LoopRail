// live-title.js feeds the live page of ship.toml a run with no title,
// then the title its operator set, and checks the header: with no title
// the title row shows the looprail's name, and with one it shows the
// title, in larger text than the name, which stays on the line under it.
// The tab's text takes
// the title in place of the looprail's name, keeps it through the step's
// details, Setup and Ask Operator, puts the count of open failures before
// it, and brings the name back once the title goes away. While the server
// offers it, a click on the title, or on the pencil beside it, opens a
// one-line field: Enter posts the title, Escape cancels, and a refusal
// shows beside the field.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const head = () => $$('.vtitle').find(visible);
 const size = e => parseFloat(getComputedStyle(e).fontSize);
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await until(() => head(), 'the header');
 const name = $('.top .lrname');

 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [], requests: [] });
 check(visible($('.runtitle', head())) && $('.runtitle', head()).textContent === 'ship' && $('.runtitle', head()).classList.contains('untitled') && !head().classList.contains('titled'), 'a run with no title shows one: ' + $('.runtitle', head()).textContent);
 check(visible(name) && name.textContent === 'ship', 'a run with no title changed the name: ' + name.textContent);
 check(document.title === 'ship - looprail', 'the tab of a run with no title reads ' + document.title);

 const title = 'Fix flaky trail test';
 await send({ type: 'run', run: { state: 'running', loop: 'ship', title } });
 const shown = $('.runtitle', head());
 check(visible(shown) && shown.textContent === title && !shown.classList.contains('untitled'), 'the title does not show: ' + (shown && shown.textContent));
 check(name.textContent === 'ship' && visible(name), 'the name is gone under the title: ' + name.textContent);
 check(name.getBoundingClientRect().top >= shown.getBoundingClientRect().bottom - 1, 'the name is not under the title');
 check(size(shown) > size(name), 'the title is not the larger text: ' + size(shown) + 'px over ' + size(name) + 'px');
 check(document.title === title + ' - looprail', 'the tab with a title reads ' + document.title);

 await send({ type: 'run', run: { state: 'running', loop: 'ship', title: 'Issue #123: named agents' } });
 check(shown.textContent === 'Issue #123: named agents', 'a new title did not replace the old: ' + shown.textContent);
 const tab = 'Issue #123: named agents - looprail';
 check(document.title === tab, 'the tab with a new title reads ' + document.title);

 // Each view keeps the title, with its own text before it.
 const view = async (hash, mode, want) => {
  location.hash = hash;
  await until(() => document.body.dataset.mode === mode, 'the ' + mode + ' view');
  check(document.title === want, 'the tab of ' + hash + ' reads ' + document.title);
 };
 await view('#step-code', 'detail', 'code - ' + tab);
 await view('#overview~setup', 'setup', 'Setup - ' + tab);
 await view('#overview~operator', 'operator', 'Ask Operator - ' + tab);
 await view('#overview~line', 'line', tab);

 // Open failures count before the title, through a navigation, and the
 // count goes once they are answered.
 await send({ type: 'request', request: { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed. Continue, or stop?',
  choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1: the tests failed' } } });
 check(document.title === '(1) failed · ' + tab, 'the tab with a failure open reads ' + document.title);
 await view('#step-code', 'detail', '(1) failed · code - ' + tab);
 await view('#overview~line', 'line', '(1) failed · ' + tab);
 await send({ type: 'closed', id: 'f1' });
 check(document.title === tab, 'the tab with no failure open reads ' + document.title);

 // A title that goes away brings back the looprail's name.
 await send({ type: 'run', run: { state: 'running', loop: 'ship' } });
 check(document.title === 'ship - looprail', 'the tab once the title went away reads ' + document.title);
 check($('.runtitle', head()).textContent === 'ship', 'a title that went away still shows: ' + $('.runtitle', head()).textContent);
 await view('#step-code', 'detail', 'code - ship - looprail');
 await view('#overview~line', 'line', 'ship - looprail');

 // The page sets the title only while the server offers it.
 /** @type {string[]} */
 const titles = [];
 let refuse = '';
 const real = window.fetch;
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  const body = url === 'reply' ? JSON.parse(init.body) : null;
  if (!body || body.reply !== 'title') return real(url, init);
  titles.push(body.title);
  return refuse ? respond(409, { error: refuse }) : respond(200, { ok: true });
 });
 const pen = () => /** @type {HTMLButtonElement} */ ($('.retitle', head()));
 const field = () => /** @type {HTMLInputElement} */ ($('.titlefield', head()));
 const note = () => $('.titlenote', head());
 const runtitle = () => /** @type {HTMLElement} */ ($('.runtitle', head()));
 check(!visible(pen()), 'the pencil shows while the server offers no title');
 runtitle().click();
 check(!visible(field()), 'the field opened while the server offers no title');

 await send({ type: 'run', run: { state: 'running', loop: 'ship', retitle: true } });
 await until(() => visible(pen()), 'the pencil of a run with no title');
 check(pen().closest('.titlewrap') === runtitle().closest('.titlewrap') && runtitle().textContent === 'ship', 'the pencil is not beside the title, or changed it: ' + runtitle().textContent);
 pen().click();
 await until(() => visible(field()), 'the field from the pencil');
 check(field().value === '' && document.activeElement === field(), 'the field of a run with no title holds ' + field().value);
 check(!visible(pen()), 'the pencil shows while the field is open');
 field().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
 await until(() => !visible(field()), 'Escape to close the field');
 check(visible(pen()) && titles.length === 0, 'Escape posted ' + JSON.stringify(titles));

 pen().click();
 await until(() => visible(field()), 'the field again');
 field().value = '  Ship the title  ';
 field().form.requestSubmit();
 await until(() => titles.length === 1, 'the title posted');
 check(titles[0] === 'Ship the title', 'Enter posted ' + JSON.stringify(titles));
 await until(() => !visible(field()), 'the field to close once the title was taken');
 await send({ type: 'run', run: { state: 'running', loop: 'ship', title: 'Ship the title', retitle: true } });
 check(runtitle().textContent === 'Ship the title' && visible(runtitle()), 'the title set does not show: ' + runtitle().textContent);
 check(visible(pen()), 'the pencil does not show beside a title');

 // A click on the title opens the field with it; a refusal keeps the
 // field open and says why beside it.
 refuse = 'the run takes no title now';
 runtitle().click();
 await until(() => visible(field()), 'the field from the title');
 check(field().value === 'Ship the title' && !visible(runtitle()), 'the field of a titled run holds ' + field().value);
 field().value = 'Another title';
 field().form.requestSubmit();
 await until(() => visible(note()), 'the refusal');
 check(note().textContent === refuse && visible(field()) && titles[1] === 'Another title', 'the refusal reads ' + note().textContent);

 // An empty title posts as empty, which hands the title back to the
 // operator.
 refuse = '';
 field().value = '';
 field().form.requestSubmit();
 await until(() => titles.length === 3, 'the empty title posted');
 check(titles[2] === '', 'an empty title posted ' + JSON.stringify(titles));
 await until(() => !visible(field()), 'the field to close once the empty title was taken');
 window.fetch = real;
 pass();
});
