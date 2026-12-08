// live-served.js feeds the Expert page run --web serves, whose view stream
// of the Simple page's changes never delivers, a faked run, and checks its
// status bar: hidden while the Now strip is empty and no control shows,
// and shown with Pause and Stop… once the server offers them, so the run
// can be stopped before the view stream delivers or when it never does.
// It also checks that the page switch carries the sections a person opens.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const bar = () => $('header.top .nowbox'), kill = () => $('header.top .nowbox .runkill');
 const sw = () => $('.pageswitch a.simple-switch');
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' };
 const code = { name: 'code', path: 'code', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' };

 await send({ type: 'snapshot', run, steps: [code], requests: [], limits: {} });
 check(bar() && !$('[data-part="now"] > *', bar()), 'the Now strip is not empty');
 check(!visible(bar()), 'the empty status bar shows with no control in it');

 await send({ type: 'run', run: Object.assign({}, run, { controls: true }) });
 check(visible(bar()) && visible(kill()) && kill().textContent === 'Stop…', 'Stop… does not show before the view stream delivers');

 // The switch carries the open sections, and none once they fold again.
 check(sw().getAttribute('href') === 'simple', 'the switch reads ' + sw().getAttribute('href'));
 click($('header.top .fold[data-fold="inputs"]'));
 click($('header.top .fold[data-fold="now"]'));
 check(sw().getAttribute('href') === 'simple?open=inputs,now', 'the switch reads ' + sw().getAttribute('href'));
 click($('header.top .fold[data-fold="inputs"]'));
 click($('header.top .fold[data-fold="now"]'));
 check(sw().getAttribute('href') === 'simple', 'the switch reads ' + sw().getAttribute('href') + ' once every section folds');
 pass();
});
