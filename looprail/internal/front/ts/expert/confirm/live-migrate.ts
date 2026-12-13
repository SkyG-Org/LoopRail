// live-migrate.js draws the offer to update the files on the live page: a
// run started on a looprail of an older spec major asks, before its file
// loads, whether to update every file it would load. The offer comes
// before the design, so the script paints through looprail.live.onBefore,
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
// that says why, from the run's view on a page opened after it ended. Every answer goes through looprail.requests.post. It is
// looprail.migrate:
//
//   shows()   Whether the offer, or the note of a run that ended at it,
//             shows in #requests, which keeps the panel in view.
namespace looprail.migrate {
  // Offer is a request of the kind migrate, with the offer it carries.
  type Offer = LooprailRequestView & { migrate: LooprailMigrateView };

  // MigratePost is what Update or Cancel posts, as migratePost in
  // web/migrate.go reads it.
  interface MigratePost {
    update: boolean;
  }

  // Parts are what the script draws in #requests, made once the page has
  // loaded: holder, which holds the card, the dialog and the note.
  interface Parts {
    live: typeof looprail.live;
    box: HTMLElement;
    holder: HTMLElement;
    card: HTMLElement;
    dialog: HTMLDialogElement;
    note: HTMLElement;
  }

  const page: { live?: typeof looprail.live } = looprail;
  const live = page.live;
  let parts: Parts | null = null;
  // r is the offer drawn, seen its id once drawn, shut whether a person
  // shut the dialog on it, busy whether an answer is on its way, opened the
  // paths whose diff is open, chose what the last answer taken chose, and
  // filled the id of the offer the dialog holds.
  let r: Offer | null = null;
  let seen = '';
  let filled = '';
  let shut = false;
  let busy = false;
  let opened = new Set<string>();
  let chose: boolean | null = null;
  let offered: Offer | null = null;
  let seq = 0;

  const req = looprail.requests;
  const el = req.el;
  const button = req.buttons('lrm');

  function capital(s: string): string {
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : s;
  }

  function offerOf(l: typeof looprail.live): Offer | null {
    return l.requests().find((q): q is Offer => q.kind === 'migrate' && !!q.migrate) || null;
  }

  function actionOf(m: LooprailMigrateView, id: string): LooprailMigrateView['actions'][number] | null {
    return (m.actions || []).find((a) => a.id === id) || null;
  }

  // Placed is what placesOf reads of a file: its path and its places.
  type Placed = { path: string; places?: LooprailMigratePlace[] };

  function placesOf(m: { files?: Placed[] }): { f: Placed; p: LooprailMigratePlace }[] {
    const out: { f: Placed; p: LooprailMigratePlace }[] = [];
    for (const f of m.files || []) for (const p of f.places || []) out.push({ f, p });
    return out;
  }

  // The dialog.

  function diffOf(f: LooprailMigrateFile, id: string): HTMLElement {
    const pre = el('pre', 'lrm-diff');
    pre.id = id;
    pre.tabIndex = 0;
    pre.setAttribute('aria-label', 'The diff of ' + f.path);
    for (const line of String(f.diff || '')
      .replace(/\n$/, '')
      .split('\n')) {
      const c =
        line.indexOf('+++') === 0 || line.indexOf('---') === 0
          ? 'is-file'
          : line.charAt(0) === '+'
            ? 'is-add'
            : line.charAt(0) === '-'
              ? 'is-del'
              : line.indexOf('@@') === 0
                ? 'is-hunk'
                : '';
      pre.append(el('span', c, line || ' '));
    }
    pre.hidden = !opened.has(f.path);
    return pre;
  }

  function placeOf(p: LooprailMigratePlace): HTMLElement {
    const li = el('li', 'lrm-place');
    const at: string[] = [];
    if (p.line) at.push('line ' + p.line);
    if (p.field) at.push(p.field);
    if (at.length) li.append(el('code', 'lrm-at', at.join(' · ')), ' ');
    li.append(el('span', 'lrm-ptext', p.text || ''));
    const guide = el('span', 'lrm-guide', 'Guide step ');
    guide.append(el('code', '', p.fix || ''));
    li.append(' ', guide);
    return li;
  }

  function warningOf(w: LooprailMigrateWarning): HTMLElement {
    const li = el('li', 'lrm-warning');
    li.append(el('p', 'lrm-wline', w.line));
    const listed = w.listed || [];
    if (listed.length) {
      const ul = el('ul', 'lrm-wlisted');
      for (const l of listed) ul.append(el('li', '', l));
      li.append(ul);
    }
    return li;
  }

  function fileOf(f: LooprailMigrateFile): HTMLElement {
    const li = el('li', 'lrm-file');
    const top = el('div', 'lrm-ftop');
    top.append(el('code', 'lrm-path', f.path), el('span', 'lrm-counts', f.counts || ''));
    li.append(top);
    const by = el('p', 'lrm-by');
    if (f.step) {
      by.append('Run by the step ');
      by.append(el('code', '', f.step));
    } else by.textContent = 'The looprail the run was started on';
    if (f.version) by.append(' · spec ' + f.version);
    li.append(by);
    const notes: string[] = [];
    if (f.tracked && f.dirty) notes.push('Git tracks it and it has changes not committed: commit them first to keep the update apart from them.');
    else if (f.dirty) notes.push('It has changes git has not committed.');
    if (f.backup) notes.push('It gets a copy at ' + f.backup + ' before it is written.');
    if (f.writable === false) notes.push('It cannot be written, so the update fails.');
    for (const n of notes) li.append(el('p', 'lrm-note', n));
    const places = f.places || [];
    if (places.length) {
      li.append(el('p', 'lrm-h', (places.length === 1 ? 'A place' : places.length + ' places') + ' left by hand'));
      const ul = el('ul', 'lrm-places');
      for (const p of places) ul.append(placeOf(p));
      li.append(ul);
    }
    if (f.diff) {
      const id = 'lrm-diff-' + ++seq;
      const open = opened.has(f.path);
      const t = button(open ? 'Hide the diff' : 'Show the diff', 'lrq-mini lrm-toggle', 'diff', f.path);
      t.setAttribute('aria-expanded', String(open));
      t.setAttribute('aria-controls', id);
      li.append(t, diffOf(f, id));
    } else li.append(el('p', 'lrm-note', 'No automatic step changes it.'));
    return li;
  }

  function kbd(b: HTMLElement, key: string): void {
    const k = el('kbd', 'lrq-kbd', key.toUpperCase());
    k.setAttribute('aria-hidden', 'true');
    b.append(k);
    b.setAttribute('aria-keyshortcuts', key);
  }

  // fill draws the dialog of the offer o. Drawn again on the same offer
  // while no answer is on its way, it keeps the message, as a refusal, and
  // where the files are scrolled to.
  function fill(p: Parts, o: Offer): void {
    const m = o.migrate;
    const was = filled === o.id && !busy ? p.dialog : null;
    const kept = was?.querySelector('.lrq-msg')?.textContent || '';
    const top = was?.querySelector('.lrm-main')?.scrollTop || 0;
    const head = el('header', 'lrm-head');
    const tt = el('div', 'lrm-tt');
    const title = el('h2', '');
    title.id = 'lrm-title';
    title.append('Update ', el('code', '', m.file || 'the looprail'), ' to spec ' + (m.to_version || ''));
    const files = m.files || [];
    const sub = el(
      'p',
      'lrq-sub',
      'It loads files as old as spec ' +
        (m.from_version || '') +
        '. ' +
        (files.length === 1 ? 'One file' : files.length + ' files') +
        ' would be updated. Nothing runs until you answer.',
    );
    sub.id = 'lrm-sub';
    tt.append(title, sub);
    const later = button('Answer later', 'lrq-x lrm-later', 'later');
    later.title = 'Close without answering: the run keeps waiting';
    head.append(el('span', 'lrq-badge lrm-badge', 'Update'), tt, later);
    const main = el('div', 'lrm-main');
    if (m.by_hand) {
      const n = placesOf(m).length;
      main.append(
        el(
          'p',
          'lrm-lead',
          (n === 1 ? 'A step is' : 'Steps are') + ' left by hand. Update writes what is automatic and stops the run: make the edits listed here, then start the run again.',
        ),
      );
    }
    const ul = el('ul', 'lrm-files');
    for (const f of files) ul.append(fileOf(f));
    main.append(ul);
    const warnings = m.warnings || [];
    if (warnings.length) {
      main.append(el('p', 'lrm-h', (warnings.length === 1 ? 'A file' : warnings.length + ' files') + ' still will not load once updated'));
      const wl = el('ul', 'lrm-warnings');
      for (const w of warnings) wl.append(warningOf(w));
      main.append(wl);
    }
    const foot = el('footer', 'lrq-foot lrm-foot');
    const acts = el('div', 'lrq-acts');
    const lead = el('div', 'lrq-actsmain');
    const side = el('div', 'lrq-actsside');
    const up = actionOf(m, 'update');
    const no = actionOf(m, 'cancel');
    const ub = button(capital(up ? up.label : 'update'), 'btn lrq-btn primary lrm-update', 'update');
    kbd(ub, up?.key || 'u');
    const cb = button(capital(no ? no.label : 'cancel'), 'btn lrq-btn lrq-danger lrm-cancel', 'cancel');
    kbd(cb, no?.key || 'c');
    lead.append(ub);
    side.append(cb);
    acts.append(lead, side);
    const msg = el('p', 'lrq-msg', busy ? 'Sending your answer.' : kept);
    msg.setAttribute('role', 'alert');
    foot.append(acts, msg);
    p.dialog.replaceChildren(head, main, foot);
    main.scrollTop = top;
    filled = o.id;
    for (const b of p.dialog.querySelectorAll<HTMLButtonElement>('button[data-lrm="update"], button[data-lrm="cancel"]')) b.disabled = busy;
  }

  // fillCard draws the card the offer leaves in #requests while the dialog
  // is shut.
  function fillCard(p: Parts, o: Offer): void {
    const m = o.migrate;
    const from = el('p', 'lrq-from', 'The run offers to update ');
    from.append(el('code', '', m.file || 'its looprail'), ' from spec ' + (m.from_version || '') + ' to ' + (m.to_version || ''));
    const acts = el('div', 'lrq-acts');
    acts.append(button('Review the update', 'btn primary', 'review'));
    p.card.replaceChildren(from, el('p', 'lrq-text', busy ? 'Your answer is on its way.' : 'Nothing runs until you answer.'), acts);
  }

  function say(p: Parts, words: string): void {
    const m = p.dialog.querySelector('.lrq-msg');
    if (m) m.textContent = words;
  }

  function focusFirst(p: Parts): void {
    const b = p.dialog.querySelector<HTMLElement>('.lrm-update:not([disabled])') || p.dialog.querySelector<HTMLElement>('.lrm-later');
    if (b) b.focus({ preventScroll: true });
  }

  // otherModal is whether another modal of the page is open, as the
  // failure modal.
  function otherModal(p: Parts): boolean {
    return Array.from(document.querySelectorAll('[aria-modal="true"]')).some((e) => e !== p.dialog && e.getClientRects().length > 0);
  }

  function openDialog(p: Parts): void {
    if (!p.dialog.open && typeof p.dialog.showModal === 'function') p.dialog.showModal();
    focusFirst(p);
  }

  function shutDialog(p: Parts): void {
    if (p.dialog.open) p.dialog.close();
  }

  // place puts the offer in #requests while it shows, and takes it out
  // otherwise, so #requests holds only the rows of live-requests.js.
  function place(p: Parts, on: boolean): void {
    p.holder.hidden = !on;
    if (on && !p.holder.isConnected) p.box.prepend(p.holder);
    else if (!on && p.holder.isConnected) p.holder.remove();
  }

  // The ending.

  // choseOf is what the run's view says the run chose at the offer it ended
  // at: true for update, false for cancel, null for neither.
  function choseOf(end: LooprailMigrateEndView | null): boolean | null {
    if (end?.chose === 'update') return true;
    if (end?.chose === 'cancel') return false;
    return null;
  }

  // ending is what the note says of a run that ended at the offer, with no
  // design: what the person chose, and the places left by hand. A page that
  // did not see the offer, or saw no answer to it, as one opened after the
  // run ended, says it from end, the run's view of the offer, and never
  // that you cancelled it: the run cannot tell who did.
  function ending(end: LooprailMigrateEndView | null): HTMLElement {
    const d = el('div', 'lrm-end');
    d.setAttribute('role', 'status');
    const m: { file?: string; by_hand?: boolean; files?: Placed[] } = offered?.migrate || end || {};
    const file = m.file || 'the looprail';
    const mine = chose !== null;
    const how = mine ? chose : choseOf(end);
    let why: string;
    if (how === false && mine) why = 'The run ended at the offer to update ' + file + ': you cancelled it, so no file was written and nothing ran.';
    else if (how === false) why = 'The run ended at the offer to update ' + file + ': the run was cancelled, so no file was written and nothing ran.';
    else if (how === true && m.by_hand)
      why =
        'The run ended after the update: the automatic steps of ' +
        file +
        ' were written, and the places below are left by hand. Make those edits, then start the run again.';
    else if (how === true) why = 'The run ended after the update, before its looprail loaded.';
    else why = 'The run ended while it offered to update ' + file + ', with no answer from this page.';
    d.append(el('p', 'lrq-from', 'The run ended before it started'), el('p', 'lrq-text', why));
    if (how === true && m.by_hand) {
      const ul = el('ul', 'lrm-places');
      for (const x of placesOf(m)) {
        const li = placeOf(x.p);
        li.prepend(el('code', 'lrm-path', x.f.path), ' ');
        ul.append(li);
      }
      d.append(ul);
    }
    return d;
  }

  // paint follows the open offer: a new one opens the dialog, unless
  // another modal is open; one that closed shuts it.
  function paint(): void {
    const p = parts;
    if (!p) return;
    const now = offerOf(p.live);
    if (now) {
      const fresh = now.id !== seen;
      if (fresh) {
        seen = now.id;
        shut = false;
        busy = false;
        opened = new Set();
        chose = null;
        filled = '';
      }
      // The same offer sent again, as in a snapshot, keeps the dialog as
      // it is drawn: its message, where it is scrolled and the focus.
      if (!r || now.id !== r.id || JSON.stringify(now.migrate) !== JSON.stringify(r.migrate)) {
        const active = document.activeElement;
        const inside = p.dialog.contains(active);
        const at = active instanceof HTMLElement ? active.dataset : null;
        r = offered = now;
        fill(p, now);
        fillCard(p, now);
        if (inside && at?.lrm) {
          const same = p.dialog.querySelector<HTMLElement>(
            '[data-lrm="' + at.lrm + '"]' + (at.value ? '[data-value="' + CSS.escape(at.value) + '"]' : ''),
          );
          if (same) same.focus({ preventScroll: true });
        }
      } else r = offered = now;
      p.card.hidden = false;
      p.note.hidden = true;
      place(p, true);
      p.box.hidden = false;
      if (!shut && !p.dialog.open && !otherModal(p)) openDialog(p);
      return;
    }
    if (r) {
      r = null;
      seen = '';
      filled = '';
      busy = false;
      shutDialog(p);
      p.card.hidden = true;
    }
    // A page that opens after the run ended at the offer never saw it: the
    // run's view says what it was.
    const end = p.live.run().migrate || null;
    const ended = (!!offered || !!end) && p.live.over() && !p.live.design();
    if (ended && p.note.hidden) p.note.replaceChildren(ending(end));
    p.note.hidden = !ended;
    place(p, ended);
    if (ended) p.box.hidden = false;
    else if (!p.live.requests().length) p.box.hidden = true;
  }

  // answer posts update or not. The buttons stay disabled until the offer
  // closes, or until the run refuses the answer, whose error shows.
  function answer(p: Parts, update: boolean, from: string): void {
    const o = r;
    if (!o || busy) return;
    const id = o.id;
    busy = true;
    // The run can end before the post answers, so the choice holds from
    // now, and goes again if the run refuses it.
    chose = update;
    fill(p, o);
    fillCard(p, o);
    focusFirst(p);
    const post: { migrate: MigratePost } = { migrate: { update } };
    req.post(id, post, {
      alive: () => seen === id,
      refused: (_res, words) => {
        chose = null;
        busy = false;
        // seen is still id, so r is the offer it names, maybe taken again.
        const again = r || o;
        fill(p, again);
        fillCard(p, again);
        say(p, words);
        const back = p.dialog.querySelector<HTMLElement>('[data-lrm="' + from + '"]');
        if (p.dialog.open && back) back.focus({ preventScroll: true });
      },
    });
  }

  // toggle opens or closes the diff of path, or every diff with no path.
  function toggle(p: Parts, path: string): void {
    const files = r ? r.migrate.files || [] : [];
    const all = files.filter((f) => f.diff).map((f) => f.path);
    if (path) {
      if (opened.has(path)) opened.delete(path);
      else opened.add(path);
    } else if (all.every((x) => opened.has(x))) opened.clear();
    else for (const x of all) opened.add(x);
    for (const t of p.dialog.querySelectorAll<HTMLButtonElement>('[data-lrm="diff"]')) {
      const on = opened.has(t.dataset.value ?? '');
      const pre = document.getElementById(t.getAttribute('aria-controls') ?? '');
      t.setAttribute('aria-expanded', String(on));
      t.textContent = on ? 'Hide the diff' : 'Show the diff';
      if (pre) pre.hidden = !on;
    }
  }

  // later shuts the dialog and gives the keys to the card that opens it
  // again; Esc does the same through the dialog's close event.
  function later(p: Parts): void {
    shut = true;
    shutDialog(p);
    toCard(p);
  }

  function toCard(p: Parts): void {
    const back = p.card.querySelector<HTMLElement>('[data-lrm="review"]');
    if (r && back && !p.card.hidden) back.focus({ preventScroll: true });
  }

  function clicked(e: MouseEvent): void {
    const p = parts;
    const t = e.target instanceof Element ? e.target : null;
    const b = t?.closest<HTMLButtonElement>('[data-lrm]');
    if (!b || !p || !p.holder.contains(b) || b.disabled) return;
    e.preventDefault();
    switch (b.dataset.lrm) {
      case 'update':
        answer(p, true, 'update');
        return;
      case 'cancel':
        answer(p, false, 'cancel');
        return;
      case 'diff':
        toggle(p, b.dataset.value ?? '');
        return;
      case 'later':
        later(p);
        return;
      case 'review':
        shut = false;
        openDialog(p);
        return;
    }
  }

  function keyInDialog(p: Parts, e: KeyboardEvent): void {
    e.stopPropagation();
    const t = e.target;
    const typing = t instanceof HTMLTextAreaElement || t instanceof HTMLInputElement || t instanceof HTMLSelectElement;
    if (typing || e.ctrlKey || e.metaKey || e.altKey || !e.key || e.key.length !== 1) return;
    const k = e.key.toLowerCase();
    const diff = r ? actionOf(r.migrate, 'diff') : null;
    if (k === (diff?.key || 'd')) {
      e.preventDefault();
      toggle(p, '');
      return;
    }
    const hit = p.dialog.querySelector<HTMLElement>('[aria-keyshortcuts="' + k + '"]:not([disabled])');
    if (hit) {
      e.preventDefault();
      hit.click();
    }
  }

  function loaded(l: typeof looprail.live): void {
    const box = document.getElementById('requests');
    if (!box) return;
    const holder = el('section', 'lrm');
    holder.setAttribute('aria-label', 'The offer to update the files');
    holder.hidden = true;
    const card = el('article', 'lrm-card');
    card.hidden = true;
    const dialog = el('dialog', 'lrm-sheet');
    dialog.setAttribute('aria-modal', 'true');
    dialog.setAttribute('aria-labelledby', 'lrm-title');
    dialog.setAttribute('aria-describedby', 'lrm-sub');
    const note = el('div', 'lrm-ended');
    note.hidden = true;
    const p: Parts = { live: l, box, holder, card, dialog, note };
    dialog.addEventListener('keydown', (e) => keyInDialog(p, e));
    // Esc shuts the dialog as Answer later does; the run keeps waiting.
    dialog.addEventListener('cancel', () => {
      shut = true;
    });
    dialog.addEventListener('close', () => {
      if (shut) toCard(p);
    });
    holder.append(card, dialog, note);
    parts = p;

    l.onBefore(paint);
  }

  // shows is whether the offer, or the note of a run that ended at it,
  // shows in #requests.
  export function shows(): boolean {
    return !!parts && !parts.holder.hidden;
  }

  // start binds the clicks and draws the offer once the page has loaded,
  // when the page is live.
  export function start(): void {
    const l = live;
    if (!l) return;
    document.addEventListener('click', clicked);
    document.addEventListener('DOMContentLoaded', () => loaded(l));
  }

  start();
}
