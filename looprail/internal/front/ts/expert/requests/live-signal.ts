// live-signal.js offers Release… and Fail… on a wait step on until.signal
// that takes a signal (LRP-0044), and on no other wait, on both pages.
// buttons(place) makes the two as the Expert page's details draw them; the
// Simple page's server draws the same markup: a button with data-signal,
// the step the signal names, and data-fail on Fail…. A press on either
// asks first, in a small modal of the shell looprail.modal named signal:
// Release asks to confirm, and Fail asks too, with an optional one-line
// message. Keep waiting, which has focus, Esc and the scrim send nothing.
// A confirm posts the signal through looprail.live.signal, and the modal
// then says what became of it, as the command line words it: taken, or
// refused with the run's reason, which changed nothing. Focus goes back
// to the button pressed. This script may load before live-modal.js, so it
// makes the modal at ready time, never as it loads.
namespace looprail.signal {
  // Parts are the modal's own parts, made at ready time.
  interface Parts {
    title: HTMLElement;
    words: HTMLElement;
    field: HTMLElement;
    input: HTMLInputElement;
    said: HTMLElement;
    no: HTMLButtonElement;
    yes: HTMLButtonElement;
  }

  const live = looprail.live;
  let modal: LooprailModalPart | null = null;
  let ui: Parts | null = null;
  // place and fail are the signal the open modal asks about.
  let place = '';
  let fail = false;

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  export function buttons(at: string): HTMLElement {
    const p = el('p', 'lv-signal');
    const release = el('button', 'btn lv-release', 'Release…');
    const failure = el('button', 'btn lv-fail', 'Fail…');
    release.type = failure.type = 'button';
    release.dataset.signal = failure.dataset.signal = at;
    failure.dataset.fail = '';
    release.dataset.k = 'release|' + at;
    failure.dataset.k = 'fail|' + at;
    release.title = 'Release the step: it passes as if its condition held';
    failure.title = 'Fail the step: it fails, with your message as its error';
    p.append(release, ' ', failure);
    return p;
  }

  // ask fills the modal in for the signal of the button b, before it opens.
  function ask(p: Parts, b: HTMLElement): void {
    place = b.dataset.signal || '';
    fail = b.dataset.fail !== undefined;
    p.title.textContent = (fail ? 'Fail' : 'Release') + ' step ' + place + '?';
    p.words.textContent = fail
      ? 'The step fails, as if its condition failed, and the run goes on as a failure says.'
      : 'The step passes, as if its condition held, and the run goes on.';
    p.field.hidden = !fail;
    p.input.value = '';
    p.said.hidden = true;
    p.said.textContent = '';
    p.said.classList.remove('refused');
    p.no.textContent = 'Keep waiting';
    p.yes.hidden = false;
    p.yes.textContent = fail ? 'Fail the step' : 'Release the step';
    p.yes.classList.toggle('signalfail', fail);
  }

  // send posts the signal, and says in the modal what became of it.
  function send(m: LooprailModalPart, p: Parts): void {
    const message = fail ? p.input.value.trim() : '';
    m.busy(true);
    void live.signal(place, fail, message).then((r) => {
      m.busy(false);
      const b = r.body || {};
      const ok = r.status === 200;
      p.said.textContent = b.said || b.error || (ok ? 'The run took the signal.' : 'The run did not take the signal.');
      p.said.classList.toggle('refused', !ok);
      p.said.hidden = false;
      p.yes.hidden = true;
      p.field.hidden = true;
      p.no.textContent = 'Close';
      p.no.focus();
    });
  }

  function make(): void {
    const m = looprail.modal.make({
      el: 'signal',
      label: 'signal-title',
      describe: 'signal-words',
      cls: { sheet: 'signalsheet', head: 'signalhead', body: 'signalbody', foot: 'signalfoot' },
      first: () => (ui && fail && !ui.field.hidden ? ui.input : ui && ui.no),
    });
    if (!m) return;
    modal = m;
    const title = el('h2', '');
    const words = el('p', '');
    title.id = 'signal-title';
    words.id = 'signal-words';
    const field = el('label', 'signalmsg', 'Message, if you give one: one line');
    const input = el('input', '');
    input.type = 'text';
    input.maxLength = 500;
    input.autocomplete = 'off';
    field.append(input);
    const said = el('p', 'signalsaid');
    said.setAttribute('role', 'status');
    const no = el('button', 'btn', 'Keep waiting');
    const yes = el('button', 'btn primary', 'Release the step');
    no.type = yes.type = 'button';
    yes.dataset.answer = '';
    m.head.append(title);
    m.body.append(words, field, said);
    m.foot.append(no, yes);
    ui = { title, words, field, input, said, no, yes };
    const parts = ui;
    no.addEventListener('click', () => {
      m.close();
    });
    yes.addEventListener('click', () => {
      send(m, parts);
    });
    input.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter' || parts.yes.hidden) return;
      e.preventDefault();
      send(m, parts);
    });
  }

  looprail.kit.ready(() => {
    if (!live) return;
    if (looprail.modal) make();
    document.addEventListener('click', (e) => {
      const t = e.target as HTMLElement | null;
      const b = t && t.closest ? t.closest<HTMLElement>('button[data-signal]') : null;
      if (!b || !modal || !ui) return;
      e.preventDefault();
      ask(ui, b);
      modal.open(b);
    });
  });
}
