// live-migrate.js draws the offer to update the files on the live page: a
// run started on a looprail of an older spec major asks, before its file
// loads, whether to update every file it would load. The offer comes
// before the design, so the script paints through looprailLive.onBefore,
// on a page that has no Line yet. It draws in #requests, beside the
// rows live-requests.js fills, and only while it shows: a modal dialog over the run page that
// names the version the files go to and lists each file with its counts,
// the step that runs it, a note when git tracks it and it has changes not
// committed, when it gets a copy before it is written or when it cannot be
// written, the places left by hand with the step of the guide for each,
// and its diff, which opens and closes. Its first button updates and
// starts the run, or, when a step is left by hand, updates what is
// automatic and stops, in the words the terminal UI gives them; Cancel
// ends the run with nothing written. U, D and C press Update, open or
// close every diff and Cancel when no text box has focus; Esc or Answer
// later shuts the dialog and leaves a card in #requests that opens it
// again. A run that ends at the offer, with no design, leaves a note there
// that says why. Every answer goes through looprailLive.answer. It is
// window.looprailMigrate:
//
//   shows()   Whether the offer, or the note of a run that ended at it,
//             shows in #requests, which keeps the panel in view.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var box = null, holder = null, card = null, dialog = null, note = null;
  // r is the offer drawn, seen its id once drawn, shut whether a person
  // shut the dialog on it, busy whether an answer is on its way, opened the
  // paths whose diff is open, and chose what the last answer taken chose.
  var r = null, seen = '', shut = false, busy = false, opened = new Set(), chose = null, offered = null, seq = 0;

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, what, value) {
    var b = /** @type {HTMLButtonElement} */ (el('button', cls, words));
    b.type = 'button';
    if (what) b.dataset.lrm = what;
    if (value !== undefined) b.dataset.value = value;
    return b;
  }

  function capital(s) { return s ? s.charAt(0).toUpperCase() + s.slice(1) : s; }
  function offerOf() { return live.requests().filter(function (q) { return q.kind === 'migrate' && q.migrate; })[0] || null; }
  function actionOf(m, id) { return (m.actions || []).filter(function (a) { return a.id === id; })[0] || null; }
  function placesOf(m) {
    var out = [];
    (m.files || []).forEach(function (f) { (f.places || []).forEach(function (p) { out.push({ f: f, p: p }); }); });
    return out;
  }

  // The dialog.

  function diffOf(f, id) {
    var pre = el('pre', 'lrm-diff');
    pre.id = id;
    pre.tabIndex = 0;
    pre.setAttribute('aria-label', 'The diff of ' + f.path);
    String(f.diff || '').replace(/\n$/, '').split('\n').forEach(function (line) {
      var c = line.indexOf('+++') === 0 || line.indexOf('---') === 0 ? 'is-file' : line.charAt(0) === '+' ? 'is-add' : line.charAt(0) === '-' ? 'is-del' : line.indexOf('@@') === 0 ? 'is-hunk' : '';
      pre.append(el('span', c, line || ' '));
    });
    pre.hidden = !opened.has(f.path);
    return pre;
  }

  function placeOf(p) {
    var li = el('li', 'lrm-place'), at = [];
    if (p.line) at.push('line ' + p.line);
    if (p.field) at.push(p.field);
    if (at.length) li.append(el('code', 'lrm-at', at.join(' · ')), ' ');
    li.append(el('span', 'lrm-ptext', p.text || ''));
    var guide = el('span', 'lrm-guide', 'Guide step ');
    guide.append(el('code', '', p.fix || ''));
    li.append(' ', guide);
    return li;
  }

  function fileOf(f) {
    var li = el('li', 'lrm-file'), top = el('div', 'lrm-ftop');
    top.append(el('code', 'lrm-path', f.path), el('span', 'lrm-counts', f.counts || ''));
    li.append(top);
    var by = el('p', 'lrm-by');
    if (f.step) { by.append('Run by the step '); by.append(el('code', '', f.step)); }
    else by.textContent = 'The looprail the run was started on';
    if (f.version) by.append(' · spec ' + f.version);
    li.append(by);
    var notes = [];
    if (f.tracked && f.dirty) notes.push('Git tracks it and it has changes not committed: commit them first to keep the update apart from them.');
    else if (f.dirty) notes.push('It has changes git has not committed.');
    if (f.backup) notes.push('It gets a copy at ' + f.backup + ' before it is written.');
    if (f.writable === false) notes.push('It cannot be written, so the update fails.');
    notes.forEach(function (n) { li.append(el('p', 'lrm-note', n)); });
    if ((f.places || []).length) {
      li.append(el('p', 'lrm-h', (f.places.length === 1 ? 'A place' : f.places.length + ' places') + ' left by hand'));
      var ul = el('ul', 'lrm-places');
      f.places.forEach(function (p) { ul.append(placeOf(p)); });
      li.append(ul);
    }
    if (f.diff) {
      var id = 'lrm-diff-' + (++seq), open = opened.has(f.path);
      var t = button(open ? 'Hide the diff' : 'Show the diff', 'lrq-mini lrm-toggle', 'diff', f.path);
      t.setAttribute('aria-expanded', String(open));
      t.setAttribute('aria-controls', id);
      li.append(t, diffOf(f, id));
    } else li.append(el('p', 'lrm-note', 'No automatic step changes it.'));
    return li;
  }

  function kbd(b, key) {
    var k = el('kbd', 'lrq-kbd', key.toUpperCase());
    k.setAttribute('aria-hidden', 'true');
    b.append(k);
    b.setAttribute('aria-keyshortcuts', key);
  }

  // fill draws the dialog of the offer r.
  function fill() {
    var m = r.migrate, head = el('header', 'lrm-head'), tt = el('div', 'lrm-tt'), title = el('h2', '');
    title.id = 'lrm-title';
    title.append('Update ', el('code', '', m.file || 'the looprail'), ' to spec ' + (m.to_version || ''));
    var files = m.files || [], sub = el('p', 'lrq-sub', 'It declares spec ' + (m.from_version || '') + '. ' +
      (files.length === 1 ? 'One file' : files.length + ' files') + ' would be updated. Nothing runs until you answer.');
    sub.id = 'lrm-sub';
    tt.append(title, sub);
    var later = button('Answer later', 'lrq-x lrm-later', 'later');
    later.title = 'Close without answering: the run keeps waiting';
    head.append(el('span', 'lrq-badge lrm-badge', 'Update'), tt, later);
    var main = el('div', 'lrm-main');
    if (m.by_hand) {
      var n = placesOf(m).length;
      main.append(el('p', 'lrm-lead', (n === 1 ? 'A step is' : 'Steps are') + ' left by hand. Update writes what is automatic and stops the run: make the edits listed here, then start the run again.'));
    }
    var ul = el('ul', 'lrm-files');
    files.forEach(function (f) { ul.append(fileOf(f)); });
    main.append(ul);
    var foot = el('footer', 'lrq-foot lrm-foot'), acts = el('div', 'lrq-acts'), lead = el('div', 'lrq-actsmain'), side = el('div', 'lrq-actsside');
    var up = actionOf(m, 'update'), no = actionOf(m, 'cancel');
    var ub = button(capital(up ? up.label : 'update'), 'btn lrq-btn primary lrm-update', 'update');
    kbd(ub, up && up.key || 'u');
    var cb = button(capital(no ? no.label : 'cancel'), 'btn lrq-btn lrq-danger lrm-cancel', 'cancel');
    kbd(cb, no && no.key || 'c');
    lead.append(ub);
    side.append(cb);
    acts.append(lead, side);
    var msg = el('p', 'lrq-msg', busy ? 'Sending your answer.' : '');
    msg.setAttribute('role', 'alert');
    foot.append(acts, msg);
    dialog.replaceChildren(head, main, foot);
    dialog.querySelectorAll('button[data-lrm="update"], button[data-lrm="cancel"]').forEach(function (b) { /** @type {HTMLButtonElement} */ (b).disabled = busy; });
  }

  // fillCard draws the card the offer leaves in #requests while the dialog
  // is shut.
  function fillCard() {
    var m = r.migrate, from = el('p', 'lrq-from', 'The run offers to update ');
    from.append(el('code', '', m.file || 'its looprail'), ' from spec ' + (m.from_version || '') + ' to ' + (m.to_version || ''));
    var acts = el('div', 'lrq-acts');
    acts.append(button('Review the update', 'btn primary', 'review'));
    card.replaceChildren(from, el('p', 'lrq-text', busy ? 'Your answer is on its way.' : 'Nothing runs until you answer.'), acts);
  }

  function say(words) { var m = dialog.querySelector('.lrq-msg'); if (m) m.textContent = words; }

  function focusFirst() {
    var b = /** @type {HTMLElement} */ (dialog.querySelector('.lrm-update:not([disabled])') || dialog.querySelector('.lrm-later'));
    if (b) b.focus({ preventScroll: true });
  }

  // otherModal is whether another modal of the page is open, as the
  // failure modal.
  function otherModal() {
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some(function (e) { return e !== dialog && e.getClientRects().length > 0; });
  }

  function openDialog() {
    if (!dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
    focusFirst();
  }

  function shutDialog() { if (dialog.open) dialog.close(); }

  // place puts the offer in #requests while it shows, and takes it out
  // otherwise, so #requests holds only the rows of live-requests.js.
  function place(on) {
    holder.hidden = !on;
    if (on && !holder.isConnected) box.prepend(holder);
    else if (!on && holder.isConnected) holder.remove();
  }

  // The ending.

  // ending is what the note says of a run that ended at the offer, with no
  // design: what the person chose, and the places left by hand.
  function ending() {
    var d = el('div', 'lrm-end');
    d.setAttribute('role', 'status');
    var m = offered && offered.migrate || {}, file = m.file || 'the looprail', why;
    if (chose === false) why = 'The run ended at the offer to update ' + file + ': you cancelled it, so no file was written and nothing ran.';
    else if (chose === true && m.by_hand) why = 'The run ended after the update: the automatic steps of ' + file + ' were written, and the places below are left by hand. Make those edits, then start the run again.';
    else if (chose === true) why = 'The run ended after the update, before its looprail loaded.';
    else why = 'The run ended while it offered to update ' + file + ', with no answer from this page.';
    d.append(el('p', 'lrq-from', 'The run ended before it started'), el('p', 'lrq-text', why));
    if (chose === true && m.by_hand) {
      var ul = el('ul', 'lrm-places');
      placesOf(m).forEach(function (x) {
        var li = placeOf(x.p);
        li.prepend(el('code', 'lrm-path', x.f.path), ' ');
        ul.append(li);
      });
      d.append(ul);
    }
    return d;
  }

  // paint follows the open offer: a new one opens the dialog, unless
  // another modal is open; one that closed shuts it.
  function paint() {
    if (!holder) return;
    var now = offerOf();
    if (now) {
      var fresh = now.id !== seen;
      if (fresh) { seen = now.id; shut = false; busy = false; opened = new Set(); chose = null; }
      if (now !== r) {
        var inside = dialog.contains(document.activeElement), at = document.activeElement && /** @type {HTMLElement} */ (document.activeElement).dataset;
        r = offered = now;
        fill();
        fillCard();
        if (inside && at && at.lrm) {
          var same = /** @type {HTMLElement} */ (dialog.querySelector('[data-lrm="' + at.lrm + '"]' + (at.value ? '[data-value="' + CSS.escape(at.value) + '"]' : '')));
          if (same) same.focus({ preventScroll: true });
        }
      }
      card.hidden = false;
      note.hidden = true;
      place(true);
      box.hidden = false;
      if (!shut && !dialog.open && !otherModal()) openDialog();
      return;
    }
    if (r) {
      r = null;
      seen = '';
      busy = false;
      shutDialog();
      card.hidden = true;
    }
    var ended = !!offered && live.over() && !live.design();
    if (ended && note.hidden) note.replaceChildren(ending());
    note.hidden = !ended;
    place(ended);
    if (ended) box.hidden = false;
    else if (!live.requests().length) box.hidden = true;
  }

  // answer posts update or not. The buttons stay disabled until the offer
  // closes, or until the run refuses the answer, whose error shows.
  function answer(update, from) {
    if (!r || busy) return;
    var id = r.id;
    busy = true;
    // The run can end before the post answers, so the choice holds from
    // now, and goes again if the run refuses it.
    chose = update;
    fill();
    fillCard();
    focusFirst();
    live.answer(id, { migrate: { update: update } }).then(function (res) {
      if (res.status >= 200 && res.status < 300 || seen !== id) return;
      chose = null;
      busy = false;
      fill();
      fillCard();
      var b = res.body || {};
      say(b.error || 'The run refused the answer (' + res.status + ').');
      var again = /** @type {HTMLElement} */ (dialog.querySelector('[data-lrm="' + from + '"]'));
      if (dialog.open && again) again.focus({ preventScroll: true });
    });
  }

  // toggle opens or closes the diff of path, or every diff with no path.
  function toggle(path) {
    var files = r ? r.migrate.files || [] : [], all = files.filter(function (f) { return f.diff; }).map(function (f) { return f.path; });
    if (path) { if (opened.has(path)) opened.delete(path); else opened.add(path); }
    else if (all.every(function (p) { return opened.has(p); })) opened.clear();
    else all.forEach(function (p) { opened.add(p); });
    dialog.querySelectorAll('[data-lrm="diff"]').forEach(function (b) {
      var t = /** @type {HTMLButtonElement} */ (b), on = opened.has(t.dataset.value), pre = document.getElementById(t.getAttribute('aria-controls'));
      t.setAttribute('aria-expanded', String(on));
      t.textContent = on ? 'Hide the diff' : 'Show the diff';
      if (pre) pre.hidden = !on;
    });
  }

  // later shuts the dialog and gives the keys to the card that opens it
  // again; Esc does the same through the dialog's close event.
  function later() {
    shut = true;
    shutDialog();
    toCard();
  }

  function toCard() {
    var back = /** @type {HTMLElement} */ (card.querySelector('[data-lrm="review"]'));
    if (r && back && !card.hidden) back.focus({ preventScroll: true });
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrm]'));
    if (!b || !holder || !holder.contains(b) || b.disabled) return;
    e.preventDefault();
    switch (b.dataset.lrm) {
      case 'update': answer(true, 'update'); return;
      case 'cancel': answer(false, 'cancel'); return;
      case 'diff': toggle(b.dataset.value); return;
      case 'later': later(); return;
      case 'review': shut = false; openDialog(); return;
    }
  });

  function keyInDialog(e) {
    e.stopPropagation();
    var t = e.target, typing = t instanceof HTMLTextAreaElement || t instanceof HTMLInputElement || t instanceof HTMLSelectElement;
    if (typing || e.ctrlKey || e.metaKey || e.altKey || !e.key || e.key.length !== 1) return;
    var k = e.key.toLowerCase(), m = r && r.migrate, diff = m && actionOf(m, 'diff');
    if (k === (diff && diff.key || 'd')) { e.preventDefault(); toggle(''); return; }
    var hit = /** @type {HTMLElement} */ (dialog.querySelector('[aria-keyshortcuts="' + k + '"]:not([disabled])'));
    if (hit) { e.preventDefault(); hit.click(); }
  }

  document.addEventListener('DOMContentLoaded', function () {
    box = document.getElementById('requests');
    if (!box) return;
    holder = el('section', 'lrm');
    holder.setAttribute('aria-label', 'The offer to update the files');
    holder.hidden = true;
    card = el('article', 'lrm-card');
    card.hidden = true;
    dialog = /** @type {HTMLDialogElement} */ (el('dialog', 'lrm-sheet'));
    dialog.setAttribute('aria-modal', 'true');
    dialog.setAttribute('aria-labelledby', 'lrm-title');
    dialog.setAttribute('aria-describedby', 'lrm-sub');
    dialog.addEventListener('keydown', keyInDialog);
    // Esc shuts the dialog as Answer later does; the run keeps waiting.
    dialog.addEventListener('cancel', function () { shut = true; });
    dialog.addEventListener('close', function () { if (shut) toCard(); });
    note = el('div', 'lrm-ended');
    note.hidden = true;
    holder.append(card, dialog, note);

    live.onBefore(paint);
  });

  window.looprailMigrate = {
    shows: function () { return !!holder && !holder.hidden; }
  };
})();
