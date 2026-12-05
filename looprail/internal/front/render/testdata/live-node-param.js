// live-node-param.js opens the live page of rows.toml at
// ?node=region@1[0]/zones, as the simple page's "See zones on the Line"
// links to it, and checks the page opens that node's detail once the run's
// steps came.
document.addEventListener('DOMContentLoaded', async function () {
 const at = s => new Date(Date.UTC(2026, 10, 12, 1, 0, s)).toISOString();
 const view = (name, status, kind) => ({ name, path: name.replace(/\[\d+\]/g, ''), kind: kind || 'shell', status, loops: 1, started: at(0), finished: status === 'running' ? undefined : at(5) });
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(window.looprailModal.open() === null, 'a modal opened before the steps came');
 await send({
  type: 'snapshot', run: { state: 'running', loop: 'rows', inputs: { '': {} } }, requests: [], steps: [
   view('plan', 'passed'), view('check', 'passed', 'shell-gate'),
   Object.assign(view('region', 'running', 'looprail'), { labels: ['{"region":"eu"}'] }),
   view('region[0]/zones', 'passed'), view('region[0]/zone', 'running', 'looprail')
  ]
 });
 await until(() => window.looprailModal.open() !== null, 'the detail of region[0]/zones');
 pass();
});
