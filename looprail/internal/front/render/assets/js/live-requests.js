// live-requests.js lets the live page answer the run. It fills #requests
// with rows only, each in the order it arrived: the failure bar, one slim
// row per failed step that the run waits on (its step, its error on one
// line, a chip for where the run's operator is with it, and Open), and one
// slim row per other open request (what asks, one line of the ask, and
// Open, or Show for a request marked elsewhere) but the offer to update the
// files, which live-migrate.js draws in the same panel, with a dialog of
// its own, and which gets no row and never joins the queue. Only a question that
// carries its failure is a failure, and a failure is answered in the
// failure modal of live-failure.js; while failures are open the tab's title
// starts with "(<n>) failed ·". Every other request is answered in the
// request modal, the shell's smaller, amber one with the data-el requests,
// which this script makes once at ready time, never as it loads, since the
// shell window.looprailModal loads after it. The modal mounts in its head,
// body and foot the parts drawn for the request it shows, c.view, which
// live as long as the request: live-confirm.js draws the review of a new
// run (confirm) and the inputs a run asks for (inputs), live-ask.js a
// question a step's agent asks, and this script the rest: a step's question
// (the ask, a text box, a button per choice or Send the answer, focus on
// the box, Ctrl or Cmd with Enter sends), the operator queue at the end of
// a run (Finish the turns, with focus, or Close the run), a checkpoint
// (Continue, with focus, or Start over), a mismatch (Proceed, or Stop, with
// focus), and any request marked elsewhere, read-only, with no button.
//
// Every request that can be answered goes into the shell's queue as it
// arrives, a failure under failure:<id> and the rest under request:<id>, and
// opens by itself once per page, in arrival order, when it reaches the
// front and the shell is free: one that arrives while a modal is open waits
// as its row. Closing a modal without an answer (Esc, the scrim, the close
// button) sends nothing and leaves the run waiting; only its row opens that
// request again, as it was left, with what was typed and the error it
// showed. Once the run took an answer the shell's toast says what was sent,
// and the modal moves on to the next open request in arrival order that
// the person has not closed and that waits for no answer already sent,
// whatever its kind, else closes; when the request closes before the reply
// comes, the modal moves on as it closes and the reply then only toasts.
// While an answer is in flight the modal is
// busy the shell's way, so Esc still closes it; a refused answer gives the
// buttons back and shows its error in the modal. looprail-answer for the
// path of a request opens its modal, or, while any modal or dialog is open,
// puts it in the queue to wait as its row: it never replaces the modal
// that is open. A request marked elsewhere, as status --web shows one,
// never opens by itself: its row's Show opens it read-only. Every answer
// goes through looprailLive.answer, and clicks bind by delegation on
// document. It is window.looprailRequests, which live-ask.js and
// live-failure.js call at ready time or later:
//
//   head(r, title, sub)  The head of the request modal for r: the title,
//                        whose id names the dialog, what it asks, and the
//                        close button; title and sub are lists of nodes or
//                        words.
//   moveOn(id)           After the answer to id was taken, opens the next
//                        open request, in the modal already open when it is
//                        of the same kind, else closes it.
//   closed(id)           Says the person closed id without an answer.
//
// live-confirm.js and live-ask.js get from it, for each request c:
//
//   c.r            The request.
//   c.view         The parts they draw: { head, body, foot }.
//   c.alive()      Whether c is still the request's.
//   c.shows()      Whether the modal shows c now.
//   c.modal        The request modal of the shell.
//   c.busyChanged() Called when c.busy changes, to draw its row again.
//   c.sent(what)   Called once the run took the answer: what is what the
//                  toast says was sent. It is called even when the request
//                  closed before the reply came.
//   c.posting      Set true by the drawer while an answer is in flight.
//                  When the request closes then, its answer was taken: the
//                  modal moves on at once, as it does after a reply.
//   c.close()      Closes the modal without an answer.
//
// and give for it fill(c), update(c, r), first(c), where focus lands, and
// key(c, e), which hears a key pressed in the modal first.
window.looprailRequests = (function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return null;
  // reqs holds each open request that is no failure, by id; rows the
  // failure bar's rows. auto is every request queued once to open by
  // itself, waiting those still in the queue, and shut those the person
  // closed without an answer. drafts holds the text of a step question's
  // box, and kept the error it showed, by request id.
  var reqs = new Map(), rows = new Map(), auto = new Set(), waiting = new Set(), shut = new Set(), drafts = {}, kept = {}, seq = 0;
  var box = null, bar = null, lead = null, rowList = null, heading = null, list = null;
  // modal is the request modal, and openId the request it shows.
  var modal = null, openId = null;
  var TITLED = /^\(\d+\) failed · /;
  var WHERE = 'Answer it where the run was started: this page only follows the run.';

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = el('button', 'btn' + (cls ? ' ' + cls : ''), words);
    b.type = 'button';
    if (how) b.dataset.lrq = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }
  function failing() { return window.looprailFailure; }
  function opStatus() { return window.looprailOpStatus; }
  function shell() { return window.looprailModal; }

  // A failure is a question that carries its failure, as the TUI has it;
  // its choices and the wording of ask never decide it. A question about no
  // step, such as the operator's once the run ended with turns queued, is
  // none.
  function isFailure(r) { return r.kind === 'question' && !r.about && !!r.failure; }
  function isOperatorQueue(r) { return r.kind === 'question' && r.about === 'operator_queue'; }
  // The offer to update the files is live-migrate.js's to draw.
  function isMigrate(r) { return r.kind === 'migrate'; }
  function migrates() { return window.looprailMigrate || null; }
  function answerable(r) { return !r.elsewhere; }
  function confirms() { return window.looprailConfirm || null; }
  function asks() { return window.looprailAsk || null; }
  function queueKey(id) { return 'request:' + id; }
  // choicesOf are a question's usable choices.
  function choicesOf(r) { return (Array.isArray(r.choices) ? r.choices : []).filter(function (c) { return typeof c === 'string' && c !== ''; }); }
  function capital(s) { return s.charAt(0).toUpperCase() + s.slice(1); }
  function firstLine(s) { return (typeof s === 'string' ? s : '').split('\n').map(function (l) { return l.trim(); }).filter(Boolean)[0] || ''; }

  // drawerOf is what draws the parts of r: live-confirm.js, live-ask.js, or
  // this script.
  function drawerOf(r) {
    if ((r.kind === 'confirm' || r.kind === 'inputs') && confirms()) return confirms();
    if (asks() && asks().is(r)) return asks();
    return own;
  }

  // The failure bar.

  // drawRow fills a failure's row, again only when what it shows changed.
  function drawRow(row, r) {
    var f = failing(), s = opStatus(), w = s && s.working(r), sent = !!(f && f.sending(r.id));
    var state = s ? s.state(r) : 'none', error = r.failure && typeof r.failure.error === 'string' && r.failure.error ? r.failure.error : r.ask || '';
    var key = [r.id, nameOf(r), error, state, sent, r.elsewhere, w && w.t.started ? window.looprailOp.doing(w.t) : '', JSON.stringify(r.failure && r.failure.operator && r.failure.operator.recommended || null)].join('|');
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.classList.toggle('is-sending', sent);
    var x = el('span', 'lrq-rowx', '✕'), t = el('span', 'lrq-rowt');
    x.setAttribute('aria-hidden', 'true');
    t.append(el('code', 'lrq-rowstep', nameOf(r)), ' failed');
    var parts = [x, t, el('span', 'lrq-rowerr', error || 'The step left no error.')];
    var c = s && f && s.chip(r, f.label);
    if (c) parts.push(c);
    parts.push(el('span', 'lrq-rowopen', sent ? 'Sending…' : r.elsewhere ? 'Show' : 'Open'));
    row.replaceChildren.apply(row, parts);
    row.setAttribute('aria-label', 'Step ' + nameOf(r) + ' failed: ' + error + (r.elsewhere ? '. Show it.' : '. Open it to answer.'));
  }

  function paintBar(fs) {
    var ids = new Set();
    fs.forEach(function (r) {
      ids.add(r.id);
      var row = rows.get(r.id);
      if (!row) {
        row = el('button', 'lrq-row');
        row.type = 'button';
        row.dataset.lrqOpen = r.id;
        row.dataset.kind = 'failure';
        rows.set(r.id, row);
      }
      drawRow(row, r);
    });
    rows.forEach(function (row, id) { if (!ids.has(id)) { row.remove(); rows.delete(id); } });
    var order = fs.map(function (r) { return rows.get(r.id); });
    if (order.length !== rowList.children.length || order.some(function (e, i) { return rowList.children[i] !== e; })) rowList.replaceChildren.apply(rowList, order);
    var elsewhere = fs.length && fs.every(function (r) { return r.elsewhere; });
    lead.textContent = elsewhere ? (fs.length === 1 ? 'A step failed: it is answered where the run was started' : fs.length + ' steps failed: they are answered where the run was started')
      : fs.length === 1 ? 'A step failed and the run waits for you' : fs.length + ' steps failed and the run waits for you';
    bar.hidden = !fs.length;
  }

  // title starts the tab's title with how many failures are open.
  function title() {
    var n = box ? rows.size : 0, plain = document.title.replace(TITLED, ''), want = n ? '(' + n + ') failed · ' + plain : plain;
    if (document.title !== want) document.title = want;
  }

  // The rows of the other requests.

  // asking says who or what asks in r, as nodes, and one line of the ask.
  function asking(r) {
    var ro = !answerable(r);
    if (isOperatorQueue(r)) return { who: ['The operator asks'], ask: r.ask };
    if (r.kind === 'question') return { who: [el('code', 'lrq-rowstep', nameOf(r)), ' asks'], ask: r.prompt || r.ask };
    if (r.kind === 'confirm') return { who: [ro ? 'The run waits to be started' : 'The run waits for you to start it'], ask: (r.confirm || {}).file };
    if (r.kind === 'inputs') return { who: ['The run needs its inputs'], ask: (r.fields || []).map(function (f) { return f.name; }).join(', ') };
    if (r.kind === 'checkpoint') return { who: ['A checkpoint to continue from'], ask: r.dir };
    if (r.kind === 'proceed') return { who: ['The checkpoint does not match the looprail'], ask: r.why };
    return { who: ['The run asks'], ask: '' };
  }

  // drawReq fills the row of c, again only when what it shows changed.
  function drawReq(c) {
    var r = c.r, row = c.row, ro = !answerable(r), w = asking(r), line = firstLine(w.ask);
    var key = JSON.stringify([r.id, r.kind, r.about || '', nameOf(r), line, c.busy, ro, w.who.map(function (n) { return typeof n === 'string' ? n : n.textContent; })]);
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.dataset.kind = isOperatorQueue(r) ? 'operator' : r.kind;
    if (r.source) row.dataset.source = r.source; else delete row.dataset.source;
    row.classList.toggle('is-sending', c.busy);
    var q = el('span', 'lrq-rowq', '?'), t = el('span', 'lrq-rowt');
    q.setAttribute('aria-hidden', 'true');
    t.append.apply(t, w.who);
    row.replaceChildren(q, t, el('span', 'lrq-rowask', line), el('span', 'lrq-rowopen', c.busy ? 'Sending…' : ro ? 'Show' : 'Open'));
    row.setAttribute('aria-label', t.textContent + (line ? ': ' + line : '') + (ro ? '. Show it.' : '. Open it to answer.'));
  }

  // The request modal.

  // head draws the head of the modal for r.
  function head(r, title, sub) {
    var row = el('div', 'lrc-titlerow'), tt = el('div', 'lrc-tt'), h = el('h2'), p = el('p', 'lrc-sub'), ro = !answerable(r);
    h.id = 'lrc-title';
    p.id = 'lrc-sub';
    h.append.apply(h, title);
    p.append.apply(p, sub);
    tt.append(h, p);
    var x = button('', 'lrq-x lrc-x', 'dismiss');
    x.title = ro ? 'Close' : 'Close without answering: the run keeps waiting for you';
    x.setAttribute('aria-label', ro ? 'Close' : 'Close without answering');
    x.append(el('span', 'lrq-xt', ro ? 'Close' : 'Later'));
    x.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M4 4l10 10M14 4L4 14"/></svg>');
    row.append(tt, x);
    return row;
  }

  function textBox(label, holder) {
    var id = 'lrq-box-' + (++seq), lab = el('label', 'lrq-label', label), ta = /** @type {HTMLTextAreaElement} */ (el('textarea', 'lrq-box'));
    ta.id = id;
    ta.rows = 3;
    lab.htmlFor = id;
    holder.append(lab, ta);
    return ta;
  }

  // sigOf is what the parts of a request this script draws show.
  function sigOf(r) { return JSON.stringify([r.kind, r.about, nameOf(r), r.ask, r.prompt, r.choices, r.dir, r.saved, r.finished, r.why, !!r.elsewhere]); }

  // fill draws the parts of a request this script answers, in c.view: a
  // step's question, the operator queue, a checkpoint, a mismatch, or any
  // request marked elsewhere, read-only.
  function fill(c) {
    var r = c.r, ro = !answerable(r), acts = el('div', 'lrq-acts lrc-acts'), title, sub;
    var v = c.view || (c.view = { head: el('div', 'lrc-vhead'), body: el('div', 'lrc-vbody lrq-vbody'), foot: el('div', 'lrc-vfoot') });
    [v.head, v.body, v.foot].forEach(function (p) { p.replaceChildren(); p.dataset.lrqId = r.id; });
    c.sig = sigOf(r);
    c.box = null;
    c.lead = null;
    if (isOperatorQueue(r)) {
      title = ['The operator asks'];
      sub = ['The run ended, and its operator still has turns queued.'];
      v.body.append(el('pre', 'lrq-ask', r.ask || ''));
      choicesOf(r).forEach(function (x, i) {
        var b = button(x === 'finish' ? 'Finish the turns' : x === 'close' ? 'Close the run' : capital(x), i === 0 ? 'primary' : '', 'action', x);
        if (i === 0) c.lead = b;
        acts.append(b);
      });
    } else if (r.kind === 'question') {
      title = [el('code', '', nameOf(r)), ' asks'];
      sub = ['The run waits for your answer.'];
      v.body.append(window.looprailMarkdown(r.prompt || r.ask || '', { cls: 'lrq-ask' }));
      var picks = choicesOf(r);
      if (!ro) {
        c.box = textBox(picks.length ? 'A note with your choice (optional)' : 'Your answer', v.body);
        c.box.value = drafts[r.id] || '';
        if (picks.length) picks.forEach(function (p, i) { acts.append(button(capital(p), i === 0 ? 'primary' : '', 'action', p)); });
        else acts.append(button('Send the answer', 'primary', 'send'));
      }
    } else if (r.kind === 'checkpoint') {
      title = ['Continue from the checkpoint?'];
      sub = ['A checkpoint is in ', el('code', '', r.dir || '')];
      var saved = r.saved ? new Date(r.saved) : null;
      var when = saved && !isNaN(saved.getTime()) ? saved.toLocaleString() : r.saved || 'at an unknown time';
      var done = r.finished && r.finished.length ? 'Finished: ' + r.finished.join(', ') + '.' : 'No step had finished.';
      v.body.append(el('p', 'lrq-text', 'It was saved ' + when + '. ' + done));
      c.lead = button('Continue', 'primary', 'continue', true);
      acts.append(c.lead, button('Start over', '', 'continue', false));
    } else if (r.kind === 'proceed') {
      title = ['The checkpoint does not match the looprail'];
      sub = ['The checkpoint is in ', el('code', '', r.dir || '')];
      v.body.append(el('pre', 'lrq-ask', r.why || ''), el('p', 'lrq-text', 'Finished steps are not run again, even if they changed.'));
      c.lead = button('Stop', '', 'continue', false);
      acts.append(button('Proceed', 'primary', 'continue', true), c.lead);
    } else {
      title = ['The run asks'];
      sub = [];
      v.body.append(el('p', 'lrq-text', 'The run asks something this page cannot answer.'));
    }
    v.head.append(head(r, title, ro ? ['It is answered where the run was started.'] : sub));
    c.msg = el('p', 'lrq-msg');
    c.msg.setAttribute('role', 'alert');
    if (ro) { v.foot.append(el('p', 'lrq-where', WHERE)); return; }
    acts.querySelectorAll('button').forEach(function (b) { b.dataset.answer = ''; });
    c.msg.textContent = kept[r.id] || '';
    v.foot.append(c.msg, acts);
  }

  // update takes the request again: the text in the box stays, and the
  // parts are drawn again only when what they show changed.
  function update(c, r) {
    c.r = r;
    if (sigOf(r) === c.sig) return;
    fill(c);
    if (c.busy && c.shows()) modal.busy(true);
  }

  // first is where focus lands: the text box, else the button that leads.
  function first(c) {
    var f = c.box || c.lead;
    return f && !f.disabled ? f : null;
  }

  // key sends a step's question with no choices on Ctrl or Cmd with Enter
  // in its box.
  function key(c, e) {
    if (e.key !== 'Enter' || e.isComposing || !(e.ctrlKey || e.metaKey) || !c.box || e.target !== c.box || choicesOf(c.r).length) return false;
    e.preventDefault();
    post(c, { text: c.box.value }, 'your answer');
    return true;
  }

  var own = { fill: fill, update: update, first: first, key: key };

  function say(c, words) {
    if (c.msg) c.msg.textContent = words;
    kept[c.r.id] = words;
  }

  function setBusy(c, on) {
    c.busy = on;
    if (c.shows()) modal.busy(on);
    drawReq(c);
  }

  // post sends an answer to a request this script draws, what as the toast
  // says it. The modal is busy until the run takes it; a refusal gives the
  // buttons back and shows its error, which stays for the request.
  function post(c, body, what) {
    if (c.busy || !answerable(c.r)) return;
    setBusy(c, true);
    c.posting = true;
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (res.status >= 200 && res.status < 300) { delete drafts[c.r.id]; delete kept[c.r.id]; c.sent(what); return; }
      c.posting = false;
      if (!c.alive()) return;
      setBusy(c, false);
      var b = res.body || {};
      say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (!c.shows()) return;
      var a = document.activeElement;
      if (!modal.sheet.contains(a) || a.closest('.lrc-x')) { var f = first(c); if (f) f.focus({ preventScroll: true }); }
    });
  }

  // mount puts the parts of the request the modal shows in its head, body
  // and foot.
  function mount() {
    var c = openId === null ? null : reqs.get(openId);
    if (!modal || !c || !c.view) return;
    modal.head.replaceChildren(c.view.head);
    modal.body.replaceChildren(c.view.body);
    modal.foot.replaceChildren(c.view.foot);
    modal.body.scrollTop = 0;
    modal.sheet.dataset.lrqId = c.r.id;
    modal.busy(c.busy);
  }

  // openRequest shows the request id in the modal, giving focus back to
  // from once it closes; false when another modal is open. It takes id out
  // of the queue.
  function openRequest(id, from) {
    var c = reqs.get(id);
    if (!modal || !c || !c.view) return false;
    var was = openId;
    openId = id;
    if (modal.isOpen()) { mount(); modal.focusIn(); shell().queue.remove(queueKey(id)); return true; }
    if (modal.open(from)) { shell().queue.remove(queueKey(id)); return true; }
    openId = was;
    return false;
  }

  // nextAfter is the open request to move on to once the answer to id was
  // taken: the first in arrival order that the person has not closed and
  // that waits for no answer already sent.
  function nextAfter(id) {
    var f = failing();
    return live.requests().filter(function (r) {
      if (r.id === id || r.elsewhere || shut.has(r.id)) return false;
      if (isFailure(r)) return !!f && !f.sending(r.id);
      var c = reqs.get(r.id);
      return !!c && !c.busy && !!c.view;
    })[0] || null;
  }

  function moveOn(id) {
    var m = shell(), cur = m && m.open(), next = nextAfter(id), f = failing();
    if (!cur) return;
    m.hold(function () {
      if (!next) { cur.close(); return; }
      if (isFailure(next)) {
        if (cur.name === 'failure') { f.open(next.id); return; }
        cur.close();
        f.open(next.id, document.activeElement);
        return;
      }
      if (cur === modal) { openRequest(next.id); return; }
      cur.close();
      openRequest(next.id, document.activeElement);
    });
  }

  // build makes c for the request r, with its row and its parts.
  function build(r) {
    var c = { r: r, busy: false, view: null, modal: modal, row: el('button', 'lrq-row lrq-qrow') };
    c.row.type = 'button';
    c.row.dataset.lrqReq = r.id;
    c.alive = function () { return reqs.get(r.id) === c; };
    c.shows = function () { return !!modal && modal.isOpen() && openId === r.id && c.alive(); };
    c.busyChanged = function () { if (c.alive()) drawReq(c); };
    c.close = function () { if (c.shows()) modal.close(false, 'dismiss'); };
    c.sent = function (what) {
      shell().toast('Sent: ' + what + '.');
      if (modal && modal.isOpen() && openId === r.id) moveOn(r.id);
    };
    c.drawer = drawerOf(r);
    c.drawer.fill(c);
    return c;
  }

  // change takes a request that came again, and says whether it must be
  // drawn anew: it is drawn by another script now.
  function change(c, r) {
    if (r.kind !== c.r.kind || answerable(r) !== answerable(c.r) || drawerOf(r) !== c.drawer) return true;
    c.drawer.update(c, r);
    return false;
  }

  // queue puts r in the shell's queue to open by itself, once per page,
  // unless it is marked elsewhere or is the offer to update the files.
  function queue(r) {
    var m = shell(), id = r.id;
    if (!m || auto.has(id) || r.elsewhere || isMigrate(r)) return;
    auto.add(id);
    waiting.add(id);
    if (isFailure(r)) {
      m.queue.add('failure:' + id, function () { var f = failing(); if (f && !f.sending(id) && !shut.has(id)) f.open(id, document.activeElement); });
    } else {
      m.queue.add(queueKey(id), function () { var c = reqs.get(id); if (c && !c.busy && !shut.has(id)) openRequest(id, document.activeElement); });
    }
  }

  function paint() {
    if (!box) return;
    var m = shell(), open = live.requests(), fs = open.filter(isFailure), others = open.filter(function (r) { return !isFailure(r) && !isMigrate(r); }), ids = new Set(), again = false;
    var was = openId === null ? null : reqs.get(openId);
    others.forEach(function (r) {
      ids.add(r.id);
      var c = reqs.get(r.id);
      if (c && c.r !== r && change(c, r)) { reqs.delete(r.id); c.row.remove(); c = null; }
      if (!c) { c = build(r); reqs.set(r.id, c); if (openId === r.id) again = true; }
      drawReq(c);
    });
    reqs.forEach(function (c, id) { if (!ids.has(id)) { c.row.remove(); reqs.delete(id); } });
    var order = others.map(function (r) { return reqs.get(r.id).row; });
    if (order.length !== list.children.length || order.some(function (e, i) { return list.children[i] !== e; })) list.replaceChildren.apply(list, order);
    heading.textContent = others.length === 1 ? 'The run asks' : 'The run asks ' + others.length + ' things';
    heading.hidden = list.hidden = !others.length;
    paintBar(fs);
    box.hidden = open.length === 0 && !(migrates() && migrates().shows());
    // The modal closes once its request does, and shows a request drawn
    // again anew. A request that closes while its answer is in flight was
    // answered: the closed event can come before the reply, so the modal
    // moves on now, and the reply then only toasts.
    if (modal && modal.isOpen() && openId !== null) {
      if (!reqs.get(openId)) { if (was && was.posting) moveOn(openId); else modal.close(true); }
      else if (again) { mount(); modal.focusIn(); }
    }
    if (!m) return;
    var all = new Set(open.map(function (r) { return r.id; }));
    waiting.forEach(function (id) {
      if (all.has(id) && (m.queue.has(queueKey(id)) || m.queue.has('failure:' + id))) return;
      m.queue.remove(queueKey(id));
      m.queue.remove('failure:' + id);
      waiting.delete(id);
    });
    open.forEach(queue);
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var row = /** @type {HTMLElement} */ (t && t.closest('[data-lrq-open]'));
    if (row) { e.preventDefault(); if (failing()) failing().open(row.dataset.lrqOpen, row); return; }
    var req = /** @type {HTMLElement} */ (t && t.closest('[data-lrq-req]'));
    if (req) { e.preventDefault(); openRequest(req.dataset.lrqReq, req); return; }
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrq]'));
    if (!b) return;
    var holder = /** @type {HTMLElement} */ (b.closest('[data-lrq-id]')), c = holder && reqs.get(holder.dataset.lrqId);
    if (!c || b.disabled) return;
    e.preventDefault();
    var how = b.dataset.lrq, v = b.dataset.value;
    if (how === 'dismiss') c.close();
    else if (how === 'continue') post(c, { continue: v === 'true' }, b.textContent);
    else if (how === 'send') post(c, { text: c.box ? c.box.value : '' }, 'your answer');
    else if (how === 'action') {
      var note = c.box ? c.box.value.trim() : '';
      post(c, note ? { action: v, text: note } : { action: v }, b.textContent);
    }
  });

  // What is typed in a step question's box stays, by request id, while
  // the page is open.
  document.addEventListener('input', function (e) {
    var t = e.target;
    if (!(t instanceof HTMLTextAreaElement) || !t.classList.contains('lrq-box')) return;
    var holder = /** @type {HTMLElement} */ (t.closest('[data-lrq-id]')), c = holder && reqs.get(holder.dataset.lrqId);
    if (c && c.box === t) drafts[c.r.id] = t.value;
  });

  // requestAt is the open request at a path that which holds, the one for
  // item first.
  function requestAt(path, item, which) {
    var found = live.requests().filter(function (r) { return r.path === path && which(r); });
    if (item !== undefined && item !== null) {
      var same = found.filter(function (r) { return r.item === item; });
      if (same.length) return same[0];
    }
    return found[0] || null;
  }

  // looprail-answer for a path opens the modal of the request there, a
  // failure first, or, while any modal or dialog is open, puts it in the
  // queue, where it waits as its row.
  document.addEventListener('looprail-answer', function (e) {
    var d = e.detail || {}, m = shell(), f = failing();
    var r = requestAt(d.path, d.item, isFailure) || requestAt(d.path, d.item, function () { return true; });
    if (!r || !m) return;
    var id = r.id;
    if (isFailure(r)) {
      if (!f) return;
      e.preventDefault();
      if (f.openId() === id) return;
      if (m.busy()) m.queue.add('failure:' + id, function () { f.open(id, document.activeElement); });
      else f.open(id, document.activeElement);
      return;
    }
    if (!modal || !reqs.get(id)) return;
    e.preventDefault();
    if (modal.isOpen() && openId === id) { modal.focusIn(); return; }
    if (m.busy()) m.queue.add(queueKey(id), function () { openRequest(id, document.activeElement); });
    else openRequest(id, document.activeElement);
  });

  // page.js sets the tab's text again on each navigation, so the count goes
  // back before it then as well as after each change.
  document.addEventListener('looprail-update', title);
  document.addEventListener('looprail-navigation', title);

  window.LooprailKit.ready(function () {
    box = document.getElementById('requests');
    if (!box) return;
    bar = el('section', 'lrq-bar');
    bar.setAttribute('aria-label', 'Failed steps');
    bar.hidden = true;
    lead = el('h2', 'lrq-lead');
    rowList = el('div', 'lrq-rows');
    bar.append(lead, rowList);
    heading = el('h2', 'lrq-heading', 'The run asks');
    list = el('div', 'lrq-rows');
    box.append(bar, heading, list);
    var find = function (id) { return reqs.get(id); };
    if (confirms()) confirms().use(find);
    if (asks()) asks().use(find);
    // This script loads before live-modal.js, so it makes the request modal
    // at ready time, never as it loads.
    if (shell()) {
      var shown = function () { return openId === null ? null : reqs.get(openId) || null; };
      modal = shell().make({
        el: 'requests', tint: 'ask', label: 'lrc-title', describe: 'lrc-sub',
        cls: { ov: 'lrc-ov', sheet: 'lrc-sheet', head: 'lrc-mhead', body: 'lrc-main', foot: 'lrc-foot' },
        close: '.lrc-x',
        first: function () { var c = shown(); return c ? c.drawer.first(c) : null; },
        fallback: function () { var c = shown(); return c ? c.row : null; },
        onKey: function (e) { var c = shown(); return !!c && !!c.drawer.key(c, e); },
        onOpen: mount,
        onClose: function (why) {
          if (why !== 'call' && openId !== null) shut.add(openId);
          openId = null;
          delete modal.sheet.dataset.lrqId;
        }
      });
    }
    live.onPaint(paint);
    live.onOperator(paint);
    if (failing()) failing().onChange(paint);
  });

  return {
    head: head,
    moveOn: moveOn,
    closed: function (id) { shut.add(id); }
  };
})();
