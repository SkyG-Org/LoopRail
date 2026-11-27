// live-retitle.js lets a person set the run's title from the header of the
// live page, while the server offers it, as the run's retitle says: a
// click on the title, or on the pencil beside the looprail's name while
// the run has none, opens a one-line field. Enter posts the title through
// looprailLive.title, an empty one handing the title back to the operator;
// Escape cancels; a refusal shows beside the field, which stays open.
// Once looprail stopped serving the page, the title no longer opens, and
// the pencil is greyed out with a tooltip that says why.
(function () {
  'use strict';
  var live = window.looprailLive;
  var editing = null, busy = false, refused = '';
  // PEN is the pencil's icon, drawn with no text, so the header's name
  // reads as it did.
  var PEN = '<svg class="retitleic" viewBox="0 0 16 16" aria-hidden="true"><path d="M11 2.5l2.5 2.5L6 12.5 3 13l.5-3z"/><path d="M9.5 4l2.5 2.5"/></svg>';

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  // parts gives a header its pencil and its field, made the first time it
  // is painted, as each view draws its own header, and kept in made.
  var made = new WeakMap();

  function parts(head) {
    if (made.has(head)) return made.get(head);
    var shown = head.querySelector('.runtitle'), h1 = head.querySelector('h1');
    var form = el('form', 'titleedit');
    form.hidden = true;
    var field = el('input', 'titlefield');
    field.type = 'text';
    field.maxLength = 80;
    field.placeholder = 'A few words on what this run is doing';
    field.setAttribute('aria-label', "The run's title");
    field.autocomplete = 'off';
    var note = el('span', 'titlenote');
    note.hidden = true;
    form.append(field, note);
    shown.after(form);
    var pen = el('button', 'btn retitle');
    pen.innerHTML = PEN;
    pen.type = 'button';
    pen.title = "Set the run's title";
    pen.setAttribute('aria-label', pen.title);
    pen.hidden = true;
    var name = h1 && h1.querySelector('a');
    if (name) name.after(pen); else if (h1) h1.append(pen);
    shown.addEventListener('click', function () { open(head); });
    shown.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); open(head); }
    });
    pen.addEventListener('click', function () { open(head); });
    form.addEventListener('submit', function (e) { e.preventDefault(); save(field.value); });
    field.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') { e.preventDefault(); close(); }
    });
    var p = { form: form, field: field, note: note, pen: pen };
    made.set(head, p);
    return p;
  }

  // gone says looprail stopped serving the page.
  function gone() { return !!(live.gone && live.gone()); }

  var GONE = "looprail stopped serving this page: the run's title can no longer be set here";

  function open(head) {
    if (!live.run().retitle || gone() || busy) return;
    editing = head;
    refused = '';
    var p = parts(head);
    p.field.value = live.run().title || '';
    paint();
    p.field.focus();
    p.field.select();
  }

  function close() {
    editing = null;
    refused = '';
    paint();
  }

  function save(value) {
    var title = value.trim();
    if (title === (live.run().title || '')) { close(); return; }
    busy = true;
    refused = '';
    paint();
    live.title(title).then(function (r) {
      busy = false;
      if (r.status === 200 || (r.body && r.body.gone)) { close(); return; }
      refused = (r.body && r.body.error) || 'The run did not take the title.';
      paint();
    });
  }

  function paint() {
    var run = live.run(), off = !!run.retitle && gone(), may = !!run.retitle && !off;
    if (!may) editing = null;
    document.querySelectorAll('.vtitle').forEach(function (head) {
      var shown = /** @type {HTMLElement | null} */ (head.querySelector('.runtitle'));
      if (!shown) return;
      var p = parts(head), isOpen = editing === head;
      p.form.hidden = !isOpen;
      p.field.disabled = busy;
      p.note.textContent = refused;
      p.note.hidden = !isOpen || !refused;
      p.pen.hidden = !(may || off) || isOpen || !!run.title;
      p.pen.disabled = off;
      p.pen.title = off ? GONE : "Set the run's title";
      p.pen.setAttribute('aria-label', p.pen.title);
      shown.hidden = isOpen || !run.title;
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

  window.LooprailKit.ready(function () {
    if (!live) return;
    live.onPaint(paint);
  });
})();
