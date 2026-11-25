// live-setup.js feeds the live page of setup.toml the run's limits
// and checks the Setup view, drawn from the run's design, names its agents
// and limits; its Limits table counts each key's slots in use and waiting
// as they change, and shows a key --limit set that the files do not, or
// set to another value, as from --limit; and the home's kind limits show.
document.addEventListener('DOMContentLoaded', async function () {
 const row = key => $('.setup tr[data-limit="' + key + '"]');
 const cells = key => ['lmax', 'lsrc', 'luse', 'lwait'].map(c => $('td.' + c, row(key)).textContent).join(' | ');

 await until(() => window.feed, 'the event source');
 location.hash = '#overview~setup';
 await until(() => document.body.dataset.mode === 'setup', 'the Setup view');
 check(cells('shell') === "4 | from the looprail's files | 0 | 0", 'shell before the run reads ' + cells('shell'));
 const agent = $('.setup .sitem[data-agent="coder"]');
 check(agent && $('.inname', agent).textContent === 'coder' && $('ol.llm li', agent), 'the Setup does not name the agent coder');
 check($('[data-el="setup"]') === $('.setup'), 'the Setup is not found by its data-el');

 await send({ type: 'snapshot', run: { state: 'running', loop: 'setup' }, steps: [], requests: [], limits: { shell: { max: 2, in_use: 2, waiting: 1 } }, kinds: { agent: 30, shell: 80 } });
 await until(() => $('.setup .skinds'), 'the kind limits of the home');
 check($('.setup .skinds tbody').textContent === 'agent30shell80', 'the kind limits read ' + $('.setup .skinds tbody').textContent);
 await until(() => cells('shell') === '2 | from --limit | 2 | 1', 'shell from --limit, in use and waiting: ' + cells('shell'));
 check(row('shell').classList.contains('busy') && row('shell').classList.contains('waits'), 'shell is not marked busy and waiting');

 await send({ type: 'limits', limits: { shell: { max: 2, in_use: 1 }, 'agent.extra': { max: 5, in_use: 0 }, 'agent.grok': { in_use: 1 } } });
 await until(() => cells('shell') === '2 | from --limit | 1 | 0', 'shell after a slot freed: ' + cells('shell'));
 check(row('agent.extra') && cells('agent.extra') === '5 | from --limit | 0 | 0', 'agent.extra reads ' + (row('agent.extra') && cells('agent.extra')));
 check(cells('agent.grok') === 'no cap | nothing sets it: no cap | 1 | 0', 'agent.grok reads ' + cells('agent.grok'));
 check(cells('agent.claude-agent-acp') === "2 | from the looprail's files | 0 | 0", 'agent.claude-agent-acp reads ' + cells('agent.claude-agent-acp'));
 const keys = $$('.setup table.limits tbody tr').map(r => r.dataset.limit);
 check(keys.join(' ') === keys.slice().sort().join(' '), 'the keys are out of order: ' + keys);
 check(!row('shell').classList.contains('waits'), 'shell still waits');
 pass();
});
