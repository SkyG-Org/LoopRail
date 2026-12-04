// live-failure.js draws the failure modal of the live page: the one
// place a person reads a failed step and answers it. A failure is a
// question that carries its failure. The modal holds a
// header with the step, its kind and how long it ran, and a tab per open
// failure when there are several; on a desktop two columns, What went
// wrong (the whole error, then tabs for the output with numbered lines and
// the failing ones marked, the session error, the agent's last reply and
// the explanation, and the log's path) and the operator, which
// live-opstatus.js fills; on a phone the operator above the evidence; and
// one decision bar, always in view, whose first button is the choice the
// operator recommends. Feedback and Ask open a text box above the bar, and
// only that box's text is sent. R, S, F, B and A press Retry, Skip, Run
// fix, Feedback and Ask when no text box has focus, and Esc closes the box
// or the modal. A failure answered elsewhere, as status --web shows one,
// shows with no decision bar. Every answer goes through looprailLive.answer;
// while it is in flight the modal is busy, its choices disabled and focus
// on its close button, so Esc still closes it; once sent the shell's toast
// says what was sent, and window.looprailRequests moves on to the next open
// request of any kind, else closes the modal, at once when the failure
// closes before the reply comes. A failure opens by itself
// through the shell's queue, under the key failure:<id>, which
// live-requests.js fills; open takes it out of the queue, and closing the
// modal without an answer (Esc, the scrim, the close button) tells
// looprailRequests that the person closed the failure it shows. The modal
// is a wide, red one of the shell window.looprailModal, made at ready time
// with the data-el failure: the shell
// gives the overlay, the scrim, the dialog, the inert page, the focus trap,
// Esc, the scrim's click and the toast, and this script draws inside its
// head, body and foot. It is window.looprailFailure:
//
//   isFailure(r)      Whether the request r is a failure.
//   label(c, r)       The words of the choice c of failure r, as its button
//                     says them, without an ellipsis.
//   open(id, from)    Opens the modal on the failure id, giving focus back
//                     to from once it closes; false when id is no failure.
//   openId()          The failure the modal shows, null while it is shut.
//   sending(id)       Whether an answer to id was sent and its request has
//                     not closed.
//   onChange(fn)      Registers fn(), called when what sending says changes.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var modal = null, sheet = null, head = null, main = null, ev = null, opcol = null, foot = null;
  var openId = null, changed = [];
  var sending = new Set(), drafts = {}, composer = {}, tabs = {}, fixes = {}, had = {};
  var sig = { head: '', ev: '', foot: '' };

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, what, value) {
    var b = el('button', cls, words);
    b.type = 'button';
    if (what) b.dataset.lrf = what;
    if (value !== undefined) b.dataset.value = value;
    return b;
  }

  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }
  function isFailure(r) { return r.kind === 'question' && !r.about && !!r.failure; }
  function failures() { return live.requests().filter(isFailure); }
  function byId(id) { return failures().filter(function (r) { return r.id === id; })[0] || null; }
  function responseOf(r) { var o = r.failure && r.failure.operator; return o && typeof o === 'object' ? o : null; }
  function recommended(r) { var o = responseOf(r); return o && o.recommended && o.recommended.choice || ''; }
  function opStatus() { return window.looprailOpStatus; }
  function stateOf(r) { return opStatus() ? opStatus().state(r) : 'none'; }
  function errorOf(r) { return r.failure && typeof r.failure.error === 'string' && r.failure.error ? r.failure.error : r.ask || ''; }
  function str(v) { return typeof v === 'string' ? v : ''; }

  var LABELS = { skip: 'Skip', stop: 'Stop the run', feedback: 'Feedback…', ask: 'Ask the agent…', continue: 'Continue' };
  var KEYS = { retry: 'r', skip: 's', fix: 'f', feedback: 'b', ask: 'a' };

  function words(c, r) {
    if (c === 'retry') return 'Retry ' + nameOf(r);
    if (c === 'fix') { var o = responseOf(r); return 'Run fix-' + (o && o.fix ? o.fix.number : 1); }
    return LABELS[c] || c.charAt(0).toUpperCase() + c.slice(1);
  }
  function label(c, r) { return words(c, r).replace(/…$/, ''); }

  // choicesOf is what a failure offers: each usable choice, posted as its
  // action, or Continue and Stop the run, posted as the text the question
  // takes. A choice that is not a non-empty string is left out.
  function choicesOf(r) {
    var offered = Array.isArray(r.choices) ? r.choices.filter(function (c) { return typeof c === 'string' && c !== ''; }) : [];
    if (!offered.length) return [{ c: 'continue', how: 'say' }, { c: 'stop', how: 'say' }];
    return offered.map(function (c) { return { c: c, how: 'action' }; });
  }

  // The header.

  // drawHead fills the head h, the shell's, again.
  function drawHead(h, r, fs) {
    h.replaceChildren();
    if (fs.length > 1) {
      var tl = el('div', 'lrq-tabs');
      tl.setAttribute('role', 'tablist');
      tl.setAttribute('aria-label', 'Failed steps');
      fs.forEach(function (f) {
        var b = button('', 'lrq-tab' + (f.id === r.id ? ' is-on' : ''), 'tab', f.id);
        b.setAttribute('role', 'tab');
        b.setAttribute('aria-selected', String(f.id === r.id));
        var dot = el('span', 'lrq-dot is-' + (sending.has(f.id) ? 'sent' : stateOf(f)));
        dot.setAttribute('aria-hidden', 'true');
        b.append(dot, el('code', '', nameOf(f)));
        tl.append(b);
      });
      h.append(tl);
    }
    var row = el('div', 'lrq-titlerow'), tt = el('div', 'lrq-tt'), title = el('h2', '');
    title.id = 'lrq-title';
    title.append(el('code', '', nameOf(r)), ' failed');
    var v = live.step(r.step), sub = [];
    if (v && v.kind) sub.push(v.kind + ' step');
    if (v && v.started && v.finished) sub.push('ran ' + live.elapsed(v.started, v.finished));
    sub.push(r.elsewhere ? 'answered where the run was started' : 'the run waits for your answer');
    tt.append(title, el('p', 'lrq-sub', sub.join(' · ')));
    var shut = button('', 'lrq-x', 'dismiss');
    shut.title = r.elsewhere ? 'Close' : 'Close without answering: the run keeps waiting, and the failure stays in the bar';
    shut.append(el('span', 'lrq-xt', r.elsewhere ? 'Close' : 'Answer later'));
    shut.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M4 4l10 10M14 4L4 14"/></svg>');
    row.append(el('span', 'lrq-badge', 'Failed'), tt, shut);
    h.append(row);
  }

  // What went wrong.

  // HOT marks a line of output that tells of the failure.
  var HOT = /\b(error|errors|fail|failed|failure|panic|fatal|conflict|exception|timed out|no such file)\b|exit (status|code) [1-9]/i;

  function drawEvidence(r) {
    var f = r.failure || {}, s = el('section', 'lrq-ev');
    s.setAttribute('aria-label', 'What went wrong');
    var err = el('pre', 'lrq-err', errorOf(r) || 'The step left no error.');
    err.id = 'lrq-error';
    s.append(el('h3', 'lrq-h', 'What went wrong'), err);
    var parts = [];
    if (str(f.output)) parts.push({ k: 'output', t: 'Output', n: str(f.output).replace(/\n$/, '').split('\n').length, body: str(f.output) });
    if (str(f.session_error)) parts.push({ k: 'session', t: 'Session error', body: str(f.session_error) });
    if (str(f.reply)) parts.push({ k: 'reply', t: 'Agent\'s last reply', body: str(f.reply) });
    if (str(f.summary)) parts.push({ k: 'summary', t: 'Explanation', body: str(f.summary) });
    if (parts.length) {
      var cur = parts.some(function (p) { return p.k === tabs[r.id]; }) ? tabs[r.id] : parts[0].k;
      var tl = el('div', 'lrq-etabs');
      tl.setAttribute('role', 'tablist');
      tl.setAttribute('aria-label', 'What the failure carries');
      parts.forEach(function (p) {
        var b = button(p.t, 'lrq-etab' + (p.k === cur ? ' is-on' : ''), 'etab', p.k);
        b.setAttribute('role', 'tab');
        b.setAttribute('aria-selected', String(p.k === cur));
        b.setAttribute('aria-controls', 'lrq-panel');
        b.tabIndex = p.k === cur ? 0 : -1;
        if (p.n) b.append(el('span', 'lrq-etabn', p.n === 1 ? '1 line' : p.n + ' lines'));
        tl.append(b);
      });
      var p = parts.filter(function (x) { return x.k === cur; })[0], box;
      if (p.k === 'output') {
        box = el('div', 'lrq-term');
        p.body.replace(/\n$/, '').split('\n').forEach(function (line, i) {
          var l = el('div', 'lrq-ln' + (HOT.test(line) ? ' is-hot' : ''));
          l.append(el('span', 'lrq-lnn', String(i + 1)), el('span', 'lrq-lnt', line || ' '));
          box.append(l);
        });
      } else if (p.k === 'session') box = el('pre', 'lrq-term lrq-termerr', p.body);
      else box = window.looprailMarkdown(p.body, { cls: 'lrq-prose' });
      box.id = 'lrq-panel';
      box.setAttribute('role', 'tabpanel');
      box.setAttribute('aria-label', p.t);
      box.tabIndex = 0;
      s.append(tl, box);
    }
    if (str(f.log)) {
      var lg = el('div', 'lrq-log');
      lg.append(el('span', 'lrq-logk', 'Full log'), el('code', 'lrq-logp', f.log), button('Copy path', 'lrq-mini', 'copy', f.log));
      s.append(lg);
    }
    return s;
  }

  // The decision bar.

  // drawFoot fills the foot f, the shell's, again.
  function drawFoot(f, r) {
    f.replaceChildren();
    if (r.elsewhere) {
      f.append(el('p', 'lrq-where', 'Answer it where the run was started: this page only follows the run.'));
      return;
    }
    var busy = sending.has(r.id), mode = composer[r.id] || '', best = recommended(r);
    if (mode) {
      var box = el('div', 'lrq-compose'), lab = el('label', 'lrq-label', mode === 'feedback' ? 'Feedback to the agent that did the work: it runs ' + nameOf(r) + ' again with it.' : 'Ask the agent that did the work: its reply shows here.');
      var ta = el('textarea', 'lrq-box lrq-text');
      ta.id = lab.htmlFor = 'lrq-text';
      ta.rows = 3;
      ta.value = drafts[r.id] || '';
      var row = el('div', 'lrq-composerow');
      var send = button(mode === 'feedback' ? 'Send feedback' : 'Ask', 'btn primary', 'send', mode);
      send.disabled = busy;
      row.append(el('span', 'lrq-kbdhint', 'Ctrl+Enter sends · Esc closes the box'), button('Cancel', 'btn', 'compose', ''), send);
      box.append(lab, ta, row);
      f.append(box);
    }
    var cs = choicesOf(r), at = cs.findIndex(function (x) { return x.how === 'action' && x.c === best; });
    if (at > 0) cs.unshift(cs.splice(at, 1)[0]);
    var acts = el('div', 'lrq-acts'), lead = el('div', 'lrq-actsmain'), side = el('div', 'lrq-actsside'), primary = false;
    cs.forEach(function (x) {
      var danger = x.c === 'stop', first = !danger && !primary;
      var b = button('', 'btn lrq-btn' + (first ? ' primary' : '') + (danger ? ' lrq-danger' : '') + (x.how === 'action' && x.c === best ? ' is-rec' : ''));
      if (first) primary = true;
      b.disabled = busy;
      if (x.how === 'say') { b.dataset.lrf = 'say'; b.dataset.value = x.c; }
      else if (x.c === 'feedback' || x.c === 'ask') { b.dataset.lrf = 'compose'; b.dataset.value = x.c; b.setAttribute('aria-expanded', String(mode === x.c)); }
      else { b.dataset.lrf = 'act'; b.dataset.value = x.c; }
      if (x.how === 'action' && x.c === best) {
        b.append(el('span', 'lrq-star', '★'));
        b.title = 'The operator recommends this answer';
      }
      b.append(el('span', '', words(x.c, r)));
      var k = x.how === 'action' && KEYS[x.c];
      if (k) {
        var kbd = el('kbd', 'lrq-kbd', k.toUpperCase());
        kbd.setAttribute('aria-hidden', 'true');
        b.append(kbd);
        b.setAttribute('aria-keyshortcuts', k);
      }
      (danger ? side : lead).append(b);
    });
    acts.append(lead, side);
    if (best && cs.some(function (x) { return x.how === 'action' && x.c === best; })) {
      var note = el('p', 'lrq-recnote');
      note.append(el('span', 'lrq-star', '★'), ' the operator\'s recommendation');
      f.append(note);
    }
    var msg = el('p', 'lrq-msg', busy ? 'Sending your answer.' : '');
    msg.setAttribute('role', 'alert');
    f.append(acts, msg);
  }

  // paint draws the open failure: each part again only when what it shows
  // changed, the operator's column in place.
  function paint() {
    if (!openId || !modal) return;
    var fs = failures(), answered = sending.has(openId);
    sending.forEach(function (id) { if (!fs.some(function (f) { return f.id === id; })) { sending.delete(id); tell(); } });
    var r = byId(openId);
    // A failure that closes while its answer is in flight was answered: the
    // closed event can come before the reply, so the modal moves on now to
    // the next open request of any kind, in arrival order.
    if (!r && answered && window.looprailRequests) { window.looprailRequests.moveOn(openId); return; }
    if (!r) {
      var next = fs.filter(function (f) { return !f.elsewhere && !sending.has(f.id); })[0] || (fs.length && fs.every(function (f) { return f.elsewhere; }) ? fs[0] : null);
      if (!next) { close(true); return; }
      openId = next.id;
      r = next;
      reset();
    }
    var v = live.step(r.step) || {};
    var hs = [r.id, r.elsewhere, v.kind, v.started, v.finished, fs.map(function (f) { return f.id + ':' + (sending.has(f.id) ? 'sent' : stateOf(f)); }).join(',')].join('|');
    if (sig.head !== hs) {
      var at = document.activeElement && document.activeElement.closest ? document.activeElement : null;
      var tabbed = at && at.closest('.lrq-tab'), onX = at && at.closest('.lrq-x');
      sig.head = hs;
      drawHead(head, r, fs);
      // Focus stays on the tab or the close button it was on.
      var back = /** @type {HTMLElement} */ (tabbed ? head.querySelector('.lrq-tab.is-on') : onX ? head.querySelector('.lrq-x') : null);
      if (back) back.focus({ preventScroll: true });
    }
    var f = r.failure || {}, es = [r.id, errorOf(r), str(f.output), str(f.session_error), str(f.reply), str(f.summary), str(f.log), tabs[r.id] || ''].join('\u0000');
    var drew = sig.ev !== es;
    if (drew) {
      sig.ev = es;
      var e = drawEvidence(r);
      ev.replaceWith(e);
      ev = e;
    }
    var edit = !r.elsewhere && (r.choices || []).indexOf('fix') >= 0;
    var drawn = opStatus() ? opStatus().column(opcol, r, { label: label, fix: fixes[r.id] || null, edit: edit, had: !!had[r.id] }) : false;
    had[r.id] = had[r.id] || drawn;
    main.classList.toggle('is-solo', !drawn);
    var o = responseOf(r), ft = [r.id, r.elsewhere, JSON.stringify(r.choices || null), recommended(r), o && o.fix ? o.fix.number : '', sending.has(r.id), composer[r.id] || ''].join('|');
    if (sig.foot !== ft) {
      var typing = document.activeElement && document.activeElement.id === 'lrq-text';
      sig.foot = ft;
      drawFoot(foot, r);
      var ta = /** @type {HTMLTextAreaElement} */ (foot.querySelector('textarea.lrq-text'));
      if (ta && (typing || sheet.dataset.compose === '1')) { ta.focus(); ta.setSelectionRange(ta.value.length, ta.value.length); }
      sheet.dataset.compose = '';
    }
    sheet.dataset.lrqId = r.id;
    modal.busy(sending.has(r.id));
    // The output opens at its end, once the parts around it are drawn.
    var term = drew && ev.querySelector('.lrq-term');
    if (term) term.scrollTop = term.scrollHeight;
  }

  function reset() { sig = { head: '', ev: '', foot: '' }; }
  function tell() { changed.forEach(function (fn) { fn(); }); }

  function first() {
    return /** @type {HTMLElement} */ (sheet.querySelector('.lrq-acts .btn.primary:not([disabled])') || sheet.querySelector('.lrq-x'));
  }
  function focusFirst() { var f = first(); if (f) f.focus({ preventScroll: true }); }

  // open shows the failure id, in the modal already open or by opening it;
  // false when id is no failure or another modal of the shell is open.
  function open(id, from) {
    if (!modal || !byId(id)) return false;
    var was = openId;
    openId = id;
    reset();
    if (modal.isOpen()) {
      window.looprailModal.queue.remove('failure:' + id);
      paint();
      if (!sheet.contains(document.activeElement)) focusFirst();
      return true;
    }
    if (modal.open(from)) { window.looprailModal.queue.remove('failure:' + id); return true; }
    openId = was;
    return false;
  }

  // close shuts the modal, and the shell gives focus back to what opened
  // it, else to the failure bar; quiet gives it back only when focus was in
  // the modal.
  function close(quiet, why) { if (modal) modal.close(quiet, why); }

  function say(words) { var m = foot && foot.querySelector('.lrq-msg'); if (m) m.textContent = words; }

  // answer posts body for failure r. The modal moves on at once to the
  // next failure, or closes; a refused answer brings back its buttons and
  // shows the error, when the modal still shows r.
  function answer(r, body, what) {
    if (sending.has(r.id)) return;
    sending.add(r.id);
    tell();
    if (openId === r.id) modal.busy(true);
    paint();
    live.answer(r.id, body).then(function (res) {
      if (res.status >= 200 && res.status < 300) {
        window.looprailModal.toast('Sent: ' + what + '.');
        delete drafts[r.id];
        delete composer[r.id];
        delete fixes[r.id];
        if (openId === r.id && window.looprailRequests) window.looprailRequests.moveOn(r.id);
        return;
      }
      sending.delete(r.id);
      tell();
      if (openId !== r.id) return;
      paint();
      var b = res.body || {};
      say(b.error || 'The run refused the answer (' + res.status + ').');
      var a = document.activeElement;
      if (!sheet.contains(a) || a.closest('.lrq-x')) focusFirst();
    });
  }

  function act(c) {
    var r = byId(openId);
    if (!r || r.elsewhere || sending.has(r.id)) return;
    var body = { action: c };
    if (c === 'fix') {
      var ta = /** @type {HTMLTextAreaElement} */ (sheet.querySelector('textarea.lrq-fix'));
      if (ta && ta.value !== ta.dataset.orig && ta.value.trim()) body.text = ta.value;
    }
    answer(r, body, label(c, r) + (body.text ? ', with your edit' : ''));
  }

  function compose(mode) {
    var r = byId(openId);
    if (!r) return;
    composer[r.id] = composer[r.id] === mode || !mode ? '' : mode;
    sheet.dataset.compose = composer[r.id] ? '1' : '';
    paint();
    if (!composer[r.id]) { var b = /** @type {HTMLElement} */ (foot.querySelector('[data-lrf="compose"][data-value="' + mode + '"]') || foot.querySelector('.lrq-acts .btn.primary')); if (b) b.focus(); }
  }

  function send(mode) {
    var r = byId(openId), ta = /** @type {HTMLTextAreaElement} */ (sheet.querySelector('textarea.lrq-text'));
    if (!r || !ta || sending.has(r.id)) return;
    if (!ta.value.trim()) { say('Write something first: the agent gets exactly this text.'); ta.focus(); return; }
    answer(r, { action: mode, text: ta.value }, mode === 'feedback' ? 'Feedback' : 'Ask the agent');
  }

  function copy(b) {
    var done = function () { b.textContent = 'Copied'; setTimeout(function () { b.textContent = 'Copy path'; }, 1400); };
    var pick = function () {
      var p = sheet.querySelector('.lrq-logp'), range = document.createRange(), s = getSelection();
      if (!p || !s) return;
      range.selectNodeContents(p);
      s.removeAllRanges();
      s.addRange(range);
    };
    window.LooprailKit.copy(b.dataset.value || '').then(function (ok) { if (ok) done(); else pick(); });
  }

  // keyInModal hears each key pressed in the modal before the shell, which
  // then closes it on Esc and keeps Tab inside: Esc in the text box closes
  // only the box, Ctrl+Enter sends it, and a letter presses its choice.
  function keyInModal(e) {
    var t = /** @type {HTMLElement} */ (e.target), typing = t instanceof HTMLTextAreaElement || t instanceof HTMLInputElement || t instanceof HTMLSelectElement;
    if (e.key === 'Escape' && t.id === 'lrq-text') { e.preventDefault(); compose(''); return true; }
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && t.id === 'lrq-text') {
      e.preventDefault();
      send(composer[openId] || '');
      return true;
    }
    if (typing || e.ctrlKey || e.metaKey || e.altKey || !e.key || e.key.length !== 1) return false;
    var hit = /** @type {HTMLElement} */ (foot.querySelector('.lrq-acts [aria-keyshortcuts="' + e.key.toLowerCase() + '"]:not([disabled])'));
    if (hit) { e.preventDefault(); hit.click(); return true; }
    return false;
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    if (!t || !openId || !modal.ov.contains(t)) return;
    var b = /** @type {HTMLElement} */ (t.closest('[data-lrf]'));
    if (t.closest('[data-lrq-watch]')) { close(true); return; }
    if (t.closest('[data-lrq-undo]')) {
      var ta = /** @type {HTMLTextAreaElement} */ (sheet.querySelector('textarea.lrq-fix'));
      delete fixes[openId];
      if (ta) { ta.value = ta.dataset.orig; ta.focus(); }
      /** @type {HTMLElement} */ (t.closest('[data-lrq-undo]')).hidden = true;
      return;
    }
    if (!b || /** @type {HTMLButtonElement} */ (b).disabled) return;
    e.preventDefault();
    var v = b.dataset.value || '';
    switch (b.dataset.lrf) {
      case 'dismiss': close(false, 'dismiss'); return;
      case 'tab': open(v); var on = /** @type {HTMLElement} */ (head.querySelector('.lrq-tab.is-on')); if (on) on.focus(); return;
      case 'etab':
        tabs[openId] = v;
        paint();
        var nt = /** @type {HTMLElement} */ (ev.querySelector('[data-lrf="etab"][data-value="' + v + '"]'));
        if (nt) nt.focus();
        return;
      case 'act': act(v); return;
      case 'say': { var r = byId(openId); if (r && !sending.has(r.id)) answer(r, { text: v }, label(v, r)); return; }
      case 'compose': compose(v); return;
      case 'send': send(v); return;
      case 'copy': copy(b); return;
    }
  });

  document.addEventListener('input', function (e) {
    var t = e.target;
    if (!openId || !(t instanceof HTMLTextAreaElement) || !sheet.contains(t)) return;
    if (t.id === 'lrq-text') drafts[openId] = t.value;
    if (t.id === 'lrq-fix') {
      fixes[openId] = { orig: t.dataset.orig, value: t.value };
      var undo = /** @type {HTMLElement} */ (sheet.querySelector('[data-lrq-undo]'));
      if (undo) undo.hidden = t.value === t.dataset.orig;
    }
  });

  // The arrow keys move between the evidence tabs.
  document.addEventListener('keydown', function (e) {
    var t = e.target instanceof Element ? e.target.closest('.lrq-etab') : null;
    if (!t || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    var all = Array.from(t.parentElement.children), i = all.indexOf(t) + (e.key === 'ArrowRight' ? 1 : -1);
    var to = /** @type {HTMLElement} */ (all[(i + all.length) % all.length]);
    if (to) { e.preventDefault(); to.click(); }
  }, true);

  // This script loads before live-modal.js, so it makes its modal at ready
  // time, never as it loads.
  window.LooprailKit.ready(function () {
    if (!document.getElementById('requests') || !window.looprailModal) return;
    modal = window.looprailModal.make({
      el: 'failure', size: 'wide', tint: 'fail', label: 'lrq-title', describe: 'lrq-error',
      cls: { ov: 'lrq-ov', scrim: 'lrq-scrim', sheet: 'lrq-sheet', head: 'lrq-mhead', body: 'lrq-main', foot: 'lrq-foot' },
      close: '.lrq-x', answers: '.lrq-acts .btn, .lrq-compose [data-lrf="send"]',
      first: first,
      fallback: function () { return document.querySelector('#requests .lrq-row'); },
      onKey: keyInModal,
      onOpen: paint,
      // A person who closes it without an answer closed the failure it
      // shows: it opens again only from its row.
      onClose: function (why) {
        if (why !== 'call' && openId && window.looprailRequests) window.looprailRequests.closed(openId);
        openId = null;
      }
    });
    sheet = modal.sheet;
    head = modal.head;
    main = modal.body;
    foot = modal.foot;
    ev = el('section', 'lrq-ev');
    opcol = el('section', 'lrq-opcol');
    opcol.setAttribute('aria-label', 'The operator');
    opcol.dataset.el = 'operator-status';
    main.append(ev, opcol);
    live.onPaint(paint);
    live.onOperator(paint);
  });

  window.looprailFailure = {
    isFailure: isFailure,
    label: label,
    open: open,
    openId: function () { return openId; },
    sending: function (id) { return sending.has(id); },
    onChange: function (fn) { changed.push(fn); }
  };
})();
