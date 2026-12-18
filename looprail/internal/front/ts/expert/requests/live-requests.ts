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
// shell looprail.modal loads after it. The modal mounts in its head,
// body and foot the parts drawn for the request it shows, c.view, which
// live as long as the request: live-confirm.js draws the review of a new
// run (confirm) and the inputs a run asks for (inputs), live-ask.js a
// question a step's agent asks, and this script the rest: a step's question
// (the ask, a text box, a button per choice or Send the answer, focus on
// the box, Ctrl or Cmd with Enter sends), the operator queue at the end of
// a run (Finish the turns, with focus, or Close the run), a command the
// operator asks a person to run (the command in full, a box that holds it
// to edit, Run it, Run edited, which sends the box, and Decline), a checkpoint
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
// goes through looprail.requests.send, of live-answer.js, which shares the
// helpers, the close button and the posting with the other request
// scripts, and clicks bind by delegation on document. It is the rest of
// looprail.requests, which live-ask.js and live-failure.js call at ready
// time or later:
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
// live-confirm.js and live-ask.js get from it, for each request c, an
// Asked:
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
// key(c, e), which hears a key pressed in the modal first: a Drawer. One may
// also give opened(c), which hears that the modal shows c's parts again.
namespace looprail.requests {
  // Part is a node or words, as head takes them.
  export type Part = Node | string;

  // View is the parts a drawer draws for a request.
  export interface View {
    head: HTMLElement;
    body: HTMLElement;
    foot: HTMLElement;
  }

  // Drawer is what draws the parts of a request: live-confirm.js,
  // live-ask.js or this script.
  export interface Drawer {
    fill(c: Asked): void;
    update(c: Asked, r: LooprailRequestView): void;
    first(c: Asked): HTMLElement | null;
    key(c: Asked, e: KeyboardEvent): boolean;
    opened?(c: Asked): void;
  }

  // Asked is the request c the three scripts share: what this script gives
  // every drawer, as the header says, and what each drawer keeps on it.
  export interface Asked extends Answering {
    view?: View;
    busy: boolean;
    row: HTMLButtonElement;
    drawer: Drawer;
    busyChanged(): void;
    close(): void;
    // msg is the foot's message, of this script's parts or live-ask.js's.
    msg?: HTMLElement | null;
    // What this script keeps: what its parts show, the text box and the
    // button that leads.
    sig?: string;
    box?: HTMLTextAreaElement | null;
    lead?: HTMLButtonElement | null;
    // secret is the password field of a harness's terminal sign-in, whose
    // value is never kept but in the field, which sending clears.
    secret?: HTMLInputElement | null;
    // What live-ask.js keeps: a form's fields, Yes and No, and the names
    // of the files the answer gives.
    fields?: looprail.ask.Field[] | null;
    yes?: HTMLButtonElement | null;
    no?: HTMLButtonElement | null;
    uploads?: string[];
    // What live-confirm.js keeps: what its parts hold.
    cf?: looprail.confirm.Form;
  }

  // Answer is what this script posts: a continue for a checkpoint or a
  // mismatch, the text of a question with no choices, or a choice with a
  // note.
  type Answer = { continue: boolean } | { text: string } | { action: string; text?: string } | { authorize: { action: string; url?: string; method?: string; text?: string } };

  const live = looprail.live;
  // reqs holds each open request that is no failure, by id; rows the
  // failure bar's rows. auto is every request queued once to open by
  // itself, waiting those still in the queue, and shut those the person
  // closed without an answer. drafts holds the text of a step question's
  // box, and kept the error it showed, by request id.
  const reqs = new Map<string, Asked>();
  const rows = new Map<string, HTMLButtonElement>();
  const auto = new Set<string>();
  const waiting = new Set<string>();
  const shut = new Set<string>();
  const drafts: Record<string, string> = {};
  const kept: Record<string, string> = {};
  let seq = 0;
  let box: HTMLElement | null = null;
  let bar: HTMLElement | null = null;
  let lead: HTMLElement | null = null;
  let rowList: HTMLElement | null = null;
  let heading: HTMLElement | null = null;
  let list: HTMLElement | null = null;
  // modal is the request modal, and openId the request it shows.
  let modal: LooprailModalPart | null = null;
  let openId: string | null = null;
  const TITLED = /^\(\d+\) failed · /;
  const WHERE = 'Answer it where the run was started: this page only follows the run.';

  const button = buttons('lrq', 'btn');

  // A failure is a question that carries its failure, as the TUI has it;
  // its choices and the wording of ask never decide it. A question about no
  // step, such as the operator's once the run ended with turns queued, is
  // none.
  function isFailure(r: LooprailRequestView): boolean {
    return r.kind === 'question' && !r.about && !!r.failure;
  }
  function isOperatorQueue(r: LooprailRequestView): boolean {
    return r.kind === 'question' && r.about === 'operator_queue';
  }
  function isOperatorCommand(r: LooprailRequestView): boolean {
    return r.kind === 'question' && r.about === 'operator_command';
  }
  // The offer to update the files is live-migrate.js's to draw.
  function isMigrate(r: LooprailRequestView): boolean {
    return r.kind === 'migrate';
  }
  function answerable(r: LooprailRequestView): boolean {
    return !r.elsewhere;
  }
  function queueKey(id: string): string {
    return 'request:' + id;
  }
  // choicesOf are a question's usable choices.
  function choicesOf(r: LooprailRequestView): string[] {
    return (Array.isArray(r.choices) ? r.choices : []).filter((c) => typeof c === 'string' && c !== '');
  }
  function capital(s: string): string {
    return s.charAt(0).toUpperCase() + s.slice(1);
  }
  function firstLine(s: unknown): string {
    return (
      (typeof s === 'string' ? s : '')
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean)[0] || ''
    );
  }

  // drawerOf is what draws the parts of r: live-confirm.js, live-ask.js, or
  // this script.
  function drawerOf(r: LooprailRequestView): Drawer {
    if (r.kind === 'confirm' || r.kind === 'inputs') return looprail.confirm;
    if (looprail.ask.is(r)) return looprail.ask;
    return own;
  }

  // The failure bar.

  // drawRow fills a failure's row, again only when what it shows changed.
  function drawRow(row: HTMLButtonElement, r: LooprailRequestView): void {
    const f = looprail.failure;
    const s = looprail.opStatus;
    const w = s.working(r);
    const sent = f.sending(r.id);
    const state = s.state(r);
    const error = r.failure && typeof r.failure.error === 'string' && r.failure.error ? r.failure.error : r.ask || '';
    const key = [
      r.id,
      nameOf(r),
      error,
      state,
      sent,
      r.elsewhere,
      w && w.t.started ? looprail.op.doing(w.t) : '',
      JSON.stringify((r.failure && r.failure.operator && r.failure.operator.recommended) || null),
    ].join('|');
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.classList.toggle('is-sending', sent);
    const x = el('span', 'lrq-rowx', '✕');
    const t = el('span', 'lrq-rowt');
    x.setAttribute('aria-hidden', 'true');
    t.append(el('code', 'lrq-rowstep', nameOf(r)), ' failed');
    const parts: HTMLElement[] = [x, t, el('span', 'lrq-rowerr', error || 'The step left no error.')];
    const c = s.chip(r, f.label);
    if (c) parts.push(c);
    parts.push(el('span', 'lrq-rowopen', sent ? 'Sending…' : r.elsewhere ? 'Show' : 'Open'));
    row.replaceChildren(...parts);
    row.setAttribute('aria-label', 'Step ' + nameOf(r) + ' failed: ' + error + (r.elsewhere ? '. Show it.' : '. Open it to answer.'));
  }

  function paintBar(fs: LooprailRequestView[], bar: HTMLElement, lead: HTMLElement, rowList: HTMLElement): void {
    const ids = new Set<string>();
    const order: HTMLButtonElement[] = [];
    for (const r of fs) {
      ids.add(r.id);
      let row = rows.get(r.id);
      if (!row) {
        row = el('button', 'lrq-row');
        row.type = 'button';
        row.dataset.lrqOpen = r.id;
        row.dataset.kind = 'failure';
        rows.set(r.id, row);
      }
      drawRow(row, r);
      order.push(row);
    }
    rows.forEach((row, id) => {
      if (!ids.has(id)) {
        row.remove();
        rows.delete(id);
      }
    });
    if (order.length !== rowList.children.length || order.some((e, i) => rowList.children[i] !== e)) rowList.replaceChildren(...order);
    const elsewhere = fs.length > 0 && fs.every((r) => r.elsewhere);
    lead.textContent = elsewhere
      ? fs.length === 1
        ? 'A step failed: it is answered where the run was started'
        : fs.length + ' steps failed: they are answered where the run was started'
      : fs.length === 1
        ? 'A step failed and the run waits for you'
        : fs.length + ' steps failed and the run waits for you';
    bar.hidden = !fs.length;
  }

  // title starts the tab's title with how many failures are open.
  function title(): void {
    const n = box ? rows.size : 0;
    const plain = document.title.replace(TITLED, '');
    const want = n ? '(' + n + ') failed · ' + plain : plain;
    if (document.title !== want) document.title = want;
  }

  // The rows of the other requests.

  // asking says who or what asks in r, as nodes, and one line of the ask.
  function asking(r: LooprailRequestView): { who: Part[]; ask: string | undefined } {
    const ro = !answerable(r);
    if (isOperatorQueue(r)) return { who: ['The operator asks'], ask: r.ask };
    if (isOperatorCommand(r)) return { who: ['The operator asks you to run'], ask: r.command ? r.command.run : r.ask };
    if (r.kind === 'question') return { who: [el('code', 'lrq-rowstep', nameOf(r)), ' asks'], ask: r.prompt || r.ask };
    if (r.kind === 'confirm') return { who: [ro ? 'The run waits to be started' : 'The run waits for you to start it'], ask: r.confirm?.file };
    if (r.kind === 'inputs') return { who: ['The run needs its inputs'], ask: (r.fields || []).map((f) => f.name).join(', ') };
    if (r.kind === 'checkpoint') return { who: ['A checkpoint to continue from'], ask: r.dir };
    if (r.kind === 'proceed') return { who: ['The checkpoint does not match the looprail'], ask: r.why };
    if (r.kind === 'authorize' && harnessForm(r.authorize)) {
      const h = signInHarness(r.authorize).harness;
      const word = h && h.command && h.command.length ? h.command[0] : '';
      return { who: ['The run waits for a sign-in'], ask: h ? h.name + (word && word !== h.name ? ' (' + word + ')' : '') : '' };
    }
    if (r.kind === 'authorize') {
      const s = signIn(r.authorize).server;
      return { who: ['The run waits for a sign-in'], ask: s ? s.name + ' (' + s.url + ')' : '' };
    }
    return { who: ['The run asks'], ask: '' };
  }

  // drawReq fills the row of c, again only when what it shows changed.
  function drawReq(c: Asked): void {
    const r = c.r;
    const row = c.row;
    const ro = !answerable(r);
    const w = asking(r);
    const line = firstLine(w.ask);
    const key = JSON.stringify([r.id, r.kind, r.about || '', nameOf(r), line, c.busy, ro, w.who.map((n) => (typeof n === 'string' ? n : n.textContent))]);
    if (row.dataset.sig === key) return;
    row.dataset.sig = key;
    row.dataset.kind = isOperatorQueue(r) || isOperatorCommand(r) ? 'operator' : r.kind;
    if (r.source) row.dataset.source = r.source;
    else delete row.dataset.source;
    row.classList.toggle('is-sending', c.busy);
    const q = el('span', 'lrq-rowq', '?');
    const t = el('span', 'lrq-rowt');
    q.setAttribute('aria-hidden', 'true');
    t.append(...w.who);
    row.replaceChildren(q, t, el('span', 'lrq-rowask', line), el('span', 'lrq-rowopen', c.busy ? 'Sending…' : ro ? 'Show' : 'Open'));
    row.setAttribute('aria-label', t.textContent + (line ? ': ' + line : '') + (ro ? '. Show it.' : '. Open it to answer.'));
  }

  // The request modal.

  // head draws the head of the modal for r.
  export function head(r: LooprailRequestView, title: Part[], sub: Part[]): HTMLElement {
    const row = el('div', 'lrc-titlerow');
    const tt = el('div', 'lrc-tt');
    const h = el('h2');
    const p = el('p', 'lrc-sub');
    const ro = !answerable(r);
    h.id = 'lrc-title';
    p.id = 'lrc-sub';
    h.append(...title);
    p.append(...sub);
    tt.append(h, p);
    row.append(tt, later('lrq', ro));
    return row;
  }

  function textBox(label: string, holder: HTMLElement): HTMLTextAreaElement {
    const id = 'lrq-box-' + ++seq;
    const lab = el('label', 'lrq-label', label);
    const ta = el('textarea', 'lrq-box');
    ta.id = id;
    ta.rows = 3;
    lab.htmlFor = id;
    holder.append(lab, ta);
    return ta;
  }

  // secretField is a password field under label, in holder: what a
  // harness's terminal sign-in asks for. Busy disables it as it does the
  // buttons.
  function secretField(label: string, holder: HTMLElement): HTMLInputElement {
    const id = 'lrq-secret-' + ++seq;
    const lab = el('label', 'lrq-label', label);
    const f = el('input', 'lrq-input lrq-secret');
    f.type = 'password';
    f.autocomplete = 'off';
    f.spellcheck = false;
    f.id = id;
    f.dataset.answer = '';
    lab.htmlFor = id;
    holder.append(lab, f);
    return f;
  }

  // harnessForm says form signs in to agent harnesses, not MCP servers.
  function harnessForm(form: LooprailAuthorize | undefined): boolean {
    return !!form && !!form.harnesses && form.harnesses.length > 0;
  }

  // sigOf is what the parts of a request this script draws show.
  function sigOf(r: LooprailRequestView): string {
    return JSON.stringify([r.kind, r.about, r.command, nameOf(r), r.ask, r.prompt, r.choices, r.dir, r.saved, r.finished, r.why, r.authorize, !!r.elsewhere]);
  }

  // signInParts draws the sign-in form (LRP-0046) in body and acts: one
  // server at a time, in three steps, open the sign-in, sign in and come
  // back, the last with the box for the address the browser ended on. A
  // failed server says why in its place and offers to try again, with a new
  // link; one that waits says for what. It returns the modal's title and
  // subtitle, which says which server of how many this is.
  function signInParts(c: Asked, form: LooprailAuthorize, body: HTMLElement, acts: HTMLElement): { title: Part[]; sub: Part[] } {
    const pick = signIn(form);
    const s = pick.server;
    if (!s) return { title: ['Signing in'], sub: ['Every server is signed in.'] };
    const at = 'Server ' + (pick.index + 1) + ' of ' + pick.total;
    const sub: Part[] = form.file ? [at + ' for ', el('code', '', form.file), '. '] : [at + '. '];
    sub.push(form.step ? 'Step ' + form.step + ' goes on once you have signed in to each.' : 'Nothing runs until you have signed in to each.');
    const about = el('dl', 'lrq-signin-about');
    const fact = (k: string, v: string) => about.append(el('dt', '', k), el('dd', '', v));
    fact('Address', s.url);
    if (s.issuer) fact('Authorization server', s.issuer);
    fact('Scopes', s.scopes && s.scopes.length ? s.scopes.join(', ') : 'those the server asks for');
    body.append(about);
    if (s.state === 'failed') {
      body.append(el('p', 'lrq-signin-error', 'The sign-in failed: ' + (s.error || 'no reason was given') + '.'));
      c.lead = button('Try again', 'primary', 'authorize', 'retry');
      acts.append(c.lead);
    } else if (s.state === 'waiting') {
      body.append(el('p', 'lrq-text', 'Waiting: ' + (s.error || 'another sign-in goes first') + '.'));
    } else if (s.state === 'open' && s.link) {
      const steps = el('ol', 'lrq-signin-steps');
      const open = el('a', 'btn primary lrq-signin-open', 'Open the sign-in');
      open.href = s.link;
      open.target = '_blank';
      open.rel = 'noopener noreferrer';
      const one = el('li');
      one.append(el('strong', '', 'Open the sign-in'), el('p', 'lrq-text', 'It opens in a new tab.'), open);
      const two = el('li');
      two.append(el('strong', '', 'Sign in'), el('p', 'lrq-text', 'Sign in there, and allow what looprail asks for.'));
      const three = el('li');
      three.append(
        el('strong', '', 'Come back'),
        el('p', 'lrq-text', 'On this machine the run takes the sign-in by itself. Elsewhere, paste the address the browser ended on, which starts with ' + form.redirect + '.'),
      );
      steps.append(one, two, three);
      body.append(steps);
      c.box = textBox('The address the browser ended on', three);
      c.box.value = drafts[c.r.id] || '';
      c.lead = button('Send the address', 'primary', 'authorize', 'paste');
      acts.append(c.lead, button('New link', '', 'authorize', 'retry'));
    } else {
      body.append(el('p', 'lrq-text', 'Its sign-in comes next.'));
    }
    acts.append(button(form.step ? 'Cancel the sign-in' : 'Cancel the run', '', 'authorize', 'cancel'));
    return { title: ['Sign in to ', el('code', '', s.name)], sub };
  }

  // harnessParts draws a form of harnesses in body and acts: one harness
  // at a time, with its command, agents and method. While a method is to
  // be picked, a button for each; while its sign-in runs, the link to open
  // once it gave one, the last lines its terminal printed, a box for the
  // address the browser ended on when the link comes back to this machine,
  // and a password field for what a terminal sign-in asks, which sending
  // clears. A failed harness says why and offers to try again, one that
  // waits says for what; skip leaves out a harness whose agents have
  // another llm row. It returns the modal's title and subtitle, which says
  // which harness of how many this is.
  function harnessParts(c: Asked, form: LooprailAuthorize, body: HTMLElement, acts: HTMLElement): { title: Part[]; sub: Part[] } {
    const pick = signInHarness(form);
    const h = pick.harness;
    if (!h) return { title: ['Signing in'], sub: ['Every harness is signed in or skipped.'] };
    const at = 'Harness ' + (pick.index + 1) + ' of ' + pick.total;
    const sub: Part[] = form.file ? [at + ' for ', el('code', '', form.file), '. '] : [at + '. '];
    sub.push(form.step ? 'Step ' + form.step + ' goes on once you have signed in to each.' : 'Nothing runs until you have signed in to each.');
    const about = el('dl', 'lrq-signin-about');
    const fact = (k: string, v: string) => about.append(el('dt', '', k), el('dd', '', v));
    const methods = h.methods || [];
    const method = methods.find((m) => m.id === h.method);
    fact('Command', (h.command || []).join(' '));
    if (h.agents && h.agents.length) fact('Agents', h.agents.join(', '));
    if (method) fact('Method', method.name);
    body.append(about);
    const can = harnessActions(h);
    if (h.state === 'failed') body.append(el('p', 'lrq-signin-error', 'The sign-in failed: ' + (h.error || 'no reason was given') + '.'));
    else if (h.state === 'waiting') body.append(el('p', 'lrq-text', 'Waiting: ' + (h.error || 'another sign-in goes first') + '.'));
    else if (h.state === 'pending') body.append(el('p', 'lrq-text', 'Looprail is finding how it signs in.'));
    if (can.includes('method')) {
      body.append(el('p', 'lrq-text', h.state === 'failed' ? 'Try again, or pick another way to sign in.' : 'Pick how to sign in.'));
      const list = el('div', 'lrq-signin-methods');
      methods.forEach((m, i) => {
        const b = button(m.name, i === 0 && h.state === 'choose' ? 'primary' : '', 'authorize', 'method');
        b.dataset.method = m.id;
        b.dataset.answer = '';
        if (m.description) b.title = m.description;
        if (i === 0 && h.state === 'choose') c.lead = b;
        list.append(b);
      });
      body.append(list);
    }
    if (h.state === 'open') {
      if (h.link) {
        const open = el('a', 'btn primary lrq-signin-open', 'Open the sign-in');
        open.href = h.link;
        open.target = '_blank';
        open.rel = 'noopener noreferrer';
        body.append(el('p', 'lrq-text', 'Open the sign-in, in a new tab, and sign in there.'), open);
      }
      if (h.terminal && h.terminal.length) body.append(el('pre', 'lrq-signin-term', h.terminal.join('\n')));
      if (!h.link && !(h.terminal && h.terminal.length)) body.append(el('p', 'lrq-text', 'The harness starts its sign-in.'));
      if (can.includes('paste')) {
        const holder = el('div', 'lrq-signin-paste');
        holder.append(el('p', 'lrq-text', 'On this machine the harness takes the sign-in by itself. Elsewhere, paste the address the browser ended on, which starts with ' + h.redirect + '.'));
        body.append(holder);
        c.box = textBox('The address the browser ended on', holder);
        c.box.value = drafts[c.r.id] || '';
        c.lead = button('Send the address', 'primary', 'authorize', 'paste');
        acts.append(c.lead);
      }
      if (can.includes('input')) {
        c.secret = secretField('What the sign-in asks for', body);
        const send = button('Send', c.lead ? '' : 'primary', 'authorize', 'input');
        if (!c.lead) c.lead = send;
        acts.append(send);
      }
    }
    if (h.hint) body.append(el('p', 'lrq-text lrq-signin-hint', 'Outside looprail: ' + h.hint));
    if (can.includes('skip')) acts.append(button('Skip it', '', 'authorize', 'skip'));
    const again = button(h.state === 'failed' ? 'Try again' : 'Start again', h.state === 'failed' ? 'primary' : '', 'authorize', 'retry');
    if (h.state === 'failed' && !c.lead) c.lead = again;
    acts.append(again, button(form.step ? 'Cancel the sign-in' : 'Cancel the run', '', 'authorize', 'cancel'));
    return { title: ['Sign in to ', el('code', '', h.name)], sub };
  }

  // fill draws the parts of a request this script answers, in c.view: a
  // step's question, the operator queue, a checkpoint, a mismatch, or any
  // request marked elsewhere, read-only.
  function fill(c: Asked): void {
    const r = c.r;
    const ro = !answerable(r);
    const acts = el('div', 'lrq-acts lrc-acts');
    let title: Part[];
    let sub: Part[];
    const v = c.view || (c.view = { head: el('div', 'lrc-vhead'), body: el('div', 'lrc-vbody lrq-vbody'), foot: el('div', 'lrc-vfoot') });
    for (const p of [v.head, v.body, v.foot]) {
      p.replaceChildren();
      p.dataset.lrqId = r.id;
    }
    c.sig = sigOf(r);
    c.box = null;
    c.lead = null;
    c.secret = null;
    if (isOperatorQueue(r)) {
      title = ['The operator asks'];
      sub = ['The run ended, and its operator still has turns queued.'];
      v.body.append(el('pre', 'lrq-ask', r.ask || ''));
      choicesOf(r).forEach((x, i) => {
        const b = button(x === 'finish' ? 'Finish the turns' : x === 'close' ? 'Close the run' : capital(x), i === 0 ? 'primary' : '', 'action', x);
        if (i === 0) c.lead = b;
        acts.append(b);
      });
    } else if (isOperatorCommand(r)) {
      const cmd = r.command;
      title = ['The operator asks you to run a command'];
      sub = ['It cannot run commands itself. Nothing runs unless you choose to.'];
      v.body.append(el('pre', 'lrq-ask', cmd ? cmd.run : r.ask || ''));
      if (cmd) v.body.append(el('p', 'lrq-text', 'In ' + cmd.cwd + '.' + (cmd.why ? ' Why: ' + cmd.why : '')));
      if (!ro) {
        c.box = textBox('The command Run edited runs', v.body);
        c.box.value = drafts[r.id] ?? (cmd ? cmd.run : '');
        c.lead = button('Run it', 'primary', 'action', 'run');
        acts.append(c.lead, button('Run edited', '', 'action', 'run_edited'), button('Decline', '', 'action', 'decline'));
      }
    } else if (r.kind === 'question') {
      title = [el('code', '', nameOf(r)), ' asks'];
      sub = ['The run waits for your answer.'];
      v.body.append(looprail.markdown.container(r.prompt || r.ask || '', { cls: 'lrq-ask' }));
      const picks = choicesOf(r);
      if (!ro) {
        c.box = textBox(picks.length ? 'A note with your choice (optional)' : 'Your answer', v.body);
        c.box.value = drafts[r.id] || '';
        if (picks.length) picks.forEach((p, i) => acts.append(button(capital(p), i === 0 ? 'primary' : '', 'action', p)));
        else acts.append(button('Send the answer', 'primary', 'send'));
      }
    } else if (r.kind === 'checkpoint') {
      title = ['Continue from the checkpoint?'];
      sub = ['A checkpoint is in ', el('code', '', r.dir || '')];
      const saved = r.saved ? new Date(r.saved) : null;
      const when = saved && !isNaN(saved.getTime()) ? saved.toLocaleString() : r.saved || 'at an unknown time';
      const done = r.finished && r.finished.length ? 'Finished: ' + r.finished.join(', ') + '.' : 'No step had finished.';
      v.body.append(el('p', 'lrq-text', 'It was saved ' + when + '. ' + done));
      c.lead = button('Continue', 'primary', 'continue', true);
      acts.append(c.lead, button('Start over', '', 'continue', false));
    } else if (r.kind === 'proceed') {
      title = ['The checkpoint does not match the looprail'];
      sub = ['The checkpoint is in ', el('code', '', r.dir || '')];
      v.body.append(el('pre', 'lrq-ask', r.why || ''), el('p', 'lrq-text', 'Finished steps are not run again, even if they changed.'));
      c.lead = button('Stop', '', 'continue', false);
      acts.append(button('Proceed', 'primary', 'continue', true), c.lead);
    } else if (r.kind === 'authorize' && harnessForm(r.authorize)) {
      ({ title, sub } = harnessParts(c, r.authorize as LooprailAuthorize, v.body, acts));
    } else if (r.kind === 'authorize' && r.authorize) {
      ({ title, sub } = signInParts(c, r.authorize, v.body, acts));
    } else {
      title = ['The run asks'];
      sub = [];
      v.body.append(el('p', 'lrq-text', 'The run asks something this page cannot answer.'));
    }
    v.head.append(head(r, title, ro ? ['It is answered where the run was started.'] : sub));
    c.msg = el('p', 'lrq-msg');
    c.msg.setAttribute('role', 'alert');
    if (ro) {
      v.foot.append(el('p', 'lrq-where', WHERE));
      return;
    }
    acts.querySelectorAll('button').forEach((b) => {
      b.dataset.answer = '';
    });
    c.msg.textContent = kept[r.id] || '';
    v.foot.append(c.msg, acts);
  }

  // update takes the request again: the text in the box stays, and the
  // parts are drawn again only when what they show changed. What is typed
  // in the password field stays too, and the field or box that had focus
  // keeps it, as a harness's sign-in changes its form while one types.
  function update(c: Asked, r: LooprailRequestView): void {
    c.r = r;
    if (sigOf(r) === c.sig) return;
    const had = document.activeElement;
    const secret = c.secret;
    const focusedBox = !!c.box && had === c.box;
    fill(c);
    if (secret && c.secret) c.secret.value = secret.value;
    if (c.busy && c.shows() && modal) modal.busy(true);
    const again = secret && had === secret ? c.secret : focusedBox ? c.box : null;
    if (again && !again.disabled && c.shows()) {
      again.focus({ preventScroll: true });
      again.setSelectionRange(again.value.length, again.value.length);
    }
  }

  // first is where focus lands: the password field, else the text box,
  // else the button that leads.
  function first(c: Asked): HTMLElement | null {
    const f = c.secret || c.box || c.lead;
    return f && !f.disabled ? f : null;
  }

  // sendInput sends what the password field holds, as the input of a
  // harness's terminal sign-in, and clears the field at once, whatever
  // comes of it.
  function sendInput(c: Asked): void {
    const text = c.secret ? c.secret.value : '';
    if (c.secret) c.secret.value = '';
    post(c, { authorize: { action: 'input', text } }, 'your input');
  }

  // key sends a step's question with no choices on Ctrl or Cmd with Enter
  // in its box.
  function key(c: Asked, e: KeyboardEvent): boolean {
    if (e.key === 'Enter' && !e.isComposing && c.secret && e.target === c.secret) {
      e.preventDefault();
      sendInput(c);
      return true;
    }
    if (e.key !== 'Enter' || e.isComposing || !(e.ctrlKey || e.metaKey) || !c.box || e.target !== c.box) return false;
    if (c.r.kind === 'authorize') {
      e.preventDefault();
      post(c, { authorize: { action: 'paste', url: c.box.value.trim() } }, 'the address the browser ended on');
      return true;
    }
    if (choicesOf(c.r).length) return false;
    e.preventDefault();
    post(c, { text: c.box.value }, 'your answer');
    return true;
  }

  const own: Drawer = { fill, update, first, key };

  function say(c: Asked, words: string): void {
    if (c.msg) c.msg.textContent = words;
    kept[c.r.id] = words;
  }

  // post sends an answer to a request this script draws, what as the toast
  // says it, through send. A refusal's error stays for the request.
  function post(c: Asked, body: Answer, what: string): void {
    if (!answerable(c.r)) return;
    send(c, body, what, {
      start: () => say(c, ''),
      done: () => {
        delete drafts[c.r.id];
        delete kept[c.r.id];
      },
      refused: (_b, words) => say(c, words),
      first: () => first(c),
    });
  }

  // mount puts the parts of the request the modal shows in its head, body
  // and foot.
  function mount(): void {
    const c = openId === null ? null : reqs.get(openId);
    if (!modal || !c || !c.view) return;
    if (c.drawer.opened) c.drawer.opened(c);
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
  function openRequest(id: string, from?: Element | null): boolean {
    const c = reqs.get(id);
    if (!modal || !c || !c.view) return false;
    const was = openId;
    openId = id;
    if (modal.isOpen()) {
      mount();
      modal.focusIn();
      looprail.modal.queue.remove(queueKey(id));
      return true;
    }
    if (modal.open(from)) {
      looprail.modal.queue.remove(queueKey(id));
      return true;
    }
    openId = was;
    return false;
  }

  // nextAfter is the open request to move on to once the answer to id was
  // taken: the first in arrival order that the person has not closed and
  // that waits for no answer already sent.
  function nextAfter(id: string): LooprailRequestView | null {
    return (
      live.requests().filter((r) => {
        if (r.id === id || r.elsewhere || shut.has(r.id)) return false;
        if (isFailure(r)) return !looprail.failure.sending(r.id);
        const c = reqs.get(r.id);
        return !!c && !c.busy && !!c.view;
      })[0] || null
    );
  }

  export function moveOn(id: string): void {
    const m = looprail.modal;
    const cur = m.open();
    const next = nextAfter(id);
    const f = looprail.failure;
    if (!cur) return;
    m.hold(() => {
      if (!next) {
        cur.close();
        return;
      }
      if (isFailure(next)) {
        if (cur.name === 'failure') {
          f.open(next.id);
          return;
        }
        cur.close();
        f.open(next.id, document.activeElement);
        return;
      }
      if (cur === modal) {
        openRequest(next.id);
        return;
      }
      cur.close();
      openRequest(next.id, document.activeElement);
    });
  }

  // closed says the person closed id without an answer.
  export function closed(id: string): void {
    shut.add(id);
  }

  // build makes c for the request r, with its row and its parts.
  function build(r: LooprailRequestView): Asked {
    const c: Asked = {
      r: r,
      busy: false,
      modal: modal,
      row: el('button', 'lrq-row lrq-qrow'),
      drawer: drawerOf(r),
      alive: () => reqs.get(r.id) === c,
      shows: () => !!modal && modal.isOpen() && openId === r.id && c.alive(),
      busyChanged: () => {
        if (c.alive()) drawReq(c);
      },
      close: () => {
        if (c.shows() && modal) modal.close(false, 'dismiss');
      },
      sent: (what) => {
        looprail.modal.toast('Sent: ' + what + '.');
        // A form of harnesses stays as it changes under the same id: the
        // next step of the sign-in is answered in the same modal.
        if (c.alive() && c.r.kind === 'authorize' && harnessForm(c.r.authorize)) {
          c.posting = false;
          setBusy(c, false);
          if (c.shows() && modal) refocus(modal.sheet, first(c));
          return;
        }
        if (modal && modal.isOpen() && openId === r.id) moveOn(r.id);
      },
    };
    c.row.type = 'button';
    c.row.dataset.lrqReq = r.id;
    c.drawer.fill(c);
    return c;
  }

  // change takes a request that came again, and says whether it must be
  // drawn anew: it is drawn by another script now.
  function change(c: Asked, r: LooprailRequestView): boolean {
    if (r.kind !== c.r.kind || answerable(r) !== answerable(c.r) || drawerOf(r) !== c.drawer) return true;
    c.drawer.update(c, r);
    return false;
  }

  // queue puts r in the shell's queue to open by itself, once per page,
  // unless it is marked elsewhere or is the offer to update the files.
  function queue(r: LooprailRequestView): void {
    const m = looprail.modal;
    const id = r.id;
    if (auto.has(id) || r.elsewhere || isMigrate(r)) return;
    auto.add(id);
    waiting.add(id);
    if (isFailure(r)) {
      m.queue.add('failure:' + id, () => {
        const f = looprail.failure;
        if (!f.sending(id) && !shut.has(id)) f.open(id, document.activeElement);
      });
    } else {
      m.queue.add(queueKey(id), () => {
        const c = reqs.get(id);
        if (c && !c.busy && !shut.has(id)) openRequest(id, document.activeElement);
      });
    }
  }

  function paint(): void {
    if (!box || !bar || !lead || !rowList || !heading || !list) return;
    const m = looprail.modal;
    const open = live.requests();
    const fs = open.filter(isFailure);
    const others = open.filter((r) => !isFailure(r) && !isMigrate(r));
    const ids = new Set<string>();
    const order: HTMLButtonElement[] = [];
    let again = false;
    const was = openId === null ? null : reqs.get(openId);
    for (const r of others) {
      ids.add(r.id);
      let c = reqs.get(r.id);
      if (c && c.r !== r && change(c, r)) {
        reqs.delete(r.id);
        c.row.remove();
        c = undefined;
      }
      if (!c) {
        c = build(r);
        reqs.set(r.id, c);
        if (openId === r.id) again = true;
      }
      drawReq(c);
      order.push(c.row);
    }
    reqs.forEach((c, id) => {
      if (!ids.has(id)) {
        c.row.remove();
        reqs.delete(id);
      }
    });
    const l = list;
    if (order.length !== l.children.length || order.some((e, i) => l.children[i] !== e)) l.replaceChildren(...order);
    heading.textContent = others.length === 1 ? 'The run asks' : 'The run asks ' + others.length + ' things';
    heading.hidden = l.hidden = !others.length;
    paintBar(fs, bar, lead, rowList);
    box.hidden = open.length === 0 && !looprail.migrate.shows();
    // The modal closes once its request does, and shows a request drawn
    // again anew. A request that closes while its answer is in flight was
    // answered: the closed event can come before the reply, so the modal
    // moves on now, and the reply then only toasts.
    if (modal && modal.isOpen() && openId !== null) {
      if (!reqs.get(openId)) {
        if (was && was.posting) moveOn(openId);
        else modal.close(true);
      } else if (again) {
        mount();
        modal.focusIn();
      }
    }
    const all = new Set(open.map((r) => r.id));
    waiting.forEach((id) => {
      if (all.has(id) && (m.queue.has(queueKey(id)) || m.queue.has('failure:' + id))) return;
      m.queue.remove(queueKey(id));
      m.queue.remove('failure:' + id);
      waiting.delete(id);
    });
    open.forEach(queue);
  }

  // holderOf is the request c whose parts hold t.
  function holderOf(t: Element): Asked | undefined {
    const holder = t.closest<HTMLElement>('[data-lrq-id]');
    return holder ? reqs.get(holder.dataset.lrqId ?? '') : undefined;
  }

  function clicked(e: MouseEvent): void {
    const t = e.target instanceof Element ? e.target : null;
    if (!t) return;
    const row = t.closest<HTMLElement>('[data-lrq-open]');
    if (row) {
      e.preventDefault();
      looprail.failure.open(row.dataset.lrqOpen ?? '', row);
      return;
    }
    const req = t.closest<HTMLElement>('[data-lrq-req]');
    if (req) {
      e.preventDefault();
      openRequest(req.dataset.lrqReq ?? '', req);
      return;
    }
    const b = t.closest<HTMLButtonElement>('[data-lrq]');
    if (!b) return;
    const c = holderOf(b);
    if (!c || b.disabled) return;
    e.preventDefault();
    const how = b.dataset.lrq;
    const v = b.dataset.value;
    if (how === 'dismiss') c.close();
    else if (how === 'continue') post(c, { continue: v === 'true' }, b.textContent || '');
    else if (how === 'authorize') {
      if (v === 'paste') post(c, { authorize: { action: 'paste', url: c.box ? c.box.value.trim() : '' } }, 'the address the browser ended on');
      else if (v === 'input') sendInput(c);
      else if (v === 'method') post(c, { authorize: { action: 'method', method: b.dataset.method ?? '' } }, b.textContent || '');
      else post(c, { authorize: { action: v ?? '' } }, b.textContent || '');
    }
    else if (how === 'send') post(c, { text: c.box ? c.box.value : '' }, 'your answer');
    else if (how === 'action') {
      const note = c.box && (!isOperatorCommand(c.r) || v === 'run_edited') ? c.box.value.trim() : '';
      post(c, note ? { action: v ?? '', text: note } : { action: v ?? '' }, b.textContent || '');
    }
  }

  // What is typed in a step question's box stays, by request id, while
  // the page is open.
  function typed(e: Event): void {
    const t = e.target;
    if (!(t instanceof HTMLTextAreaElement) || !t.classList.contains('lrq-box')) return;
    const c = holderOf(t);
    if (c && c.box === t) drafts[c.r.id] = t.value;
  }

  // requestAt is the open request at a path that which holds, the one for
  // item first.
  function requestAt(path: unknown, item: unknown, which: (r: LooprailRequestView) => boolean): LooprailRequestView | null {
    const found = live.requests().filter((r) => r.path === path && which(r));
    if (item !== undefined && item !== null) {
      const same = found.filter((r) => r.item === item);
      if (same.length) return same[0];
    }
    return found[0] || null;
  }

  // looprail-answer for a path opens the modal of the request there, a
  // failure first, or, while any modal or dialog is open, puts it in the
  // queue, where it waits as its row.
  function answerAt(e: CustomEvent): void {
    const d: { path?: unknown; item?: unknown } = e.detail || {};
    const m = looprail.modal;
    const f = looprail.failure;
    const r = requestAt(d.path, d.item, isFailure) || requestAt(d.path, d.item, () => true);
    if (!r) return;
    const id = r.id;
    if (isFailure(r)) {
      e.preventDefault();
      if (f.openId() === id) return;
      if (m.busy()) m.queue.add('failure:' + id, () => f.open(id, document.activeElement));
      else f.open(id, document.activeElement);
      return;
    }
    if (!modal || !reqs.get(id)) return;
    e.preventDefault();
    if (modal.isOpen() && openId === id) {
      modal.focusIn();
      return;
    }
    if (m.busy()) m.queue.add(queueKey(id), () => openRequest(id, document.activeElement));
    else openRequest(id, document.activeElement);
  }

  // ready builds #requests, the failure bar and the rows, and makes the
  // request modal. This script loads before live-modal.js, so it makes the
  // request modal at ready time, never as it loads.
  function ready(): void {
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
    const find = (id: string): Asked | undefined => reqs.get(id);
    looprail.confirm.use(find);
    looprail.ask.use(find);
    const shown = (): Asked | null => (openId === null ? null : reqs.get(openId) || null);
    modal = looprail.modal.make({
      el: 'requests',
      tint: 'ask',
      label: 'lrc-title',
      describe: 'lrc-sub',
      cls: { ov: 'lrc-ov', sheet: 'lrc-sheet', head: 'lrc-mhead', body: 'lrc-main', foot: 'lrc-foot' },
      close: '.lrc-x',
      first: () => {
        const c = shown();
        return c ? c.drawer.first(c) : null;
      },
      fallback: () => {
        const c = shown();
        return c ? c.row : null;
      },
      onKey: (e) => {
        const c = shown();
        return !!c && !!c.drawer.key(c, e);
      },
      onOpen: mount,
      onClose: (why) => {
        if (why !== 'call' && openId !== null) shut.add(openId);
        openId = null;
        if (modal) delete modal.sheet.dataset.lrqId;
      },
    });
    live.onPaint(paint);
    live.onOperator(paint);
    looprail.failure.onChange(paint);
  }

  document.addEventListener('click', clicked);
  document.addEventListener('input', typed);
  document.addEventListener('looprail-answer', answerAt);
  // page.js sets the tab's text again on each navigation, so the count goes
  // back before it then as well as after each change.
  document.addEventListener('looprail-update', title);
  document.addEventListener('looprail-navigation', title);
  looprail.kit.ready(ready);
}
