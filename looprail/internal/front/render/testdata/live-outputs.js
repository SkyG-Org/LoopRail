// live-outputs.js feeds the live page of ship.toml a run and checks that
// what the run produced shows once it is over: nothing while the run goes,
// then a row per output of the looprail, by name, with its value whole, a
// list or an object as JSON, a failed run's partial outputs too, and gone
// again for a run that has none.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const box = () => $('#runouts');
 const rows = () => $$('.rout', box()).map(r => r.dataset.output + '=' + $('.rout-value', r).textContent);
 const steps = [{ name: 'code', path: 'code', kind: 'agent', status: 'passed' }];

 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(!!box() && !visible(box()), 'the outputs show before any run');
 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1' }, steps, requests: [], limits: {} });
 check(!visible(box()), 'the outputs show while the run goes');

 const outputs = { artifact: 'out/app', files: ['a', 'b'], report: 'one\ntwo' };
 await send({ type: 'run', run: { state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit: 1, verdict: 'a step failed', outputs } });
 await until(() => visible(box()), 'the outputs once the run is over');
 const got = rows();
 check(got.length === 3 && got[0] === 'artifact=out/app' && got[1] === 'files=[\n  "a",\n  "b"\n]' && got[2] === 'report=one\ntwo', 'the outputs are ' + JSON.stringify(got));
 check($$('.rout-copy', box()).length === 3, 'a row has no copy button');

 await send({ type: 'run', run: { state: 'done', loop: 'ship', dir: '/tmp/runs/ship-1', exit: 0, verdict: 'every step passed' } });
 await until(() => !visible(box()), 'the outputs to go with a run that has none');
 pass();
});
