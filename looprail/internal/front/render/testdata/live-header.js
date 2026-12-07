// live-header.js feeds the live page of ship.toml the run of a busy
// looprail and checks its header. The meters: shell 4/4 with 19 waiting
// first, in the one colour of a saturated limit, the idle dimmed, the
// agent. prefix dropped, and what a screen reader hears. The stat groups
// of the steps, the tokens and the code. The identity line: the short run
// id, no absolute path in the text, the chips that show a path relative
// to the folder the run started in, in a tip under the chip that stays
// while it has the focus, and copy the absolute one through the page's
// one clipboard helper, and the
// description that opens to its full text. Then the edge cases of the bar
// and each state of the run, at every width with no overflow, in both
// themes.
window.testDesign.description = 'Takes every open issue whose project Status is Planned Next, has one agent sort each into simple, complex, needs-scoping or later, moves each ticket where it belongs, and runs the simple ones and then the complex ones, one wave at a time, until none is left.';
const copied = [];
Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: text => { copied.push(text); return Promise.resolve(); } } });

document.addEventListener('DOMContentLoaded', async function () {
 const live = looprail.live;
 const visible = e => !!e && e.getClientRects().length > 0;
 const style = e => getComputedStyle(e);
 const words = () => $('#runbar .runtext').textContent, pill = () => $('#runbar .runstate');
 const meters = () => $$('#runbar .meter');
 const meter = key => $('#runbar .meter[data-limit="' + key + '"]');
 const stat = name => ($('#runbar .stat[data-stat="' + name + '"]') || { textContent: '' }).textContent;
 const head = () => $$('.vtitle').find(visible);
 const chip = name => /** @type {HTMLButtonElement} */ ($('.pathchip[data-chip="' + name + '"]', head()));
 const narrow = innerWidth < 900;
 const fits = what => {
  check(document.documentElement.scrollWidth <= innerWidth, what + ': the page is ' + document.documentElement.scrollWidth + 'px wide in ' + innerWidth + 'px');
  for (const row of $$('header.top > *').filter(visible)) check(row.scrollWidth <= row.clientWidth + 1, what + ': the header\'s ' + row.className + ' overflows: ' + row.scrollWidth + ' > ' + row.clientWidth);
 };
 await until(() => document.body.dataset.rail === 'on', 'the Line view');

 const root = '/home/ari/Projects/SkyG/looprails', dir = root + '/.tmp/agents/looprail/runs/planned-next-74d1034453af', checkpoint = dir + '/checkpoint.json';
 const steps = [];
 const add = (status, n) => { for (let i = 0; i < n; i++) steps.push({ name: status + i, path: status + i, kind: 'agent', status }); };
 add('running', 31);
 add('passed', 260);
 add('skipped', 27);
 steps[0].tokens = { in: 39.7e6, out: 459.3e3, context: 419.5e3 };
 const limits = {
  'agent.claude-agent-acp': { max: 8, in_use: 3 }, 'agent.codex-acp': { max: 8, in_use: 0 }, 'agent.grok': { max: 8, in_use: 0 },
  operator: { max: 5, in_use: 0 }, shell: { max: 4, in_use: 4, waiting: 19 },
 };
 const run = { state: 'running', loop: 'planned-next', root, dir, checkpoint, changes: { added: 2677, removed: 196, files_edited: 59, files_read: 95 } };
 await send({ type: 'snapshot', run, steps, requests: [], limits });

 // Slots & totals starts folded to one line: the busy slots, the context
 // and the code; its chevron opens it, and the address says so.
 const fold = $('#runbar .fold[data-fold="slots"]');
 check(!visible($('#runbar .runmeters')) && visible(fold) && fold.getAttribute('aria-expanded') === 'false', 'Slots & totals does not start folded');
 check($('#runbar .foldsum.slots').textContent === '7/33 busy · 419.5k ctx · +2677 −196', 'the folded line reads ' + $('#runbar .foldsum.slots').textContent);
 click(fold);
 check(fold.getAttribute('aria-expanded') === 'true' && visible($('#runbar .runmeters')) && !visible($('#runbar .foldsum.slots')) && new URLSearchParams(location.search).get('open') === 'slots', 'the chevron did not open Slots & totals: ' + location.search);

 // The meters: shell, saturated, first and loudest; the idle dimmed.
 const names = meters().map(m => $('.mname', m).textContent);
 check(names.join() === 'shell,claude-agent-acp,codex-acp,grok,operator', 'the meters read ' + names);
 const shell = meter('shell'), claude = meter('agent.claude-agent-acp');
 check(shell.classList.contains('full') && $('.mcount', shell).textContent === '4/4' && $('.mwait', shell).textContent === '+19', 'shell is not shown full with 19 waiting: ' + shell.textContent);
 check(claude.title === 'agent.claude-agent-acp' && !claude.classList.contains('full') && !claude.classList.contains('idle'), 'claude-agent-acp is ' + claude.className + ', titled ' + claude.title);
 ['agent.codex-acp', 'agent.grok', 'operator'].forEach(k => check(meter(k).classList.contains('idle'), k + ' is not dimmed'));
 check(style($('.mcount', shell)).color !== style($('.mcount', claude)).color, 'shell is the colour of a meter in use');
 check(style($('.mcount', meter('agent.grok'))).color !== style($('.mcount', claude)).color, 'an idle meter is the colour of one in use');
 check(style($('.mfill', shell)).backgroundColor === style($('.mwait', shell)).backgroundColor, 'the full bar and its badge are not one colour');
 check(style($('.mfill', shell)).backgroundColor !== style($('.mfill', claude)).backgroundColor, 'the full bar is the colour of a bar in use');
 check($('.mfill', shell).style.width === '100%' && $('.mfill', claude).style.width === '38%', 'the bars fill ' + $('.mfill', shell).style.width + ' and ' + $('.mfill', claude).style.width);
 check(style($('.mcount', shell)).fontVariantNumeric.includes('tabular-nums'), 'the meters\' numbers are not tabular');
 // A screen reader reads each meter's name, used, max and waiting, and
 // none of what only shows it.
 check($('.sronly', shell).textContent === ', 4 of 4 in use, 19 waiting' && $('.sronly', claude).textContent === ', 3 of 8 in use, 0 waiting', 'a screen reader hears ' + $('.sronly', shell).textContent);
 ['.mbar', '.mcount', '.mwait'].forEach(sel => check($(sel, shell).getAttribute('aria-hidden') === 'true', sel + ' is read out'));
 check($('#runbar .runmeters').getAttribute('role') === 'list' && shell.getAttribute('role') === 'listitem', 'the meters are no list');

 // The stat groups, and no text in the bar beside them: the status bar's
 // progress bar shows the steps.
 check(!$('#runbar .stat[data-stat="steps"]'), 'the bar counts the steps');
 check(stat('tokens') === 'tokens 39.70M in · 459.3k out · 419.5k ctx', 'TOKENS reads ' + stat('tokens'));
 check(stat('code') === 'code +2677 −196 · 59 edited · 95 read', 'CODE reads ' + stat('code'));
 check(!visible($('#runbar .runtext')), 'the bar says ' + words() + ' beside its meters');
 const groups = $$('#runbar .stat');
 // Under 1100px the meters take a row of their own under the pill, and on
 // a phone the stat groups stack.
 if (innerWidth <= 1100) check($('#runbar .runmeters').getBoundingClientRect().top >= pill().getBoundingClientRect().bottom - 1, 'the meters do not wrap under the pill');
 else check(Math.abs(shell.getBoundingClientRect().top - pill().getBoundingClientRect().top) < 12, 'the meters are not beside the pill');
 if (narrow) {
  check(groups[1].getBoundingClientRect().top >= groups[0].getBoundingClientRect().bottom - 1, 'the stat groups do not stack');
 } else {
  check(Math.abs(groups[1].getBoundingClientRect().top - groups[0].getBoundingClientRect().top) < 2, 'the stat groups do not share a row');
 }
 fits('the busy run');

 // The identity line: name, short id and no absolute path.
 check(visible($('.runtitle', head())) && $('.runtitle', head()).textContent === 'ship' && $('.top .lrname').textContent === 'ship', 'the title row reads ' + $('.runtitle', head()).textContent);
 check($('.top .runid code').textContent === '74d1034' && $('.top .runid').title === 'run 74d1034453af', 'the run id reads ' + $('.top .runid').textContent);
 check(!$('header.top').textContent.includes(root) && !$('header.top').textContent.includes('checkpoint.json'), 'the header shows a path: ' + $('header.top').textContent);
 check(!$('.runcheckpoint') && !$('.rundir'), 'the header still has the old path text');

 // The chips are buttons with the path relative to the root, which shows
 // on focus and on hover, and a click copies the absolute path.
 ['toml', 'run', 'checkpoint'].forEach(n => check(visible(chip(n)) && chip(n).tagName === 'BUTTON' && chip(n).type === 'button' && chip(n).tabIndex === 0, 'the ' + n + ' chip is no button'));
 const rs = ['toml', 'run', 'checkpoint'].map(n => chip(n).getBoundingClientRect());
 const apart = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1;
 check(apart(rs[0], rs[1]) && apart(rs[1], rs[2]) && apart(rs[0], rs[2]) && rs[0].left < rs[1].left && rs[1].left < rs[2].left, 'the chips overlap: ' + rs.map(r => Math.round(r.left) + '..' + Math.round(r.right)).join(', '));
 check(rs.every(r => r.left >= 0 && r.right <= innerWidth), 'a chip runs off the page');
 check(chip('run').dataset.rel === '.tmp/agents/looprail/runs/planned-next-74d1034453af' && chip('checkpoint').dataset.rel === '.tmp/agents/looprail/runs/planned-next-74d1034453af/checkpoint.json', 'the chips are relative as ' + chip('run').dataset.rel);
 check(chip('toml').dataset.rel === '…/looprails/ship.toml', 'a looprail file outside the root shows as ' + chip('toml').dataset.rel);
 // A path outside the root is short as every short path of the page is.
 const K = looprail.kit;
 check(chip('toml').dataset.rel === K.short(live.design().path) && K.short('/tmp/x') === '/tmp/x' && K.short(['a', 'b', 'c']) === '…/b/c', 'the header shortens a path its own way: ' + K.short('/tmp/x'));
 check(chip('run').getAttribute('aria-label') === 'run: copy the absolute path of the run folder, .tmp/agents/looprail/runs/planned-next-74d1034453af', 'the run chip is labelled ' + chip('run').getAttribute('aria-label'));
 const tip = $('.chiptip', head());
 chip('checkpoint').focus();
 check(visible(tip) && tip.textContent === chip('checkpoint').dataset.rel, 'focusing the checkpoint chip shows ' + tip.textContent);
 const tb = tip.getBoundingClientRect();
 check(tb.left >= 0 && tb.right <= innerWidth + 1, 'the tip runs off the page: ' + tb.left + '..' + tb.right);
 chip('checkpoint').blur();
 check(!visible(tip), 'the tip stays once the chip lost the focus');
 chip('run').dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
 check(visible(tip) && tip.textContent === chip('run').dataset.rel, 'hovering the run chip shows ' + tip.textContent);
 chip('run').dispatchEvent(new MouseEvent('mouseout', { bubbles: true }));
 check(!visible(tip), 'the tip stays once the pointer left');
 // The tip sits under the chip it is for, moved left only as far as the
 // identity line needs it to be.
 const line = $('.idline', head()).getBoundingClientRect();
 for (const n of ['toml', 'run', 'checkpoint']) {
  chip(n).focus();
  const cb = chip(n).getBoundingClientRect(), b = tip.getBoundingClientRect(), left = Math.max(line.left, Math.min(cb.left, line.right - b.width));
  check(visible(tip) && tip.textContent === chip(n).dataset.rel, 'focusing the ' + n + ' chip shows ' + tip.textContent);
  check(Math.abs(b.left - left) < 2 && b.top >= cb.bottom - 1 && b.top - cb.bottom < 16, 'the ' + n + ' tip is at ' + Math.round(b.left) + ',' + Math.round(b.top) + ', not under its chip at ' + Math.round(cb.left) + ',' + Math.round(cb.bottom));
  check(b.left >= line.left - 1 && b.right <= line.right + 1, 'the ' + n + ' tip leaves the identity line: ' + Math.round(b.left) + '..' + Math.round(b.right));
 }
 // A focused chip keeps its tip once the pointer left it, or left another
 // chip that showed its own.
 chip('checkpoint').dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
 chip('checkpoint').dispatchEvent(new MouseEvent('mouseout', { bubbles: true }));
 check(visible(tip) && tip.textContent === chip('checkpoint').dataset.rel, 'the focused checkpoint chip lost its tip when the pointer left it');
 chip('run').dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
 check(visible(tip) && tip.textContent === chip('run').dataset.rel, 'hovering the run chip beside the focused one shows ' + tip.textContent);
 chip('run').dispatchEvent(new MouseEvent('mouseout', { bubbles: true }));
 check(visible(tip) && tip.textContent === chip('checkpoint').dataset.rel && Math.abs(tip.getBoundingClientRect().top - chip('checkpoint').getBoundingClientRect().bottom) < 16, 'the focused checkpoint chip did not get its tip back: ' + tip.textContent);
 chip('checkpoint').blur();
 check(!visible(tip), 'the tip stays once the chip lost the focus and the pointer');
 click(chip('run'));
 await until(() => copied.length === 1, 'the run folder copied');
 check(copied[0] === dir, 'the run chip copied ' + copied[0]);
 await until(() => chip('run').textContent === 'copied', 'the run chip to flash copied');
 check(chip('run').classList.contains('copied') && $('.chipsaid', head()).textContent === 'Copied the absolute path of the run folder.', 'a screen reader hears ' + $('.chipsaid', head()).textContent);
 await until(() => chip('run').textContent === 'run' && !chip('run').classList.contains('copied'), 'the run chip to read run again');
 click(chip('checkpoint'));
 click(chip('toml'));
 await until(() => copied.length === 3, 'the checkpoint and the looprail file copied');
 check(copied[1] === checkpoint && copied[2] === live.design().path && live.design().path.endsWith('/ship.toml'), 'the chips copied ' + copied.join(', '));
 // On a page the clipboard API refuses, a chip copies through the page's
 // one clipboard helper, and says so when that fails too.
 const clipboard = navigator.clipboard, execCommand = document.execCommand, picked = [];
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: () => Promise.reject(new Error('refused')) } });
 document.execCommand = cmd => { const f = document.activeElement; picked.push(cmd + ':' + (f instanceof HTMLTextAreaElement ? f.value : '')); return false; };
 click(chip('run'));
 await until(() => chip('run').textContent === 'not copied', 'the run chip to say it did not copy');
 check(picked.join() === 'copy:' + dir && chip('run').classList.contains('uncopied') && $('.chipsaid', head()).textContent === 'Could not copy the path of the run folder: ' + dir, 'a chip the clipboard refused says ' + $('.chipsaid', head()).textContent + ' after ' + picked.join());
 Object.defineProperty(navigator, 'clipboard', { configurable: true, value: clipboard });
 document.execCommand = execCommand;
 await until(() => chip('run').textContent === 'run', 'the run chip to read run again');

 // The description is one line until a click or Enter opens it.
 const lead = $('.top .lead');
 check(lead.title === window.testDesign.description && lead.getAttribute('aria-expanded') === 'false', 'the description has no title to fall back on');
 const shut = lead.getBoundingClientRect().height;
 check(style(lead).whiteSpace === 'nowrap' && lead.scrollWidth > lead.clientWidth, 'the description is not one cut line: ' + style(lead).whiteSpace + ' ' + lead.scrollWidth + ' ' + lead.clientWidth + ' ' + innerWidth);
 click(lead);
 check(lead.getAttribute('aria-expanded') === 'true' && lead.getBoundingClientRect().height > shut * 1.5, 'a click did not open the description');
 lead.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
 check(lead.getAttribute('aria-expanded') === 'false' && lead.getBoundingClientRect().height === shut, 'Enter did not close the description');
 check(lead.tabIndex === 0 && lead.getAttribute('role') === 'button', 'the description takes no focus');

 // Both themes: the saturated colour stands out in each.
 for (const theme of ['light', 'dark']) {
  document.documentElement.dataset.theme = theme;
  check(style($('.mcount', shell)).color !== style($('.mcount', claude)).color, 'in the ' + theme + ' theme shell is the colour of a meter in use');
 }
 const dark = style($('.mwait', shell)).backgroundColor;
 document.documentElement.dataset.theme = 'light';
 check(style($('.mwait', shell)).backgroundColor !== dark, 'the badge is one colour in both themes');
 delete document.documentElement.dataset.theme;

 // The edge cases: a key with no cap shows no meter, a key with steps
 // waiting is saturated with slots free, saturated keys sort by name, a
 // huge count of tokens, and no changes.
 steps[0].tokens = { in: 3.2e9, out: 12, context: 0 };
 await send({ type: 'snapshot', run: Object.assign({}, run, { changes: undefined }), steps, requests: [],
  limits: { zeta: { max: 0, in_use: 3 }, 'agent.b': { max: 4, in_use: 1, waiting: 2 }, a: { max: 2, in_use: 2 }, c: { max: 2, in_use: 1 } } });
 check(meters().map(m => m.dataset.limit).join() === 'a,agent.b,c', 'the meters are ' + meters().map(m => m.dataset.limit));
 check(meter('agent.b').classList.contains('full') && $('.mwait', meter('agent.b')).textContent === '+2' && $('.mcount', meter('agent.b')).textContent === '1/4', 'a key with steps waiting and slots free is not saturated');
 check(stat('tokens') === 'tokens 3.20B in · 12 out', 'TOKENS of a huge run reads ' + stat('tokens'));
 check(!$('#runbar .stat[data-stat="code"]'), 'a run with no changes shows CODE');
 await send({ type: 'limits', limits: {} });
 check(!visible($('#runbar .runmeters')) && !meters().length, 'a run with no limits shows meters');
 fits('the edge cases');

 // Each state of the run keeps its words.
 await send({ type: 'limits', limits });
 await send({ type: 'run', run: Object.assign({}, run, { pause: 'pausing' }) });
 check(pill().textContent === 'pausing' && words() === 'pausing: the running steps finish, and no new step starts' && visible($('#runbar .runtext')), 'the pausing bar says ' + words());
 check(meters().length === 5, 'the pausing bar shows no meters');
 await send({ type: 'run', run: Object.assign({}, run, { pause: 'paused' }) });
 await send({ type: 'request', request: { id: 'r1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?' } });
 await send({ type: 'request', request: { id: 'r2', kind: 'question', step: 'docs', path: 'docs', ask: 'Ship it?' } });
 check(words() === 'paused: no step runs until the run is resumed · the run waits for 2 answers', 'the paused bar says ' + words());
 fits('the paused run');
 await send({ type: 'closed', id: 'r1' });
 await send({ type: 'closed', id: 'r2' });
 await send({ type: 'run', run });
 check(!visible($('#runbar .runtext')), 'the bar still says ' + words());
 window.feed.onerror();
 await until(() => pill().textContent === 'reconnecting', 'the bar to say it reconnects');
 check(words() === 'Lost the connection to the run. Reconnecting.' && !visible($('#runbar .runmeters')) && !visible($('#runbar .runstats')), 'the reconnecting bar shows ' + $('#runbar').textContent);
 await send({ type: 'snapshot', run, steps, requests: [], limits });
 check(pill().textContent === 'running' && meters().length === 5, 'the bar did not come back');
 const resume = 'looprail resume ' + dir;
 await send({ type: 'run', run: Object.assign({}, run, { state: 'done', exit: 1, end: 'cancelled', verdict: 'a signal or its client stopped it', resume }) });
 check(pill().textContent === 'cancelled' && pill().classList.contains('is-end'), 'the ended bar shows ' + pill().textContent);
 check(words().startsWith('The run was cancelled, exit 1: a signal or its client stopped it while steps running0, running1, running2 and 28 more ran. To continue it, run ') && $('#runbar .runtext code').textContent === resume, 'the ended bar says ' + words());
 check(!visible($('#runbar .runmeters')) && visible($('#runbar .runstats')), 'the ended bar shows its meters, or no stat groups');
 check(stat('code') === 'code +2677 −196 · 59 edited · 95 read', 'the ended bar counts ' + stat('code'));
 fits('the ended run');
 pass();
});
