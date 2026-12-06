// live-answer.js holds what the scripts that answer the run's requests
// share: live-requests.js, live-ask.js, live-confirm.js, live-failure.js
// and live-migrate.js. It loads right after live.js, before each of them,
// so they may read it as they load. It adds to looprail.requests, which
// live-requests.js fills with the rest:
//
//   el(tag, cls, words)   An element of the tag, with the classes cls and
//                         the text words.
//   buttons(key, base)    A maker of buttons, button(words, cls, how,
//                         value), whose data-<key> says how it answers, with
//                         data-value, and whose classes are base and cls.
//   nameOf(r)             The step r asks about, with its item.
//   closer(cls, key, words, title)
//                         The close button of a modal, which answers
//                         nothing: its data-<key> says dismiss, words
//                         shows beside its cross, and title tells what it
//                         does.
//   later(key, ro)        The close button of the request modal, Later, or
//                         Close for a request ro, answered elsewhere.
//   setBusy(c, on)        Marks c busy, or not, while its answer is in
//                         flight: the modal too while it shows c, and c's
//                         row.
//   send(c, body, what, p)
//                         Posts body to answer c, what as the toast says
//                         it, with p doing the drawer's part.
//   taken(res)            Whether the run took the answer res replies.
//   refusal(res)          The error of a reply that refused the answer.
//   refocus(sheet, first) Puts focus back on first after a refusal, unless
//                         it is elsewhere in sheet than on its close button.
namespace looprail.requests {
  // Answering is the request c a drawer answers: what live-requests.js
  // gives it, as its header says.
  export interface Answering {
    r: LooprailRequestView;
    busy?: boolean;
    posting?: boolean;
    modal: LooprailModalPart | null;
    alive(): boolean;
    shows(): boolean;
    busyChanged?: () => void;
    sent(what: string): void;
  }

  // Poster is the drawer's part of send.
  export interface Poster {
    // start clears what the foot says as the answer goes.
    start(): void;
    // done forgets what was kept for the request once the run took it.
    done(): void;
    // refused shows the refusal: b is its body, words its error.
    refused(b: LooprailReplyBody, words: string): void;
    // first is where focus goes back after a refusal.
    first(): HTMLElement | null;
  }

  // Button makes a button of words, with the classes cls, how it answers
  // and with what.
  export type Button = (words: string, cls: string, how?: string, value?: string | boolean) => HTMLButtonElement;

  export function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, words?: string | null): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  export function buttons(key: string, base?: string): Button {
    return (words, cls, how, value) => {
      const b = el('button', [base, cls].filter(Boolean).join(' '), words);
      b.type = 'button';
      if (how) b.dataset[key] = how;
      if (value !== undefined) b.dataset.value = String(value);
      return b;
    };
  }

  export function nameOf(r: LooprailRequestView): string {
    return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : '');
  }

  export function closer(cls: string, key: string, words: string, title: string): HTMLButtonElement {
    const x = buttons(key)('', cls, 'dismiss');
    x.title = title;
    x.append(el('span', 'lrq-xt', words));
    x.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M4 4l10 10M14 4L4 14"/></svg>');
    return x;
  }

  export function later(key: string, ro: boolean): HTMLButtonElement {
    const x = closer('btn lrq-x lrc-x', key, ro ? 'Close' : 'Later', ro ? 'Close' : 'Close without answering: the run keeps waiting for you');
    x.setAttribute('aria-label', ro ? 'Close' : 'Close without answering');
    return x;
  }

  export function setBusy(c: Answering, on: boolean): void {
    c.busy = on;
    if (c.shows() && c.modal) c.modal.busy(on);
    if (c.busyChanged) c.busyChanged();
  }

  export function taken(res: LooprailReply): boolean {
    return res.status >= 200 && res.status < 300;
  }

  export function refusal(res: LooprailReply): string {
    return (res.body && res.body.error) || 'The run refused the answer (' + res.status + ').';
  }

  export function refocus(sheet: HTMLElement, first: HTMLElement | null): void {
    const a = document.activeElement;
    if (first && (!a || !sheet.contains(a) || a.closest('.lrq-x'))) first.focus({ preventScroll: true });
  }

  // send posts body to answer c. The modal is busy until the run takes it;
  // a refusal gives the buttons back and shows its error, and focus goes
  // back to p.first() when it was on nothing else in the modal.
  export function send(c: Answering, body: object, what: string, p: Poster): void {
    if (c.busy) return;
    setBusy(c, true);
    c.posting = true;
    p.start();
    void looprail.live.answer(c.r.id, body).then((res) => {
      if (taken(res)) {
        p.done();
        c.sent(what);
        return;
      }
      c.posting = false;
      if (!c.alive()) return;
      setBusy(c, false);
      p.refused(res.body || {}, refusal(res));
      if (c.shows() && c.modal) refocus(c.modal.sheet, p.first());
    });
  }
}
