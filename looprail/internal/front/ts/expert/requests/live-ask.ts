// live-ask.js draws a typed question, one with a kind: a question a step's
// agent asks, whose source is agent, or a human step's with input
// (LRP-0040), in the request modal that live-requests.js makes and mounts:
// the parts it draws for a request c, c.view, are its head (the title,
// whose id names the dialog, and the close button, through
// looprail.requests.head, read at fill time, never as this script
// loads), its body and its foot. The body holds the prompt as Markdown,
// built from text so its raw HTML shows as text, an image as its alt text,
// and a link opens only on a click, in a new tab; the files the question
// shows, listed by name, an image previewed, and fetched by the question's
// id and index; the run's operator's proposal, as a suggestion with its
// evidence and Use this answer, so nothing is sent without a click; the
// answer's control, the kind's: a radio button per option for choice and a
// checkbox per option for multi_choice, each with its label and
// description, under a heading per group, the groups in the order each
// first appears and the options with none first, the default checked, or
// else the options that start selected, the form's fields for form, each
// with its error, a list field as the grid of live-grid.js, which sends
// nothing while it flags a problem and flags in place an item the server
// refused, and a text box for text, with the question's default filled in;
// and, for an agent's question, Add files, which sends files with the
// answer and lists them. The foot holds Yes and No for confirm, else Send
// the answer, and for an agent's question Let the agent decide, which
// sends the action decline. A human step's question takes its value alone:
// no files, no note and no decline, and the run's Stop… stops the run
// instead of answering it. Focus lands on the first control of the answer
// in the body; a yes-or-no question has none, so focus lands on the button
// its default names, else on the modal's close button. Ctrl or Cmd with
// Enter in the body sends the answer, and so does Enter in a line of text
// of the answer, such as a form's field. A form missing a required field
// shows the error on that field and sends nothing. While an answer is in
// flight the modal is busy the shell's way; once the run took it
// live-requests.js moves on, and a refusal shows in the modal, which stays
// open. What was picked or typed, and the errors that show, stay by
// request id while the page is open: across a close, a reopen and a redraw.
// Every answer goes through looprail.requests.send, every file through
// looprail.live.upload, and clicks bind by delegation on document. It is
// looprail.ask:
//
//   is(r)          Whether r is a typed question, an agent's or a human
//                  step's, to answer on this page.
//   fill(c)        Draws c.view for the request c.r.
//   update(c, r)   Takes the question again: the proposal, the files sent
//                  and the errors change in place, and anything else draws
//                  the parts again, with what was entered kept.
//   submit(c)      Sends the answer the control holds.
//   first(c)       Where focus lands when the modal opens.
//   key(c, e)      Hears a key pressed in the modal first.
//   use(find)      find(id) gives the request c by its id.
namespace looprail.ask {
  type Asked = looprail.requests.Asked;

  // Field is a form field drawn: its field, its control and its error. An
  // array field's control is the root of its grid, which live-grid.js draws.
  export interface Field {
    f: LooprailFormField;
    input: HTMLInputElement | HTMLSelectElement | HTMLElement;
    grid?: looprail.grid.Grid;
    err: HTMLElement;
  }

  // FormValue is a form field's value as the answer gives it: a grid's
  // list, true or false, or the text typed, which the server reads by the
  // field's type.
  type FormValue = unknown[] | boolean | string;

  // The answers, in the shape of the question's kind, as serveAnswer in
  // web/ask.go reads them: the text of a text question or the id of a
  // choice, true or false for confirm, the ids picked for multi_choice, the
  // values of a form by field, the operator's proposal with its note, or
  // the action decline, which leaves the question to the agent.
  type TextAnswer = { values: string };
  type ConfirmAnswer = { values: boolean };
  type MultiAnswer = { values: string[] };
  type FormAnswer = { values: Record<string, FormValue> };
  type ProposalAnswer = { values: unknown; text?: string };
  type Decline = { action: 'decline' };
  type Answer = TextAnswer | ConfirmAnswer | MultiAnswer | FormAnswer | ProposalAnswer | Decline;

  // Entered is what a control holds, to draw it again as it was: the text
  // or the id picked, the ids checked, or a form's text and grids by field.
  type Entered = string | string[] | Record<string, string | looprail.grid.State>;

  // Kept is what was entered, and the errors and the message that show.
  interface Kept {
    entered: Entered | null;
    errors: LooprailFieldError[] | null;
    msg: string;
  }

  const live = looprail.live;
  let seq = 0;
  let finder: (id: string) => Asked | null | undefined = () => null;
  // kept holds, by request id, what was entered, and the errors and the
  // message that show.
  const kept: Record<string, Kept> = {};

  const req = looprail.requests;
  const el = req.el;
  const nameOf = req.nameOf;
  const make = req.buttons('lra', 'btn');

  // button makes a button of the parts; one that answers carries
  // data-answer, which the shell disables while the answer is in flight.
  function button(words: string, cls: string, how: string, value?: boolean): HTMLButtonElement {
    const b = make(words, cls, how, value);
    b.dataset.answer = '';
    return b;
  }

  export function is(r: LooprailRequestView | null | undefined): boolean {
    return !!r && r.kind === 'question' && !r.failure && (r.source === 'agent' || !!r.question_kind) && !r.elsewhere;
  }
  // agents tells whether r is a step's agent's question, which alone takes
  // files and decline; a human step's takes its value alone.
  function agents(r: LooprailRequestView): boolean {
    return r.source === 'agent';
  }
  function kindOf(r: LooprailRequestView): string {
    return r.question_kind || 'text';
  }
  function given(v: unknown): boolean {
    return v !== undefined && v !== null;
  }
  function optionWords(o: { id: string; label?: string }): string {
    return o.label || o.id;
  }
  function keptOf(id: string): Kept {
    if (!kept[id]) kept[id] = { entered: null, errors: null, msg: '' };
    return kept[id];
  }
  function isLine(input: Field['input']): input is HTMLInputElement | HTMLSelectElement {
    return input instanceof HTMLInputElement || input instanceof HTMLSelectElement;
  }

  // prompt is the question's Markdown, whose links open in a new tab.
  function prompt(r: LooprailRequestView): HTMLElement {
    return looprail.markdown.container(typeof r.prompt === 'string' && r.prompt ? r.prompt : r.ask || '', { cls: 'lra-prompt' });
  }

  function size(n: number | undefined): string {
    if (!(n !== undefined && n > 0)) return '';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return Math.round(n / 1024) + ' KB';
    return (n / 1024 / 1024).toFixed(1) + ' MB';
  }

  function attachmentURL(r: LooprailRequestView, i: number): string {
    return 'content?' + new URLSearchParams({ of: 'attachment', id: r.id, index: String(i) }).toString();
  }

  // files lists the files the question shows: an image previewed, each a
  // link that downloads it.
  function files(r: LooprailRequestView): HTMLElement {
    const list = el('ul', 'lra-files');
    list.setAttribute('aria-label', agents(r) ? 'Files the agent shows' : 'Files the question shows');
    (r.attachments || []).forEach((a, i) => {
      const li = el('li', 'lra-file');
      const link = el('a', 'lra-flink', a.label || a.name || 'file ' + (i + 1));
      link.href = attachmentURL(r, i);
      link.setAttribute('download', a.name || '');
      if (a.image) {
        const img = el('img', 'lra-preview');
        img.src = attachmentURL(r, i);
        img.alt = a.label || a.name || '';
        img.loading = 'lazy';
        li.append(img);
      }
      li.append(link);
      const about = [a.label && a.name ? a.name : '', a.type ? a.type.split(';')[0] : '', size(a.size)].filter(Boolean).join(' · ');
      if (about) li.append(el('span', 'lra-fabout', about));
      list.append(li);
    });
    return list;
  }

  // valueWords is a value of the question's kind as a person reads it.
  function valueWords(r: LooprailRequestView, v: unknown): string {
    const k = kindOf(r);
    const label = (id: unknown): string => {
      const o = (r.options || []).filter((x) => x.id === id)[0];
      return o ? optionWords(o) : String(id);
    };
    if (k === 'confirm') return v === true ? 'Yes' : v === false ? 'No' : String(v);
    if (k === 'choice') return label(v);
    if (k === 'multi_choice') return Array.isArray(v) ? (v.length ? v.map(label).join(', ') : 'None of them') : String(v);
    return typeof v === 'string' ? v : JSON.stringify(v);
  }

  // valueShown is the proposal's value v: in words, or, an object or a
  // list a choice does not name, a form's answer among them, as
  // looprail.json.value draws it, with the value of each secret field
  // masked: its line, or a chip that opens it whole in the viewer.
  function valueShown(r: LooprailRequestView, v: unknown): HTMLElement {
    const k = kindOf(r);
    if (v === null || typeof v !== 'object' || (k === 'multi_choice' && Array.isArray(v))) return el('p', 'lra-pvalue', valueWords(r, v));
    const box = el('div', 'lra-pvalue');
    box.append(looprail.json.valueEl(v, { label: "the operator's proposal" }));
    return box;
  }

  // proposalBody is what Use this answer posts: the proposal's value, or
  // its text for a text question with none, and its text beside a value.
  function proposalBody(r: LooprailRequestView): ProposalAnswer {
    const p = r.proposal || {};
    if (given(p.value)) return p.text ? { values: p.value, text: p.text } : { values: p.value };
    return { values: p.text || '' };
  }

  function proposal(r: LooprailRequestView): HTMLElement | null {
    const p = r.proposal;
    if (!p || (!given(p.value) && !p.text)) return null;
    const box = el('section', 'lra-proposal');
    box.setAttribute('aria-label', 'The operator proposes an answer');
    box.append(el('p', 'lra-plead', "The run's operator proposes"), valueShown(r, given(p.value) ? p.value : p.text));
    if (given(p.value) && p.text) box.append(looprail.markdown.container(p.text, { cls: 'lra-pnote' }));
    if (p.evidence) box.append(looprail.markdown.container('Why: ' + p.evidence, { cls: 'lra-pwhy' }));
    box.append(button('Use this answer', '', 'proposal'));
    return box;
  }

  // groupsOf are the options of r by group: those with none first, then
  // each group in the order its first option comes.
  function groupsOf(r: LooprailRequestView): { name: string; options: NonNullable<LooprailRequestView['options']> }[] {
    const out: { name: string; options: NonNullable<LooprailRequestView['options']> }[] = [{ name: '', options: [] }];
    for (const o of r.options || []) {
      const name = o.group || '';
      let g = out.find((x) => x.name === name);
      if (!g) out.push((g = { name: name, options: [] }));
      g.options.push(o);
    }
    return out.filter((g) => g.options.length);
  }

  // picks are the ids the control starts with checked: the default's, or
  // else those of the options that start selected.
  function picks(r: LooprailRequestView): unknown[] {
    const def = r.default;
    if (given(def)) return Array.isArray(def) ? def : [def];
    return (r.options || []).filter((o) => o.selected).map((o) => o.id);
  }

  // choiceList is a fieldset of radio buttons or checkboxes, one per option,
  // each group's under its heading, with the ids in picked checked.
  function choiceList(r: LooprailRequestView, type: 'radio' | 'checkbox', picked: unknown[]): HTMLElement {
    const set = el('fieldset', 'lra-choices');
    const name = 'lra-' + ++seq;
    let n = 0;
    set.append(el('legend', 'lrq-label', type === 'radio' ? 'Pick one' : 'Pick any'));
    for (const g of groupsOf(r)) {
      let holder: HTMLElement = set;
      if (g.name) {
        holder = el('fieldset', 'lra-group');
        holder.append(el('legend', 'lra-glabel', g.name));
        set.append(holder);
      }
      for (const o of g.options) {
        const id = name + '-' + n++;
        holder.append(option(o, type, name, id, picked));
      }
    }
    return set;
  }

  // option is the label of one option, with its radio button or checkbox.
  function option(o: { id: string; label?: string; description?: string }, type: 'radio' | 'checkbox', name: string, id: string, picked: unknown[]): HTMLElement {
    const lab = el('label', 'lra-opt');
    const box = el('input');
    box.type = type;
    box.name = name;
    box.value = o.id;
    box.id = id;
    box.checked = picked.indexOf(o.id) >= 0;
    const words = el('span', 'lra-otext');
    words.append(el('span', 'lra-olabel', optionWords(o)));
    if (o.description) words.append(el('span', 'lra-odesc', o.description));
    lab.htmlFor = id;
    lab.append(box, words);
    return lab;
  }

  // formField draws one field of a form question, by its type, with its
  // default, or the question's, filled in.
  function formField(f: LooprailFormField, value: unknown, holder: HTMLElement): Field {
    const id = 'lra-in-' + ++seq;
    const wrap = el('div', 'lrq-field');
    const lab = el('label', 'lrq-flabel');
    const values = f.enum || [];
    let input: Field['input'];
    let grid: looprail.grid.Grid | undefined;
    wrap.dataset.field = f.name;
    lab.append(el('span', 'lrq-name', f.title || f.name));
    if (f.title) lab.append(' ', el('code', 'lrq-type', f.name));
    if (f.required) lab.append(' ', el('span', 'lrq-req', 'required'));
    wrap.append(lab);
    if (f.description) wrap.append(el('p', 'lrq-desc', f.description));
    if (f.type === 'array') {
      lab.id = id + '-l';
      grid = looprail.grid.make(looprail.grid.specOf(f), value, lab.id);
      input = grid.root;
    } else if (values.length || f.type === 'boolean') {
      const select = el('select', 'lrq-input');
      const none = el('option', '', 'Choose a value');
      none.value = '';
      select.append(none);
      const pairs: [string, string][] =
        f.type === 'boolean'
          ? [
              ['true', 'Yes'],
              ['false', 'No'],
            ]
          : values.map((v) => [v, v]);
      for (const [v, words] of pairs) {
        const o = el('option', '', words);
        o.value = v;
        select.append(o);
      }
      select.value = given(value) ? String(value) : '';
      input = select;
    } else {
      const line = el('input', 'lrq-input');
      line.type = 'text';
      if (f.type === 'integer') line.inputMode = 'numeric';
      if (f.type === 'number') line.inputMode = 'decimal';
      line.value = given(value) ? String(value) : '';
      input = line;
    }
    if (isLine(input)) {
      input.id = id;
      lab.htmlFor = id;
      input.name = f.name;
    }
    if (f.required) input.setAttribute('aria-required', 'true');
    const err = el('p', 'lrq-ferr');
    err.id = id + '-e';
    input.setAttribute('aria-describedby', err.id);
    wrap.append(input, err);
    holder.append(wrap);
    return { f: f, input: input, grid: grid, err: err };
  }

  function checked(root: ParentNode): string[] {
    return Array.from(root.querySelectorAll<HTMLInputElement>('input:checked')).map((b) => b.value);
  }

  // valueOf reads a form field: its grid's list, true or false, or the
  // text typed, which the server reads by the field's type; undefined when
  // it is left empty.
  function valueOf(x: Field): FormValue | undefined {
    const f = x.f;
    const input = x.input;
    if (x.grid) return x.grid.result().value;
    if (!isLine(input)) return undefined;
    if (f.type === 'boolean') return input.value === 'true' ? true : input.value === 'false' ? false : undefined;
    const v = input.value;
    if (f.type !== 'string' && !v.trim()) return undefined;
    return v === '' ? undefined : v;
  }

  // entered is what the control holds now, to draw it again as it was.
  function entered(c: Asked): Entered | null {
    const k = kindOf(c.r);
    const body = c.view?.body;
    if (!body) return null;
    if (k === 'choice') {
      const p = body.querySelector<HTMLInputElement>('.lra-choices input:checked');
      return p ? p.value : null;
    }
    if (k === 'multi_choice') return checked(body.querySelector('.lra-choices') || body);
    if (k === 'form') {
      const o: Record<string, string | looprail.grid.State> = {};
      for (const x of c.fields || []) {
        if (x.grid) o[x.f.name] = x.grid.state();
        else if (isLine(x.input)) o[x.f.name] = x.input.value;
      }
      return o;
    }
    if (k === 'text') {
      const ta = body.querySelector<HTMLTextAreaElement>('textarea.lra-text');
      return ta ? ta.value : null;
    }
    return null;
  }

  // restore puts back in the control what was entered, where it still fits.
  function restore(c: Asked, v: Entered | null | undefined): void {
    const k = kindOf(c.r);
    const body = c.view?.body;
    if (v === null || v === undefined || !body) return;
    if (k === 'choice' || k === 'multi_choice') {
      const want: unknown[] = Array.isArray(v) ? v : [v];
      body.querySelectorAll<HTMLInputElement>('.lra-choices input').forEach((b) => {
        b.checked = want.indexOf(b.value) >= 0;
      });
    } else if (k === 'form' && typeof v === 'object' && !Array.isArray(v)) {
      for (const x of c.fields || []) {
        const w = v[x.f.name];
        if (w === undefined) continue;
        if (x.grid) {
          if (typeof w === 'object') x.grid.restore(w);
        } else if (isLine(x.input) && typeof w === 'string') x.input.value = w;
      }
    } else if (k === 'text') {
      const ta = body.querySelector<HTMLTextAreaElement>('textarea.lra-text');
      if (ta) ta.value = String(v);
    }
  }

  // fill draws the parts of c, whose request is c.r, in c.view.
  export function fill(c: Asked): void {
    const r = c.r;
    const k = kindOf(r);
    const def = r.default;
    const acts = el('div', 'lrq-acts lrc-acts');
    const v = c.view || (c.view = { head: el('div', 'lrc-vhead'), body: el('div', 'lrc-vbody lra-vbody'), foot: el('div', 'lrc-vfoot') });
    for (const p of [v.head, v.body, v.foot]) {
      p.replaceChildren();
      p.dataset.lrqId = r.id;
    }
    c.fields = null;
    c.yes = c.no = null;
    const sub = agents(r) ? 'Its agent asks, and the run waits for your answer.' : 'The step asks, and the run waits for your answer.';
    v.head.append(looprail.requests.head(r, [el('code', '', nameOf(r)), ' asks'], [sub]));
    v.body.append(prompt(r));
    if ((r.attachments || []).length) v.body.append(files(r));
    const p = proposal(r);
    if (p) v.body.append(p);
    const answer = el('div', 'lra-answer');
    if (k === 'confirm') {
      c.yes = button('Yes', def === true ? 'primary' : '', 'confirm', true);
      c.no = button('No', def === false ? 'primary' : '', 'confirm', false);
      acts.append(c.yes, c.no);
    } else if (k === 'choice') {
      answer.append(choiceList(r, 'radio', picks(r)));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'multi_choice') {
      answer.append(choiceList(r, 'checkbox', picks(r)));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'form') {
      const values = (def && typeof def === 'object' ? def : {}) as Record<string, unknown>;
      c.fields = (r.form || []).map((f) => formField(f, given(values[f.name]) ? values[f.name] : f.default, answer));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else {
      const id = 'lra-box-' + ++seq;
      const lab = el('label', 'lrq-label', 'Your answer');
      const ta = el('textarea', 'lrq-box lra-text');
      ta.id = id;
      ta.rows = 3;
      lab.htmlFor = id;
      if (typeof def === 'string') ta.value = def;
      answer.append(lab, ta);
      acts.append(button('Send the answer', 'primary', 'submit'));
    }
    if (answer.children.length) v.body.append(answer);
    if (agents(r)) {
      v.body.append(uploads(c));
      acts.append(button('Let the agent decide', '', 'decline'));
    }
    c.msg = el('p', 'lrq-msg');
    c.msg.setAttribute('role', 'alert');
    v.foot.append(c.msg, acts);
    const k2 = keptOf(r.id);
    const msg = k2.msg;
    restore(c, k2.entered);
    showErrors(c, r.errors || k2.errors || [], false);
    if (msg) say(c, msg);
  }

  // uploads is Add files and the names of the files the answer gives.
  function uploads(c: Asked): HTMLElement {
    const box = el('div', 'lra-uploads');
    const id = 'lra-up-' + ++seq;
    const lab = el('label', 'btn lra-add', 'Add files');
    const input = el('input', 'lra-upin');
    input.type = 'file';
    input.multiple = true;
    input.id = id;
    input.dataset.answer = '';
    lab.htmlFor = id;
    box.append(input, lab, el('ul', 'lra-sent'));
    paintUploads(c, box);
    return box;
  }

  function paintUploads(c: Asked, box?: HTMLElement): void {
    const list = (box || c.view?.body)?.querySelector('.lra-sent');
    const names = c.uploads || c.r.uploads || [];
    if (!list) return;
    list.replaceChildren(...names.map((n) => el('li', '', n)));
    list.setAttribute('aria-label', names.length ? 'Files sent with the answer' : '');
    (list as HTMLElement).hidden = !names.length;
  }

  // say shows words in the foot's message, and keeps them for the request.
  function say(c: Asked, words: string): void {
    if (c.msg) c.msg.textContent = words;
    keptOf(c.r.id).msg = words;
  }

  // showErrors puts each error under its form field, and what names no
  // field in the foot's message, and keeps them for the request. With focus
  // it moves to the first field in error.
  function showErrors(c: Asked, errs: LooprailFieldError[] | null | undefined, focus: boolean): void {
    const general: string[] = [];
    const byName = new Map<string, Field>();
    const placed = new Map<string, looprail.grid.Problem[]>();
    let first: Field | null = null;
    for (const x of c.fields || []) {
      x.err.textContent = '';
      x.input.removeAttribute('aria-invalid');
      byName.set(x.f.name, x);
    }
    for (const e of errs || []) {
      const x = e && byName.get(e.field);
      if (x) {
        x.err.textContent = x.err.textContent ? x.err.textContent + ' ' + e.msg : e.msg;
        x.input.setAttribute('aria-invalid', 'true');
        if (!first) first = x;
        const at = x.grid ? looprail.grid.placed(e.msg) : null;
        // The grid finds the column by its key, as it holds the columns the
        // person added.
        if (at) placed.set(x.f.name, (placed.get(x.f.name) || []).concat({ row: at.item, col: -1, key: at.prop, msg: at.msg }));
      } else if (e) general.push(e.msg);
    }
    // A grid flags the items the server named in place.
    for (const x of c.fields || []) if (x.grid) x.grid.mark(placed.get(x.f.name) || []);
    keptOf(c.r.id).errors = errs && errs.length ? errs : null;
    say(c, general.join('\n'));
    if (focus && first) (first.grid ? first.grid.first() : first.input)?.focus();
  }

  // post sends an answer, what as the toast says it, through
  // looprail.requests.send. A refusal's reason, under its field or in the
  // foot, stays for the request.
  function post(c: Asked, body: Answer, what: string): void {
    req.send(c, body, what, {
      start: () => say(c, ''),
      done: () => delete kept[c.r.id],
      refused: (b, words) => {
        if (Array.isArray(b.errors) && b.errors.length) showErrors(c, b.errors, c.shows());
        else say(c, words);
      },
      first: () => first(c),
    });
  }

  // submit sends the answer the control holds, in the kind's shape. A form
  // missing a required field, or a choice with none picked and no default,
  // sends nothing and says why.
  export function submit(c: Asked): void {
    const r = c.r;
    const k = kindOf(r);
    const body = c.view?.body;
    if (!body) return;
    if (k === 'choice') {
      const picked = body.querySelector<HTMLInputElement>('.lra-choices input:checked');
      if (!picked && !given(r.default)) {
        say(c, 'Pick an option first.');
        return;
      }
      post(c, { values: picked ? picked.value : '' }, 'your answer');
    } else if (k === 'multi_choice') {
      post(c, { values: checked(body.querySelector('.lra-choices') || body) }, 'your answer');
    } else if (k === 'form') {
      const values: Record<string, FormValue> = {};
      const errs: LooprailFieldError[] = [];
      for (const x of c.fields || []) {
        // A grid with a problem flagged sends nothing until it is fixed.
        const n = x.grid ? x.grid.result().problems.length : 0;
        const v = valueOf(x);
        if (n) errs.push({ field: x.f.name, msg: n === 1 ? 'has a problem to fix, listed under it' : 'has ' + n + ' problems to fix, listed under it' });
        else if (v !== undefined) values[x.f.name] = v;
        else if (x.f.required) errs.push({ field: x.f.name, msg: 'is required' });
      }
      if (errs.length) {
        showErrors(c, errs, true);
        return;
      }
      showErrors(c, [], false);
      post(c, { values: values }, 'your answer');
    } else if (k === 'text') {
      const ta = body.querySelector<HTMLTextAreaElement>('textarea.lra-text');
      const text = ta ? ta.value : '';
      if (!text.trim() && !given(r.default)) {
        say(c, agents(r) ? 'Write an answer first, or let the agent decide.' : 'Write an answer first.');
        return;
      }
      post(c, { values: text }, 'your answer');
    }
  }

  // first is the first control of the answer in the body, or for a
  // yes-or-no question the button its default names; null leaves focus to
  // the shell, which puts it on the close button.
  export function first(c: Asked): HTMLElement | null {
    if (!c.view || c.busy) return null;
    if (kindOf(c.r) === 'confirm') return (c.r.default === true ? c.yes : c.r.default === false ? c.no : null) || null;
    return c.view.body.querySelector<HTMLElement>('.lra-answer :is(input, select, textarea):not([disabled])');
  }

  // key sends the answer on Ctrl or Cmd with Enter in the body, and on a
  // plain Enter in a line of text of the answer, such as a form's field.
  export function key(c: Asked, e: KeyboardEvent): boolean {
    if (e.key !== 'Enter' || e.isComposing || kindOf(c.r) === 'confirm') return false;
    if (!(e.target instanceof Element) || !c.view || !c.view.body.contains(e.target)) return false;
    // Enter in a grid's cell moves down, which live-grid.js does.
    const line = e.target instanceof HTMLInputElement && e.target.type === 'text' && !!e.target.closest('.lra-answer') && !e.target.closest('.lrg');
    if (!(e.ctrlKey || e.metaKey) && !(line && !e.altKey && !e.shiftKey)) return false;
    e.preventDefault();
    if (!c.busy) submit(c);
    return true;
  }

  // sendFiles uploads each file picked, one after another, and lists what
  // the answer gives once each is stored.
  function sendFiles(c: Asked, input: HTMLInputElement): void {
    const picked = Array.from(input.files || []);
    input.value = '';
    if (!picked.length || c.busy) return;
    req.setBusy(c, true);
    say(c, 'Sending ' + picked.length + (picked.length === 1 ? ' file…' : ' files…'));
    const errors: string[] = [];
    void picked
      .reduce(
        (done: Promise<void>, f) =>
          done.then(() =>
            live.upload(c.r.id, f).then((res) => {
              const b = res.body || {};
              if (res.status >= 200 && res.status < 300) c.uploads = Array.isArray(b.files) ? b.files : (c.uploads || c.r.uploads || []).concat(f.name);
              else errors.push(b.error || f.name + ' was refused (' + res.status + ').');
            }),
          ),
        Promise.resolve(),
      )
      .then(() => {
        if (!c.alive()) return;
        req.setBusy(c, false);
        paintUploads(c);
        say(c, errors.join('\n'));
      });
  }

  // shape says what the parts draw, so taking the request again with the
  // same shape keeps the controls as they are.
  function shape(r: LooprailRequestView): string {
    return JSON.stringify([r.prompt, r.ask, r.step, r.item, r.question_kind, r.options, r.form, r.default, r.attachments]);
  }

  export function update(c: Asked, r: LooprailRequestView): void {
    const before = c.r;
    c.r = r;
    if (shape(before) !== shape(r)) {
      keptOf(r.id).entered = entered(c);
      fill(c);
      if (c.busy && c.shows() && c.modal) c.modal.busy(true);
      return;
    }
    if (c.view && JSON.stringify(before.proposal || null) !== JSON.stringify(r.proposal || null)) {
      const body = c.view.body;
      const old = body.querySelector('.lra-proposal');
      const p = proposal(r);
      if (old && p) old.replaceWith(p);
      else if (old) old.remove();
      else if (p) (body.querySelector('.lra-files') || body.querySelector('.lra-prompt'))?.after(p);
      if (c.busy && c.shows() && c.modal) c.modal.busy(true);
    }
    if (r.uploads) c.uploads = r.uploads;
    paintUploads(c);
    if (r.errors) showErrors(c, r.errors, false);
  }

  // use takes find, which gives the request c by its id.
  export function use(find: (id: string) => Asked | null | undefined): void {
    finder = find;
  }

  function reqOf(t: Element): Asked | null {
    const holder = t.closest<HTMLElement>('[data-lrq-id]');
    const c = holder ? finder(holder.dataset.lrqId ?? '') : null;
    return c && c.view && is(c.r) ? c : null;
  }

  function clicked(e: MouseEvent): void {
    const t = e.target instanceof Element ? e.target : null;
    const b = t ? t.closest<HTMLButtonElement>('[data-lra]') : null;
    const c = b ? reqOf(b) : null;
    if (!b || !c || b.disabled) return;
    e.preventDefault();
    const how = b.dataset.lra;
    if (how === 'confirm') post(c, { values: b.dataset.value === 'true' }, b.textContent || '');
    else if (how === 'decline') post(c, { action: 'decline' }, 'Let the agent decide');
    else if (how === 'proposal') post(c, proposalBody(c.r), "the operator's answer");
    else if (how === 'submit') submit(c);
  }

  // What is picked or typed stays for the request, and a file picked is
  // sent.
  function edited(e: Event): void {
    const t = e.target instanceof Element ? e.target : null;
    const c = t ? reqOf(t) : null;
    if (!c) return;
    if (t instanceof HTMLInputElement && t.type === 'file') {
      if (e.type === 'change' && t.classList.contains('lra-upin')) sendFiles(c, t);
      return;
    }
    keptOf(c.r.id).entered = entered(c);
  }

  document.addEventListener('click', clicked);
  document.addEventListener('input', edited);
  document.addEventListener('change', edited);
}
