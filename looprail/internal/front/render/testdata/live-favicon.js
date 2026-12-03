// live-favicon.js feeds the live page of ship.toml each state of a run and
// checks the tab's icon: the bot it was served with while the page
// connects, reconnects or heard no run, the green arrow while the run
// goes, its pupil circling its eye, the orange shield while a question, a
// failed step, the inputs form or a checkpoint is open, looking out,
// shrinking and blinking, also with other steps running, the still
// shield while the run is pausing or paused, the green disc once it
// passed, the red octagon once it failed, the brown square once it was
// cancelled, the amber triangle once it was interrupted, passed or failed
// from the exit when the server sends no end, and the bot again once
// looprail stopped following it with no exit known. The page writes the
// link's href only when the icon changes, and changes it with no animation
// frame, as in a hidden tab. An animated icon picks its frame from the
// clock, 4 a second while the tab shows and its own frames 1 a second
// while it is hidden, moves the same with reduced motion, and keeps a
// timer only while it moves. The test holds the clock, the tab's visibility and
// the reduced-motion setting, and counts the icon's timers.
(() => {
 // performance.now holds still until the test moves it. Animation frames,
 // the prelude's, run a second after it, so a glide of the Line ends at
 // its first frame.
 let clock = 0;
 performance.now = () => clock;
 const frame = window.requestAnimationFrame;
 window.requestAnimationFrame = cb => frame(() => cb(clock + 1000));

 // iconTimers are the icon's timers set and not yet run or cleared.
 const setTimer = window.setTimeout.bind(window), clearTimer = window.clearTimeout.bind(window);
 const iconTimers = new Set();
 window.setTimeout = (fn, ms, ...rest) => {
  if (typeof fn !== 'function' || fn.name !== 'stepIcon') return setTimer(fn, ms, ...rest);
  const id = setTimer(() => { iconTimers.delete(id); fn(); }, ms);
  iconTimers.add(id);
  return id;
 };
 window.clearTimeout = id => { iconTimers.delete(id); clearTimer(id); };

 let hidden = false;
 Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
 const hide = h => { hidden = h; document.dispatchEvent(new Event('visibilitychange')); };

 const motion = { matches: false, media: '(prefers-reduced-motion: reduce)', hearers: [], addEventListener(type, fn) { this.hearers.push(fn); }, removeEventListener() {}, addListener(fn) { this.hearers.push(fn); }, removeListener() {} };
 const matchMedia = window.matchMedia.bind(window);
 window.matchMedia = q => q === motion.media ? /** @type {any} */ (motion) : matchMedia(q);
 const reduce = on => { motion.matches = on; motion.hearers.forEach(fn => fn({ matches: on })); };

 document.addEventListener('DOMContentLoaded', async function () {
  const link = /** @type {HTMLLinkElement} */ ($('link[rel="icon"]'));
  check(!!link && $$('link[rel="icon"]').length === 1, 'the page has not one icon link');
  const bot = link.getAttribute('href'), icons = window.looprailIcons, frames = window.looprailFrames;
  check(bot.startsWith('data:image/svg+xml;base64,'), 'the served icon is ' + bot.slice(0, 40));
  for (const name of ['running', 'waiting', 'passed', 'failed', 'cancelled', 'interrupted']) {
   check(typeof icons[name] === 'string' && icons[name].startsWith('data:image/svg+xml;base64,') && icons[name] !== bot, 'the page has no ' + name + ' icon');
  }
  for (const name of ['running', 'waiting']) {
   check(Array.isArray(frames[name]) && frames[name].length === 8 && frames[name].every(f => f.startsWith('data:image/svg+xml;base64,') && f !== icons[name] && f !== bot), 'the page has not 8 ' + name + ' frames');
  }
  // name is the icon the tab shows: an icon by its name, a frame as
  // running:3, the bot as bot.
  const name = () => {
   const href = link.getAttribute('href');
   const icon = Object.keys(icons).find(k => icons[k] === href);
   if (icon) return icon;
   for (const k of Object.keys(frames)) if (frames[k].includes(href)) return k + ':' + frames[k].indexOf(href);
   return href === bot ? 'bot' : href;
  };
  let writes = 0;
  const observer = new MutationObserver(list => { writes += list.length; });
  observer.observe(link, { attributes: true, attributeFilter: ['href'] });
  // written is how many times the href was written, with the writes the
  // observer holds and has not yet reported.
  const written = () => { writes += observer.takeRecords().length; return writes; };
  // shows says the tab shows want, named as name names it. Frames that
  // draw the same picture, as the waiting icon's looking out, are one href.
  const shows = want => {
   const [icon, i] = want.split(':');
   return link.getAttribute('href') === (want === 'bot' ? bot : i === undefined ? icons[icon] : frames[icon][+i]);
  };
  const is = (want, what) => check(shows(want), what + ' shows the ' + name() + ' icon, not ' + want);
  const timers = (want, what) => check(iconTimers.size === want, what + ' keeps ' + iconTimers.size + ' icon timers, not ' + want);
  const deliver = m => window.feed.onmessage({ data: JSON.stringify(m) });
  // tick moves the clock on and waits for the icon's timer to show want.
  const tick = async (ms, want, what) => {
   clock += ms;
   await until(() => shows(want), what + ' showing ' + want + ', not ' + name());
  };

  // Connecting, and a snapshot with no run in it, keep the bot.
  await until(() => document.body.dataset.rail === 'on', 'the Line view');
  is('bot', 'a page that is connecting');
  await send({ type: 'snapshot', steps: [], requests: [] });
  is('bot', 'a page that heard no run');
  timers(0, 'a page that heard no run');

  const run = { state: 'running', loop: 'ship' };
  const step = (s, status) => ({ name: s, path: s, kind: 'agent', status });
  await send({ type: 'snapshot', run, steps: [step('code', 'running')], requests: [] });
  is('running:0', 'a run that goes');
  timers(1, 'a run that goes');

  // A paint that changes nothing writes nothing.
  let n = writes;
  await send({ type: 'step', step: step('code', 'passed') });
  await send({ type: 'step', step: step('lint', 'running') });
  await send({ type: 'limits', limits: { agents: { max: 2, in_use: 1 } } });
  check(writes === n, 'paints that kept the icon wrote its href ' + (writes - n) + ' times');

  // Each request waits, also while other steps run, and the last one
  // answered brings the arrow back.
  const requests = [
   { id: 'q1', kind: 'question', step: 'review', path: 'review', ask: 'Ship it?', choices: ['yes', 'no'] },
   { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed. Continue, or stop?', choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1' } },
   { id: 'i1', kind: 'inputs', fields: [] },
   { id: 'c1', kind: 'checkpoint', dir: '/tmp/runs/ship-1' }
  ];
  for (const r of requests) {
   await send({ type: 'request', request: r });
   is('waiting:0', 'an open ' + r.id);
   await send({ type: 'closed', id: r.id });
   is('running:0', 'a run with ' + r.id + ' answered');
  }
  await send({ type: 'request', request: requests[0] });
  await send({ type: 'request', request: requests[3] });
  n = writes;
  await send({ type: 'step', step: step('lint', 'running') });
  is('waiting:0', 'a run with two requests open and a step running');
  await send({ type: 'closed', id: 'q1' });
  is('waiting:0', 'a run with one of two requests answered');
  check(writes === n, 'requests that kept the icon wrote its href ' + (writes - n) + ' times');
  await send({ type: 'closed', id: 'c1' });
  is('running:0', 'a run with its last request answered');
  check(writes === n + 1, 'the arrow coming back wrote the href ' + (writes - n) + ' times');

  // A run a person pauses waits, still, until it is resumed.
  await send({ type: 'run', run: Object.assign({}, run, { pause: 'pausing' }) });
  is('waiting', 'a pausing run');
  timers(0, 'a pausing run');
  await send({ type: 'run', run: Object.assign({}, run, { pause: 'paused' }) });
  is('waiting', 'a paused run');
  await send({ type: 'run', run });
  is('running:0', 'a resumed run');

  // The arrow's pupil circles its eye, a frame each quarter second from
  // when the run went on, and a timer that runs late skips the frames it
  // missed.
  n = written();
  for (let i = 1; i <= 8; i++) await tick(250, 'running:' + i % 8, 'the running icon ' + i * 250 + ' ms on');
  check(written() === n + 8, '8 running frames wrote the href ' + (writes - n) + ' times');
  await tick(750, 'running:3', 'a running icon whose timer ran 3 frames late');
  check(written() === n + 9, 'a late frame wrote the href ' + (writes - n - 8) + ' times');

  // However often the page paints, a shown tab writes 4 frames a second,
  // and no more.
  n = written();
  for (let ms = 0; ms < 2000; ms += 10) {
   clock += 10;
   deliver({ type: 'limits', limits: { agents: { max: 2, in_use: 1 } } });
  }
  check(written() === n + 8, 'a shown tab painted every 10 ms for 2 s wrote the href ' + (writes - n) + ' times, not 8');

  // A request opened shows the shield at once, looking out, shrinking twice
  // and blinking, and its answer brings the arrow back at once.
  deliver({ type: 'request', request: requests[0] });
  is('waiting:0', 'a question opened');
  timers(1, 'a question opened');
  for (let i = 1; i <= 8; i++) await tick(250, 'waiting:' + i % 8, 'the waiting icon ' + i * 250 + ' ms on');
  deliver({ type: 'closed', id: 'q1' });
  is('running:0', 'a question answered');

  // A hidden tab steps through its own frames, 1 a second: the pupil a
  // quarter turn at a time, the shield shrinking every other second.
  hide(true);
  is('running:0', 'a tab hidden');
  for (const f of [2, 4, 6, 0]) await tick(1000, 'running:' + f, 'a hidden running icon');
  n = written();
  for (let ms = 0; ms < 3000; ms += 10) {
   clock += 10;
   deliver({ type: 'limits', limits: { agents: { max: 2, in_use: 1 } } });
  }
  check(written() === n + 3, 'a hidden tab painted every 10 ms for 3 s wrote the href ' + (writes - n) + ' times, not 3');
  deliver({ type: 'request', request: requests[0] });
  is('waiting:0', 'a hidden tab with a question opened');
  await tick(1000, 'waiting:1', 'a hidden waiting icon');
  await tick(1000, 'waiting:0', 'a hidden waiting icon');
  deliver({ type: 'closed', id: 'q1' });
  is('running:0', 'a hidden tab with the question answered');
  hide(false);

  // Reduced motion changes nothing: the arrow and the shield step through
  // their frames at the same rate, and a change of the setting writes
  // nothing.
  is('running:0', 'a tab shown again');
  n = written();
  reduce(true);
  is('running:0', 'a run with reduced motion');
  timers(1, 'a run with reduced motion');
  check(written() === n, 'asking for reduced motion wrote the href ' + (writes - n) + ' times');
  for (let i = 1; i <= 8; i++) await tick(250, 'running:' + i % 8, 'the running icon with reduced motion ' + i * 250 + ' ms on');
  n = written();
  for (let ms = 0; ms < 1000; ms += 10) {
   clock += 10;
   deliver({ type: 'limits', limits: { agents: { max: 2, in_use: 1 } } });
  }
  check(written() === n + 4, 'a shown tab with reduced motion painted every 10 ms for 1 s wrote the href ' + (writes - n) + ' times, not 4');
  deliver({ type: 'request', request: requests[0] });
  is('waiting:0', 'a question with reduced motion');
  timers(1, 'a question with reduced motion');
  for (let i = 1; i <= 8; i++) await tick(250, 'waiting:' + i % 8, 'the waiting icon with reduced motion ' + i * 250 + ' ms on');
  deliver({ type: 'closed', id: 'q1' });
  is('running:0', 'an answer with reduced motion');
  n = written();
  reduce(false);
  is('running:0', 'a run with reduced motion no longer asked');
  timers(1, 'a run with reduced motion no longer asked');
  check(written() === n, 'no longer asking for reduced motion wrote the href ' + (writes - n) + ' times');

  // A hidden tab runs no animation frame, and its icon still follows each
  // event and a dropped connection at once.
  const raf = window.requestAnimationFrame, held = [];
  window.requestAnimationFrame = cb => { held.push(cb); return 0; };
  hide(true);
  deliver({ type: 'request', request: requests[0] });
  is('waiting:0', 'a hidden tab with a question open');
  deliver({ type: 'closed', id: 'q1' });
  is('running:0', 'a hidden tab with the question answered');
  window.feed.onerror();
  is('bot', 'a hidden tab that lost the run');
  timers(0, 'a hidden tab that lost the run');
  deliver({ type: 'run', run });
  is('running:0', 'a hidden tab that heard the run again');
  hide(false);
  window.requestAnimationFrame = raf;
  held.forEach(cb => raf(cb));

  // A dropped connection shows the bot until the page hears from the run.
  window.feed.onerror();
  await until(() => name() === 'bot', 'the bot while the page reconnects');
  await send({ type: 'snapshot', run, steps: [step('code', 'running')], requests: [requests[0]] });
  is('waiting:0', 'a reconnected run with a question open');

  // A run that ended shows its end, from its exit when the server sends
  // none, and one looprail stopped following with no exit the bot, each
  // still. An ended run closes what it asked. The snapshot is what the
  // page of status --web hears of a run that already ended.
  await send({ type: 'snapshot', run: { state: 'done', loop: 'ship', exit: 0, verdict: 'passed' }, steps: [step('code', 'passed')], requests: [] });
  is('passed', 'a run that ended with exit 0');
  timers(0, 'a run that ended with exit 0');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, verdict: 'failed: review rejected' } });
  is('failed', 'a run that ended with exit 1');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 130, verdict: 'killed' } });
  is('failed', 'a run that ended with exit 130');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, end: 'cancelled', verdict: 'a signal or its client stopped it' } });
  is('cancelled', 'a cancelled run');
  timers(0, 'a cancelled run');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 1, end: 'interrupted', verdict: 'its server went away' } });
  is('interrupted', 'an interrupted run');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', exit: 0, end: 'passed', verdict: 'every step passed or was skipped' } });
  is('passed', 'a run that passed');
  await send({ type: 'run', run: { state: 'done', loop: 'ship', verdict: 'looprail stopped following the run' } });
  is('bot', 'a run looprail stopped following');
  timers(0, 'a run looprail stopped following');
  pass();
 });
})();
