// live-opfeed.js lends the scripts that show the run's operator at work on
// the live V2 page what they share, as window.looprailOp, from the turns
// looprailLive.work() and turns() hold:
//
//   purpose(t)        What the turn t is for, in a few words.
//   doing(t)          What it does now: its latest tool call as plain
//                     words, else the first clause of its latest thought or
//                     message, else what it is for.
//   outcome(t)        How a turn that ended ended, in a word or two.
//   trail(lines, key) Its lines drawn as an agent step's feed is.
//   status(t, how)    A one-line status of the turn t: a spinner, operator,
//                     what it does, how long it has gone, watch when
//                     how.watch is set and stop when how.stop is, with a
//                     popover of its last 5 lines. paint(e, t) updates one.
//   stopping(b, id)   Posts the stop of turn id from the button b.
//   how(n, into)      Reads the transcript of turn n into into, once.
//   howFold(n)        A closed fold, How the operator got there, that
//                     reads the transcript of turn n when it opens.
//   mark()            The mark on what the operator wrote.
//   nameOf(t)         The step a turn is about, with its item.
//
// A stop button carries data-op-stop with the turn's id, and a watch link
// opens the Ask Operator view; both bind by delegation on document.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var LAST = 5;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function mark() { return el('span', 'op-mark', 'operator'); }

  function nameOf(t) { return (t.step || '') + (t.item !== undefined && t.item !== null ? '[' + t.item + ']' : ''); }

  function purpose(t) {
    var on = nameOf(t);
    switch (t.kind) {
      case 'investigation': return 'investigating ' + (on || 'a failure');
      case 'note': return on ? 'writing a note on ' + on : 'writing a note on the run';
      case 'stuck_check': return 'checking on ' + (on || 'a step');
      case 'answer': return 'answering a question';
      case 'reflection': return 'reflecting on the run';
    }
    return 'taking a turn';
  }

  // The operator's tools, as its tool server names them, in plain words.
  var TOOLS = {
    run_status: 'reading the run\'s state', run_events: 'reading the run\'s events', run_question: 'reading the question',
    run_capacity: 'checking the run\'s capacity', run_inputs: 'reading the inputs', run_outputs: 'reading the outputs',
    run_file: 'reading the looprail', run_brief: 'reading a brief', log_read: 'reading the log', log_search: 'searching the logs',
    log_summary: 'summing up the log', log_fix: 'reading a fix step\'s log', repo_list: 'listing the repo', repo_read: 'reading the repo',
    repo_git_status: 'looking at git status', repo_git_log: 'reading the git log', repo_git_diff: 'reading the git diff',
    session_transcript: 'reading an agent\'s transcript', notes_read: 'reading its notes', notes_write: 'writing a note',
    script_write: 'writing a script', script_run: 'running a script', script_list: 'listing its scripts',
    propose_answer: 'proposing an answer', propose_fix_step: 'proposing a fix step', propose_loop_change: 'proposing a loop change',
    request_access: 'asking for access', give_up: 'giving up', respond: 'writing its answer'
  };
  var TOOL = new RegExp('(?:^|__|[^a-z_])(' + Object.keys(TOOLS).sort(function (a, b) { return b.length - a.length; }).join('|') + ')(?![a-z_])');

  function toolWords(title, t) {
    var m = TOOL.exec(title);
    if (!m) return 'calling ' + title;
    var words = TOOLS[m[1]], on = nameOf(t);
    if (on && /^log_/.test(m[1])) words += ' of ' + on;
    return words;
  }

  // clause is the start of a thought or message, up to its first stop.
  function clause(text) {
    var s = String(text || '').replace(/[*_`#>]/g, '').trim().split(/[.;:!?\n]/)[0].trim();
    if (s.length > 60) s = s.slice(0, 59).replace(/\s+\S*$/, '') + '…';
    return s.charAt(0).toLowerCase() + s.slice(1);
  }

  function doing(t) {
    var lines = (t && t.lines) || [];
    for (var i = lines.length - 1; i >= 0; i--) {
      var l = lines[i], text = String(l.text || '');
      var m = l.kind === 'tool' && /^(call|done|failed): ([\s\S]*)$/.exec(text);
      if (m) return toolWords(m[2], t);
      if ((l.kind === 'thought' || l.kind === 'message') && clause(text)) return clause(text);
    }
    return t && t.started ? purpose(t) : 'queued';
  }

  function outcome(t) {
    if (t.kind === 'investigation' && t.verdict) return { answer: 'answered', give_up: 'no answer', stopped: 'stopped' }[t.verdict] || t.verdict;
    switch (t.outcome) {
      case 'done': return t.kind === 'answer' ? 'answered' : 'done';
      case 'stopped': return 'stopped';
      case 'cancelled': return 'cancelled';
      case 'ran_out': return 'ran out';
      case 'failed': return 'error';
    }
    return t.ended ? 'ended' : 'interrupted';
  }

  function trail(lines, key) {
    var d = window.looprailDetail;
    var feed = (lines || []).map(function (l) { return { kind: l.kind === 'looprail' ? 'log' : l.kind, text: l.text }; });
    if (d && d.feed) return d.feed(feed, key);
    var box = el('div', 'lv-feed');
    feed.forEach(function (l) { box.append(el('div', 'lv-l lv-' + l.kind, l.text)); });
    return box;
  }

  function since(t) { return t.started || t.queued || ''; }

  function viewLink() {
    var a = document.querySelector('.modes .opmode');
    return a ? a.getAttribute('href') : '#';
  }

  function status(t, how) {
    var e = el('div', 'lop-status');
    e.tabIndex = 0;
    e.setAttribute('role', 'status');
    var spin = el('span', 'lop-spin');
    spin.setAttribute('aria-hidden', 'true');
    var words = el('span', 'lop-doing');
    words.append(el('span', 'lop-now'));
    var clock = el('span', 'lop-clock');
    e.append(spin, mark(), el('span', 'lop-dot', '·'), words, clock);
    if (how && how.watch) {
      var w = el('a', 'lop-watch', 'watch');
      w.href = viewLink();
      w.title = 'Watch the operator work, in the Ask Operator view';
      e.append(w);
    }
    if (how && how.stop) {
      var b = el('button', 'btn lop-stop', '✕ stop');
      b.type = 'button';
      b.title = 'Stop the operator\'s turn: it stops without an answer';
      e.append(b);
    }
    e.append(el('div', 'lop-pop'));
    paint(e, t);
    return e;
  }

  function paint(e, t) {
    e.dataset.turn = t.id;
    e.classList.toggle('is-queued', !t.started);
    var now = /** @type {HTMLElement} */ (e.querySelector('.lop-now')), words = t.started ? doing(t) : 'queued';
    if (now.textContent !== words) {
      var next = el('span', 'lop-now', words);
      now.replaceWith(next);
    }
    var clock = /** @type {HTMLElement} */ (e.querySelector('.lop-clock'));
    clock.dataset.since = since(t);
    clock.textContent = live.elapsed(since(t));
    var b = /** @type {HTMLElement} */ (e.querySelector('.lop-stop'));
    if (b) b.dataset.opStop = t.id;
    var pop = /** @type {HTMLElement} */ (e.querySelector('.lop-pop')), last = (t.lines || []).slice(-LAST);
    var sig = t.id + '|' + last.map(function (l) { return l.n + ':' + String(l.text).length; }).join(',');
    if (pop.dataset.sig === sig) return;
    pop.dataset.sig = sig;
    pop.replaceChildren(last.length ? trail(last, 'pop|' + t.id) : el('p', 'lv-more', t.started ? 'Nothing yet.' : 'It waits for the turn before it.'));
  }

  function stopping(b, id) {
    if (b.disabled) return;
    b.disabled = true;
    live.stop(id).then(function (res) {
      if (res.status === 200) return;
      b.disabled = false;
      b.title = (res.body && res.body.error) || 'The operator did not stop (' + res.status + ').';
    });
  }

  var read = new Map();
  function how(n, into) {
    var got = read.get(n);
    if (got) { fillHow(into, got); return; }
    into.replaceChildren(el('p', 'lv-more', 'Reading the transcript.'));
    live.transcript(n).then(function (res) {
      var b = res.body || {};
      got = res.status === 200 ? { text: b.transcript || '' } : { error: b.error || 'The transcript could not be read (' + res.status + ').' };
      if (res.status === 200) read.set(n, got);
      if (into.isConnected) fillHow(into, got);
    });
  }

  function fillHow(into, got) {
    if (got.error) { into.replaceChildren(el('p', 'lv-more', got.error)); return; }
    var md = window.looprailMarkdown;
    into.replaceChildren(typeof md === 'function' ? md(got.text || 'The transcript is empty.') : el('pre', 'lrq-pre', got.text));
  }

  function howFold(n) {
    var d = el('details', 'lop-how');
    d.append(el('summary', '', 'How the operator got there'), el('div', 'lop-howbody'));
    d.addEventListener('toggle', function () { if (d.open) how(n, /** @type {HTMLElement} */ (d.lastChild)); });
    return d;
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-op-stop]'));
    if (b) { e.preventDefault(); stopping(b, b.dataset.opStop); return; }
    var w = /** @type {HTMLAnchorElement} */ (t && t.closest('.lop-watch'));
    if (w) {
      var shut = /** @type {HTMLElement} */ (document.querySelector('.lrq-sheet [data-lrq="dismiss"]'));
      if (shut && shut.isConnected && w.closest('.lrq-sheet')) { e.preventDefault(); shut.click(); location.hash = w.getAttribute('href'); }
      return;
    }
    var s = /** @type {HTMLElement} */ (t && t.closest('.lop-status'));
    if (s && !t.closest('a, button')) s.classList.toggle('is-open');
  });

  setInterval(function () {
    document.querySelectorAll('.lop-clock[data-since]').forEach(function (/** @type {HTMLElement} */ c) { c.textContent = live.elapsed(c.dataset.since); });
  }, 1000);

  window.looprailOp = { purpose: purpose, doing: doing, outcome: outcome, trail: trail, status: status, paint: paint, stopping: stopping, how: how, howFold: howFold, mark: mark, nameOf: nameOf };
})();
