// live-gone.js feeds the live page of ship.toml a run with an operator
// that ended, whose events stay open, and checks that a Self-reflect whose
// post reaches no server, as once looprail exited, marks looprail gone:
// it shows no TypeError, greys out Self-reflect, the ask box and the
// title's pencil, each with a tooltip, and the run bar says so.
document.addEventListener('DOMContentLoaded', async function () {
 const live = looprail.live;
 const visible = e => !!e && e.getClientRects().length > 0;
 const named = (root, words) => $$('button', root).find(b => b.textContent === words);
 let posts = 0;
 const real = window.fetch;
 window.fetch = /** @type {any} */ ((/** @type {string} */ url, /** @type {{ body: string }} */ init) => {
  if (url !== 'reply') return real(url, init);
  posts++;
  return Promise.reject(new TypeError('Failed to fetch'));
 });

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 const run = { state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit: 1, verdict: 'a step failed', retitle: true, operator: { state: 'running', ask: true } };
 await send({ type: 'snapshot', run, steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'failed' }], requests: [], limits: {} });
 check(live.over() && !live.gone() && window.feed.readyState === 1, 'the ended run\'s page does not follow looprail');

 const head = () => $$('.vtitle').find(visible);
 const pen = () => /** @type {HTMLButtonElement} */ ($('.retitle', head()));
 check(visible(pen()) && !pen().disabled, 'the pencil does not show on the ended run');

 location.hash = $('.modes .opmode').getAttribute('href');
 const panel = $('.opview');
 await until(() => visible(panel), 'the Ask Operator view');
 const reflect = named(panel, 'Self-reflect');
 check(visible(reflect) && !reflect.disabled, 'Self-reflect does not show once the run ended');

 click(reflect);
 await until(() => live.gone(), 'the failed post to mark looprail gone');
 await until(() => reflect.disabled, 'Self-reflect greyed out');
 check(posts === 1, 'the page posted ' + posts + ' times');
 check(window.feed.readyState === 2, 'the page still follows looprail once it is gone');
 check(!document.body.textContent.includes('TypeError') && !$('.lop-reflect .lrq-msg', panel).textContent, 'the page shows ' + $('.lop-reflect', panel).textContent);
 check(reflect.title.includes('looprail runs reflect /tmp/runs/ship-1'), 'Self-reflect\'s tooltip is ' + reflect.title);
 const box = /** @type {HTMLTextAreaElement} */ ($('.lop-box', panel)), ask = $('.lop-ask button[type="submit"]', panel);
 check(box.disabled && ask.disabled && ask.title.includes('looprail runs ask'), 'the ask box is not greyed out');
 check(visible($('.lop-gone', panel)) && $('.lop-gone', panel).textContent.includes('looprail runs reflect /tmp/runs/ship-1'), 'the note does not show');
 check(!$('.lop-reflect .lop-status', panel), 'the failed reflection still waits');
 await until(() => $('#runbar .runtext').textContent.includes('looprail stopped serving this page.'), 'the bar to say looprail stopped');

 // The title no longer opens, and its pencil is greyed out.
 location.hash = '#overview~line';
 await until(() => visible(pen()), 'the pencil on the Line view');
 check(pen().disabled && pen().title.includes('looprail stopped serving this page'), 'the pencil once looprail stopped: ' + pen().disabled + ' ' + pen().title);
 pen().click();
 check(!visible($('.titlefield', head())), 'the title field opened once looprail stopped');
 check(posts === 1, 'a greyed-out control posted');
 pass();
});
