// live-retitle.js lets a person set the run's title from the header of the
// live page, while the server offers it, as the run's retitle says: a
// click on the title, or on the pencil beside it, opens a one-line field.
// The title row shows the looprail's name while the run has no title. Enter posts the title through
// looprail.live.title, an empty one handing the title back to the operator;
// Escape cancels; a refusal shows beside the field, which stays open.
// Once looprail stopped serving the page, the title no longer opens, and
// the pencil is greyed out with a tooltip that says why.
namespace looprail.liveRetitle {
  // Parts are a header's field, its note and its pencil.
  interface Parts {
    form: HTMLFormElement;
    field: HTMLInputElement;
    note: HTMLElement;
    pen: HTMLButtonElement;
  }

  const live = looprail.live;
  let editing: Element | null = null;
  let busy = false;
  let refused = '';

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, words?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  // parts gives a header its pencil and its field, made the first time it
  // is painted, as each view draws its own header, and kept in made.
  const made = new WeakMap<Element, Parts>();

  function parts(head: Element, shown: HTMLElement): Parts {
    const had = made.get(head);
    if (had) return had;
    const h1 = head.querySelector('h1');
    const form = el('form', 'titleedit');
    form.hidden = true;
    const field = el('input', 'titlefield');
    field.type = 'text';
    field.maxLength = 80;
    field.placeholder = 'A few words on what this run is doing';
    field.setAttribute('aria-label', "The run's title");
    field.autocomplete = 'off';
    const note = el('span', 'titlenote');
    note.hidden = true;
    form.append(field, note);
    (head.querySelector('.titlewrap') || shown).after(form);
    const pen = el('button', 'btn retitle');
    // The pencil's icon, drawn with no text, so the header's name reads as
    // it did.
    pen.innerHTML =
      '<svg class="retitleic" viewBox="0 0 16 16" aria-hidden="true"><path d="M11 2.5l2.5 2.5L6 12.5 3 13l.5-3z"/><path d="M9.5 4l2.5 2.5"/></svg>';
    pen.type = 'button';
    pen.title = "Set the run's title";
    pen.setAttribute('aria-label', pen.title);
    pen.hidden = true;
    const wrap = head.querySelector('.titlewrap');
    const name = h1 && h1.querySelector('a');
    if (wrap) wrap.append(pen);
    else if (name) name.after(pen);
    else if (h1) h1.append(pen);
    shown.addEventListener('click', () => {
      open(head);
    });
    shown.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        open(head);
      }
    });
    pen.addEventListener('click', () => {
      open(head);
    });
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      save(field.value);
    });
    field.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        close();
      }
    });
    const p = { form, field, note, pen };
    made.set(head, p);
    return p;
  }

  // gone says looprail stopped serving the page.
  function gone(): boolean {
    return !!(live.gone && live.gone());
  }

  const GONE = "looprail stopped serving this page: the run's title can no longer be set here";

  function open(head: Element): void {
    const p = made.get(head);
    if (!p || !live.run().retitle || gone() || busy) return;
    editing = head;
    refused = '';
    p.field.value = live.run().title || '';
    paint();
    p.field.focus();
    p.field.select();
  }

  function close(): void {
    editing = null;
    refused = '';
    paint();
  }

  function save(value: string): void {
    const title = value.trim();
    if (title === (live.run().title || '')) {
      close();
      return;
    }
    busy = true;
    refused = '';
    paint();
    void live.title(title).then((r) => {
      busy = false;
      if (r.status === 200 || (r.body && r.body.gone)) {
        close();
        return;
      }
      refused = (r.body && r.body.error) || 'The run did not take the title.';
      paint();
    });
  }

  function paint(): void {
    const run = live.run();
    const off = !!run.retitle && gone();
    const may = !!run.retitle && !off;
    if (!may) editing = null;
    document.querySelectorAll('.vtitle').forEach((head) => {
      const shown = head.querySelector<HTMLElement>('.runtitle');
      if (!shown) return;
      const p = parts(head, shown);
      const isOpen = editing === head;
      p.form.hidden = !isOpen;
      p.field.disabled = busy;
      p.note.textContent = refused;
      p.note.hidden = !isOpen || !refused;
      p.pen.hidden = !(may || off) || isOpen;
      p.pen.disabled = off;
      p.pen.title = off ? GONE : "Set the run's title";
      p.pen.setAttribute('aria-label', p.pen.title);
      shown.hidden = isOpen;
      shown.classList.toggle('editable', may);
      if (may) {
        shown.tabIndex = 0;
        shown.setAttribute('role', 'button');
        shown.title = "Change the run's title";
      } else {
        shown.removeAttribute('tabindex');
        shown.removeAttribute('role');
        if (off) shown.title = GONE;
        else shown.removeAttribute('title');
      }
    });
  }

  looprail.kit.ready(() => {
    if (!live) return;
    live.onPaint(paint);
  });
}
