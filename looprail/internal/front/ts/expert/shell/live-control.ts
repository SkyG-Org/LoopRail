// live-control.js puts the run's controls in the status bar of the live
// page, which stays pinned so a run can always be stopped, or in the run
// bar of a page with no status bar: Pause, which reads Resume while the
// run is paused, and Stop…, which asks first. They show only while the run goes and the server offers them,
// and post the action through looprail.live.control. A refused action shows
// the server's reason beside them, and the server's note shows otherwise.
//
// Stop… asks in a small modal of the shell looprail.modal, named
// controls: Stop the run closes it and posts kill, while Keep running,
// which has focus, Esc and the scrim post nothing. Focus goes back to Stop…
// in every case, and while the kill is sent Stop… stays enabled and focused,
// marked aria-disabled, and takes no click. The modal closes itself when
// the controls leave, as when the run ends. This script may load before
// live-modal.js, so it makes the modal at ready time, never as it loads.
namespace looprail.liveControl {
  const ASK = 'Stop the run?';
  const KILL = 'Its running steps end at once, with no grace. The run keeps its checkpoint, so you can continue it later.';

  // Parts are the controls, made at ready time.
  interface Parts {
    box: HTMLElement;
    toggle: HTMLButtonElement;
    kill: HTMLButtonElement;
    note: HTMLElement;
  }

  const live = looprail.live;
  let ui: Parts | null = null;
  let modal: LooprailModalPart | null = null;
  let keep: HTMLButtonElement | null = null;
  let refused = '';
  let busy = false;

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function send(action: string): void {
    busy = true;
    refused = '';
    paint();
    void live.control(action).then((r) => {
      busy = false;
      refused = r.status === 200 ? '' : (r.body && r.body.error) || 'The run did not take the ' + action + '.';
      paint();
    });
  }

  function paint(): void {
    if (!ui) return;
    const { box, toggle, kill, note } = ui;
    const run = live.run();
    box.hidden = live.over() || !run.controls;
    toggle.textContent = run.pause ? 'Resume' : 'Pause';
    toggle.title = run.pause ? 'Start new steps again' : 'Let the running steps finish, and start no new one';
    toggle.disabled = busy;
    // A disabled button drops focus to body: Kill stays enabled while busy.
    if (busy) kill.setAttribute('aria-disabled', 'true');
    else kill.removeAttribute('aria-disabled');
    note.textContent = refused || run.control_note || '';
    note.classList.toggle('refused', !!refused);
    note.hidden = !note.textContent;
    if (box.hidden && modal && modal.isOpen()) modal.close(true);
  }

  // makeModal makes the modal Kill asks in, with its words in the head and
  // the body and its two answers in the foot.
  function makeModal(): void {
    const m = looprail.modal.make({
      el: 'controls',
      label: 'runkill-title',
      describe: 'runkill-words',
      cls: { sheet: 'runkillsheet', head: 'runkillhead', body: 'runkillbody', foot: 'runkillfoot' },
      first: () => keep,
    });
    if (!m) return;
    modal = m;
    const title = el('h2', '', ASK);
    const words = el('p', '', KILL);
    title.id = 'runkill-title';
    words.id = 'runkill-words';
    const yes = el('button', 'btn runkill', 'Stop the run');
    const no = el('button', 'btn', 'Keep running');
    keep = no;
    yes.type = no.type = 'button';
    m.head.append(title);
    m.body.append(words);
    m.foot.append(no, yes);
    no.addEventListener('click', () => {
      m.close();
    });
    yes.addEventListener('click', () => {
      m.close();
      send('kill');
    });
  }

  looprail.kit.ready(() => {
    const bar = document.getElementById('runbar');
    if (!live || !bar) return;
    const host = document.querySelector('header.top .nowbox') || bar.querySelector('.runend') || bar;
    const box = el('span', 'runcontrols');
    box.dataset.el = 'controls';
    box.hidden = true;
    const toggle = el('button', 'btn runpause', 'Pause');
    const kill = el('button', 'btn runkill', 'Stop…');
    kill.title = 'End the run now, its running steps with it';
    toggle.type = kill.type = 'button';
    const note = el('span', 'runcontrolnote');
    note.hidden = true;
    box.append(toggle, kill, note);
    host.append(box);
    ui = { box, toggle, kill, note };
    if (looprail.modal) makeModal();
    toggle.addEventListener('click', () => {
      send(live.run().pause ? 'resume' : 'pause');
    });
    kill.addEventListener('click', () => {
      if (!busy && modal) modal.open(kill);
    });
    live.onPaint(paint);
  });
}
