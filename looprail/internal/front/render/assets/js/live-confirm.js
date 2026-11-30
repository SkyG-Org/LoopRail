// live-confirm.js draws what the request modal of the live page shows for
// the two requests that start a run: the review of a new run, a request of
// the confirm kind, which the run asks first, before any step, with every
// input, the models of each agent and the limits filled in as the run
// resolved them; and the inputs a run asks for when the review was skipped
// and an input is missing or not valid, a request of the inputs kind, drawn
// by the same code with only its Inputs section. live-requests.js makes the
// modal, one of the shell window.looprailModal, and mounts in its head, body
// and foot the parts this script draws for a request, c.view, which live as
// long as the request: what was typed and the errors stay when the modal
// closes and opens again. Each section, Inputs, Models and Limits, is a
// short summary with Change, which opens its editors in place; an edited
// field is marked and resets on its own, or with its section. An input with
// no text and a default shows that default in the summary, marked as the
// default, since that is what the run uses. A model is Failover, which uses
// the agent's configured order, or Pin model, which names one of the
// configured models and uses only it; an agent with one model is read-only.
// The foot holds Start, Cancel and Copy as command line. Start sends the
// text of every field when none is wrong, and the run answers what it finds
// wrong beside the field; Cancel sends no start, and nothing runs; Copy as
// command line shows the command that starts the run with these choices,
// with no --set that the command line gave, and copies it. A request marked
// elsewhere, as status --web shows one, is drawn read-only, with no button
// that answers it. What was typed and the errors kept for a request also
// outlive a redraw of its parts, by request id, while the page is open.
// Every answer goes through looprailLive.answer, and clicks bind by
// delegation on document. live-requests.js gives each request c:
//
//   c.r            The request.
//   c.alive()      Whether c is still the request's.
//   c.shows()      Whether the modal shows c now.
//   c.modal        The shell's modal, or null.
//   c.busyChanged() Called when c.busy changes, to draw its row again.
//   c.sent(what)   Called once the run took the answer, what as the toast
//                  says it, even when the request closed before the reply.
//   c.posting      Set true while an answer is in flight, so a request
//                  that closes meanwhile moves the modal on.
//   c.close()      Closes the modal without an answer.
//
// It is window.looprailConfirm:
//
//   use(find)      find(id) gives the request c by its id.
//   fill(c)        Draws c.view, { head, body, foot }, for the request c.r.
//   update(c, r)   Takes the request again: what was typed stays, and the
//                  errors r carries show when they changed.
//   submit(c)      Presses Start.
//   command(c)     The command line of the choices.
//   first(c)       Where focus goes when the modal opens: Start, when it
//                  answers, else null.
//   key(c, e)      Hears a key pressed in the modal while it shows c, before
//                  the shell: Enter in a line, or Ctrl or Cmd with Enter in
//                  a box, presses Start. Answers true when it took the key.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var seq = 0, finder = null;
  // kept holds, by request id, the text of each edited field and the
  // errors that show: { values, errors, msg }.
  var kept = {};
  var SECTIONS = [
    { key: 'inputs', title: 'Inputs' },
    { key: 'models', title: 'Models' },
    { key: 'limits', title: 'Limits' },
  ];

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = /** @type {HTMLButtonElement} */ (el('button', 'btn' + (cls ? ' ' + cls : ''), words));
    b.type = 'button';
    if (how) b.dataset.lrc = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function keptOf(id) { return kept[id] || (kept[id] = { values: {}, errors: null, msg: '' }); }

  // The names of the fields, as the run's bad input errors give them.
  function modelsOf(agent) { return 'models.' + agent; }
  function limitOf(key) { return 'limits.' + key; }
  function kindOf(key) { return 'kinds.' + key; }
  function isLimit(name) { return name.indexOf('limits.') === 0 || name.indexOf('kinds.') === 0; }

  function sectionOf(field) {
    if (field.indexOf('models.') === 0) return 'models';
    if (isLimit(field)) return 'limits';
    return 'inputs';
  }

  function limitSource(l) { return l.source === 'default' ? 'built in' : sourceWords(l.source); }

  function limitWords(n) { return n ? String(n) : ''; }

  function str(v) { return v === undefined || v === null ? '' : String(v); }

  // inputsOf is the inputs of a request, each as the review gives it: an
  // inputs request's fields carry what was given, which is the value.
  function inputsOf(r) {
    if (r.kind !== 'inputs') return (r.confirm || {}).inputs || [];
    return (r.fields || []).map(function (f) {
      var given = str(f.given), def = str(f.default);
      return { name: f.name, schema: f.schema, describe: f.describe, description: f.description, required: !!f.required, default: def, value: given,
        source: given ? 'given' : def ? 'default' : f.required ? 'required' : '' };
    });
  }

  // confOf is the rest of the review: an inputs request has no models and
  // no limits.
  function confOf(r) { return r.kind === 'inputs' ? {} : r.confirm || {}; }

  // initial is the text of every field as the run showed it, by field.
  function initial(c) {
    var v = {}, cf = confOf(c.r);
    c.cf.inputs.forEach(function (i) { v[i.name] = i.value || ''; });
    (cf.agents || []).forEach(function (a) { v[modelsOf(a.name)] = a.pinned === undefined || a.pinned === null ? '' : String(a.pinned); });
    (cf.limits || []).forEach(function (l) { v[limitOf(l.key)] = limitWords(l.max); });
    (cf.kinds || []).forEach(function (l) { v[kindOf(l.key)] = limitWords(l.max); });
    return v;
  }

  // sourceWords says where an input's value, or a limit's cap, comes from.
  function sourceWords(source) {
    switch (source) {
      case 'given': return 'given';
      case 'default': return 'default';
      case 'required': return 'required';
      case 'file': return 'from the looprail';
      case 'nested': return 'from a looprail it runs';
      case 'flag': return 'from the command line';
      case 'none': return 'not capped';
    }
    return '';
  }

  // problem is what is wrong with a field's text, or ''. Only an empty text of
  // a required input is the page's to say: what the schema makes of the rest
  // is the run's, which answers it beside the field.
  function problem(f, text) {
    var t = window.LooprailKit.schema.only(f.schema, 'string') ? text : text.trim();
    return !t.trim() && f.required ? 'is required' : '';
  }

  function limitProblem(text, capped) {
    var t = text.trim();
    if (!t) return capped ? 'needs a whole number of at least 1' : '';
    if (!/^\d+$/.test(t) || Number(t) < 1) return t + ' is not a whole number of at least 1';
    return '';
  }

  // quote makes s one word of a POSIX shell, as quoted as it needs.
  function quote(s) {
    if (s !== '' && /^[A-Za-z0-9_\-./=:@]+$/.test(s)) return s;
    return "'" + s.replace(/'/g, "'\\''") + "'";
  }

  // typed is the JSON value of a field's text, as the run reads it.
  function typed(f, text) { return window.LooprailKit.schema.read(f.schema, text); }

  function commandOf(c) {
    var cf = confOf(c.r), v = c.cf.values, want = [], inputs = {};
    c.cf.inputs.forEach(function (f) {
      var text = v[f.name] || '';
      if (text.trim() || window.LooprailKit.schema.only(f.schema, 'string') && text) inputs[f.name] = typed(f, text);
    });
    want.push('looprail', 'run');
    // An inputs request names no file, and '-' would read a looprail from
    // stdin: a placeholder path says what to put there.
    want.push(c.r.kind === 'inputs' ? 'path/to/looprail.toml' : quote(cf.file || '-'));
    if (Object.keys(inputs).length) want.push(quote(JSON.stringify(inputs)));
    (cf.limits || []).forEach(function (l) {
      var now = (v[limitOf(l.key)] || '').trim();
      if (now && (now !== limitWords(l.max) || l.source === 'flag')) want.push('--limit', quote(l.key + '=' + now));
    });
    (cf.kinds || []).forEach(function (l) {
      var now = (v[kindOf(l.key)] || '').trim();
      if (now && (now !== limitWords(l.max) || l.source === 'flag')) want.push('--kind-limit', quote(l.key + '=' + now));
    });
    (cf.agents || []).forEach(function (a) {
      var row = v[modelsOf(a.name)];
      if (a.models.length > 1 && row !== '' && row !== undefined) want.push('--set', quote('@' + a.name), quote('llm=' + row));
    });
    return want.join(' ');
  }

  // inputEditor draws the editor of an input from its schema: a menu for a
  // boolean or an enum, a box for JSON or for a string of several lines, and a
  // line for the rest.
  function inputEditor(c, f, wrap) {
    var id = 'lrc-in-' + (++seq), input, text = c.cf.values[f.name] || '';
    var ctl = window.LooprailKit.schema.control(f.schema), values = ctl.kind === 'select' ? ctl.values : null;
    if (values) {
      input = el('select');
      if (!f.required || text === '') { var none = el('option', '', f.default ? 'Default: ' + f.default : 'Choose a value'); none.value = ''; input.append(none); }
      values.forEach(function (x) { var o = el('option', '', x); o.value = x; input.append(o); });
      if (text && values.indexOf(text) < 0) { var odd = el('option', '', text); odd.value = text; input.append(odd); }
    } else if (ctl.kind === 'json' || ctl.kind === 'string' && text.indexOf('\n') >= 0) {
      input = el('textarea');
      input.rows = 3;
      if (ctl.kind === 'json') input.spellcheck = false;
    } else {
      input = el('input');
      input.type = 'text';
      if (ctl.mode) input.inputMode = ctl.mode;
    }
    input.id = id;
    input.className = 'lrq-input';
    input.dataset.field = f.name;
    input.value = text;
    if (f.default && input.tagName !== 'SELECT') input.placeholder = f.default;
    if (f.required) input.setAttribute('aria-required', 'true');
    input.disabled = !c.cf.answers;
    wrap.append(input);
    return input;
  }

  // field draws one editable field: its label, what it is, its control, the
  // error beside it and its own reset. The control is made by make, which
  // returns it, and may add what goes with it.
  function field(c, name, label, what, required, make) {
    var wrap = el('div', 'lrq-field lrc-field'), lab = el('label', 'lrq-flabel'), err = el('p', 'lrq-ferr');
    var input;
    lab.append(el('code', 'lrq-name', label));
    if (what) lab.append(' ', el('span', 'lrq-type', what));
    if (required) lab.append(' ', el('span', 'lrq-req', 'required'));
    var edited = el('span', 'lrc-edited', 'edited');
    edited.hidden = true;
    var reset = button('Reset', 'lrc-reset', 'reset', name);
    reset.hidden = true;
    reset.setAttribute('aria-label', 'Reset ' + label);
    var top = el('div', 'lrc-flabel');
    top.append(lab, edited, reset);
    wrap.append(top);
    input = make(wrap);
    if (input.id) lab.htmlFor = input.id;
    err.id = 'lrc-e-' + (++seq);
    input.setAttribute('aria-describedby', err.id);
    wrap.append(err);
    c.cf.fields[name] = { name: name, input: input, err: err, edited: edited, reset: reset };
    return wrap;
  }

  function sectionHead(c, s) {
    var head = el('header', 'lrc-head'), title = el('h3', 'lrc-title', s.title), count = el('span', 'lrc-count');
    head.append(title, count);
    var sec = { head: head, count: count, change: null };
    if (c.cf.answers) {
      var change = button('Change', 'lrc-change', 'toggle', s.key);
      change.setAttribute('aria-expanded', 'false');
      change.setAttribute('aria-label', 'Change the ' + s.title.toLowerCase());
      head.append(change);
      sec.change = change;
    }
    c.cf.secs[s.key] = sec;
    return head;
  }

  function summaryRow(c, sum, name, label, tag) {
    var row = el('div', 'lrc-row'), dt = el('dt', '', label), dd = el('dd'), val = el('span', 'lrc-val'), t = tag === undefined ? null : el('span', 'lrc-tag', tag);
    var mark = el('span', 'lrc-edited', 'edited');
    mark.hidden = true;
    dd.append(val, ' ');
    if (t) dd.append(t, ' ');
    dd.append(mark);
    row.append(dt, dd);
    sum.append(row);
    c.cf.rows[name] = { val: val, mark: mark, tag: t };
  }

  function inputsSection(c, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body');
    body.hidden = true;
    c.cf.inputs.forEach(function (f) {
      summaryRow(c, sum, f.name, f.name, '');
      body.append(field(c, f.name, f.name, f.describe || '', f.required, function (wrap) {
        if (f.description) wrap.append(el('p', 'lrq-desc', f.description));
        return inputEditor(c, f, wrap);
      }));
    });
    if (!c.cf.inputs.length) sec.append(el('p', 'lrc-none', 'This looprail takes no inputs.'));
    sec.append(sum, body);
    body.append(resetSection('inputs'));
    c.cf.secs.inputs.body = body;
  }

  function resetSection(key) { return button('Reset section', 'lrc-resetsec', 'reset-section', key); }

  function modelsSection(c, cf, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body');
    body.hidden = true;
    (cf.agents || []).forEach(function (a) {
      var name = modelsOf(a.name);
      summaryRow(c, sum, name, a.name);
      if (a.models.length < 2) {
        var one = el('div', 'lrq-field lrc-field');
        one.append(el('code', 'lrq-name', a.name), ' ', el('span', 'lrq-type', a.models[0] + ' · one model, read-only'));
        body.append(one);
        return;
      }
      body.append(field(c, name, a.name, 'configured models, in order: ' + a.models.join(', '), false, function (wrap) {
        var how = /** @type {HTMLSelectElement} */ (el('select', 'lrq-input lrc-how')), pin = /** @type {HTMLSelectElement} */ (el('select', 'lrq-input lrc-pin'));
        var fo = el('option', '', 'Failover'), po = el('option', '', 'Pin model');
        fo.setAttribute('value', 'failover');
        po.setAttribute('value', 'pin');
        how.append(fo, po);
        how.id = 'lrc-m-' + (++seq);
        how.dataset.field = name;
        how.dataset.part = 'how';
        pin.dataset.field = name;
        pin.dataset.part = 'pin';
        pin.setAttribute('aria-label', 'Model to pin ' + a.name + ' to');
        a.models.forEach(function (m, i) { var o = el('option', '', m); o.value = String(i); pin.append(o); });
        how.disabled = pin.disabled = !c.cf.answers;
        wrap.append(how, pin);
        return how;
      }));
    });
    if (!(cf.agents || []).length) sec.append(el('p', 'lrc-none', 'This looprail names no agent with models of its own.'));
    sec.append(sum, body);
    body.append(resetSection('models'));
    c.cf.secs.models.body = body;
  }

  function limitsSection(c, cf, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body');
    body.hidden = true;
    function add(l, name, label, scope) {
      summaryRow(c, sum, name, label, scope + ', ' + limitSource(l));
      body.append(field(c, name, label, scope + ', ' + limitSource(l), false, function (wrap) {
        var input = /** @type {HTMLInputElement} */ (el('input', 'lrq-input'));
        input.type = 'text';
        input.inputMode = 'numeric';
        input.id = 'lrc-l-' + (++seq);
        input.dataset.field = name;
        input.value = c.cf.values[name] || '';
        input.placeholder = l.max > 0 ? '' : 'no cap';
        input.disabled = !c.cf.answers;
        wrap.append(input);
        return input;
      }));
    }
    (cf.limits || []).forEach(function (l) { add(l, limitOf(l.key), l.key, 'this run'); });
    (cf.kinds || []).forEach(function (l) { add(l, kindOf(l.key), l.key + ' (all runs)', 'your home'); });
    if (!(cf.limits || []).length && !(cf.kinds || []).length) sec.append(el('p', 'lrc-none', 'No limit applies.'));
    sec.append(sum, body);
    body.append(resetSection('limits'));
    c.cf.secs.limits.body = body;
  }

  // drawHead fills the modal's head: the title, what it asks, and the close
  // button, which sends nothing.
  function drawHead(c, h) {
    var r = c.r, cf = confOf(r), row = el('div', 'lrc-titlerow'), tt = el('div', 'lrc-tt');
    var title = el('h2', '', r.kind === 'inputs' ? 'The run needs its inputs' : 'Review the run before it starts');
    title.id = 'lrc-title';
    var sub = el('p', 'lrc-sub');
    sub.id = 'lrc-sub';
    if (cf.file) sub.append(el('code', '', cf.file === '-' ? 'the looprail on stdin' : cf.file), ' · ');
    if (!c.cf.answers) sub.append('Answer it where the run was started: this page only follows the run.');
    else if (r.kind === 'inputs') sub.append('An input is missing or not valid. Give it to start the run, or cancel it.');
    else sub.append('Nothing runs until you start. Start takes what is shown; Change opens a section to edit it.');
    tt.append(title, sub);
    var shut = button('', 'lrq-x lrc-x', 'dismiss');
    shut.title = c.cf.answers ? 'Close without answering: the run keeps waiting for you' : 'Close';
    shut.setAttribute('aria-label', c.cf.answers ? 'Close without answering' : 'Close');
    shut.append(el('span', 'lrq-xt', c.cf.answers ? 'Later' : 'Close'));
    shut.insertAdjacentHTML('beforeend', '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M4 4l10 10M14 4L4 14"/></svg>');
    row.append(tt, shut);
    h.append(row);
  }

  // drawFoot fills the modal's foot: the message and the buttons, or, when
  // the request is answered elsewhere, where to answer it.
  function drawFoot(c, f) {
    var msg = el('p', 'lrq-msg');
    msg.setAttribute('role', 'alert');
    c.cf.msg = msg;
    if (!c.cf.answers) {
      f.append(el('p', 'lrq-where', 'Answer it where the run was started: this page only follows the run.'));
      return;
    }
    var acts = el('div', 'lrq-acts lrc-acts');
    var start = button('Start the run', 'primary lrc-start', 'start');
    start.dataset.answer = '';
    var cancel = button('Cancel', 'lrc-cancel', 'cancel');
    cancel.dataset.answer = '';
    c.cf.start = start;
    acts.append(start, cancel, button('Copy as command line', 'lrc-copy', 'copy'));
    f.append(msg, acts);
  }

  // fill draws the parts of c, whose request is c.r, as c.view.
  function fill(c) {
    var r = c.r, cf = confOf(r), k = keptOf(r.id);
    var view = { head: el('div', 'lrc-vhead'), body: el('div', 'lrc-vbody'), foot: el('div', 'lrc-vfoot') };
    [view.head, view.body, view.foot].forEach(function (p) { p.dataset.lrcId = r.id; });
    c.view = view;
    c.cf = { inputs: inputsOf(r), values: {}, initial: {}, fields: {}, rows: {}, secs: {}, errors: {}, answers: !r.elsewhere, start: null, msg: null, cmd: null, rErrs: '' };
    c.cf.initial = initial(c);
    c.cf.values = Object.assign({}, c.cf.initial, c.cf.answers ? k.values : {});
    drawHead(c, view.head);
    (r.kind === 'inputs' ? SECTIONS.slice(0, 1) : SECTIONS).forEach(function (s) {
      var sec = el('section', 'lrc-sec');
      sec.dataset.sec = s.key;
      sec.append(sectionHead(c, s));
      c.cf.secs[s.key].sec = sec;
      if (s.key === 'inputs') inputsSection(c, sec);
      else if (s.key === 'models') modelsSection(c, cf, sec);
      else limitsSection(c, cf, sec);
      view.body.append(sec);
    });
    var cmd = el('pre', 'lrc-cmd');
    cmd.hidden = true;
    cmd.setAttribute('aria-label', 'The command line');
    c.cf.cmd = cmd;
    view.body.append(cmd);
    drawFoot(c, view.foot);
    Object.keys(c.cf.fields).forEach(function (name) { show(c, name); });
    c.cf.rErrs = JSON.stringify(r.errors || null);
    errors(c, k.errors || r.errors, false);
    if (k.msg) say(c, k.msg);
  }

  // show puts the text of a field in its control.
  function show(c, name) {
    var f = c.cf.fields[name];
    if (!f) return;
    var text = c.cf.values[name] || '';
    if (name.indexOf('models.') === 0) {
      var how = /** @type {HTMLSelectElement} */ (f.input), pin = /** @type {HTMLSelectElement} */ (how.parentElement.querySelector('[data-part="pin"]'));
      how.value = text === '' ? 'failover' : 'pin';
      if (text !== '') pin.value = text;
      pin.hidden = text === '';
    } else {
      /** @type {HTMLInputElement} */ (f.input).value = text;
    }
  }

  function inputNamed(c, name) { return c.cf.inputs.filter(function (f) { return f.name === name; })[0] || null; }

  // wordsOf is how the summary says what the field name now holds: an input
  // with no text says its default, which the run uses.
  function wordsOf(c, name) {
    var cf = confOf(c.r), text = c.cf.values[name] || '';
    if (name.indexOf('models.') === 0) {
      var a = (cf.agents || []).filter(function (x) { return modelsOf(x.name) === name; })[0];
      if (!a) return '';
      if (a.models.length < 2) return a.models[0] + ' (one model)';
      return text === '' ? 'Failover: ' + a.models.join(' → ') : 'Pin model: ' + a.models[Number(text)];
    }
    if (isLimit(name)) return text.trim() || 'no cap';
    var f = inputNamed(c, name);
    if (text === '') return f && f.default ? f.default : '—';
    return text;
  }

  // tagOf says where an input's text comes from: the default when it has
  // none, else what the run said.
  function tagOf(c, name) {
    var f = inputNamed(c, name);
    if (!f) return '';
    return (c.cf.values[name] || '') === '' && f.default ? 'default' : sourceWords(f.source);
  }

  // refresh makes the summary, the marks and Start say what the fields hold.
  function refresh(c) {
    var counts = { inputs: 0, models: 0, limits: 0 };
    Object.keys(c.cf.rows).forEach(function (name) {
      var row = c.cf.rows[name], f = c.cf.fields[name], now = c.cf.values[name] || '';
      var was = c.cf.initial[name] || '', edited = isLimit(name) ? now.trim() !== was : now !== was;
      row.val.textContent = wordsOf(c, name);
      if (row.tag && sectionOf(name) === 'inputs') row.tag.textContent = tagOf(c, name);
      row.mark.hidden = !edited;
      if (f) { f.edited.hidden = !edited; f.reset.hidden = !edited || !c.cf.answers; }
      if (edited) counts[sectionOf(name)]++;
    });
    Object.keys(c.cf.secs).forEach(function (key) {
      var n = counts[key];
      c.cf.secs[key].count.textContent = n ? n + ' edited' : '';
    });
    if (c.cf.start) {
      var bad = Object.keys(problems(c)).length > 0 || Object.keys(c.cf.errors).length > 0;
      c.cf.start.setAttribute('aria-disabled', bad ? 'true' : 'false');
      c.cf.start.classList.toggle('is-invalid', bad);
    }
    if (!c.cf.cmd.hidden) c.cf.cmd.textContent = commandOf(c);
  }

  // problems is what is wrong with each field now, by field.
  function problems(c) {
    var cf = confOf(c.r), out = {};
    c.cf.inputs.forEach(function (f) {
      var p = problem(f, c.cf.values[f.name] || '');
      if (p) out[f.name] = p;
    });
    (cf.limits || []).forEach(function (l) { var p = limitProblem(c.cf.values[limitOf(l.key)] || '', l.max > 0); if (p) out[limitOf(l.key)] = p; });
    (cf.kinds || []).forEach(function (l) { var p = limitProblem(c.cf.values[kindOf(l.key)] || '', l.max > 0); if (p) out[kindOf(l.key)] = p; });
    return out;
  }

  // say shows words in the foot's message, and keeps them for the request.
  function say(c, words) {
    if (c.cf.msg) c.cf.msg.textContent = words;
    keptOf(c.r.id).msg = words;
  }

  function openSection(c, key, on) {
    var sec = c.cf.secs[key];
    if (!sec || !sec.change) return;
    sec.body.hidden = !on;
    sec.change.setAttribute('aria-expanded', on ? 'true' : 'false');
    sec.change.textContent = on ? 'Done' : 'Change';
    sec.sec.classList.toggle('is-open', on);
  }

  // keep saves the errors that show now for the request.
  function keep(c) {
    keptOf(c.r.id).errors = Object.keys(c.cf.errors).map(function (n) { return { field: n, msg: c.cf.errors[n] }; });
  }

  // errors puts each error beside its field, opening the section that has
  // it, and what names no field in the foot's message. With focus it moves
  // to the first field in error.
  function errors(c, errs, focus) {
    var general = [], first = null;
    c.cf.errors = {};
    Object.keys(c.cf.fields).forEach(function (n) { var f = c.cf.fields[n]; f.err.textContent = ''; f.input.removeAttribute('aria-invalid'); });
    (errs || []).forEach(function (e) {
      var f = e && c.cf.fields[e.field];
      if (f) {
        f.err.textContent = f.err.textContent ? f.err.textContent + ' ' + e.msg : e.msg;
        f.input.setAttribute('aria-invalid', 'true');
        c.cf.errors[e.field] = c.cf.errors[e.field] ? c.cf.errors[e.field] + ' ' + e.msg : e.msg;
        openSection(c, sectionOf(e.field), true);
      } else if (e) general.push((e.field ? e.field + ': ' : '') + e.msg);
    });
    Object.keys(c.cf.fields).forEach(function (n) { var f = c.cf.fields[n]; if (!first && f.input.getAttribute('aria-invalid')) first = f.input; });
    keep(c);
    say(c, general.join('\n'));
    refresh(c);
    if (focus && first) first.focus();
  }

  // check shows what is wrong with the fields now, and says whether none is.
  function check(c, focus) {
    var p = problems(c), list = Object.keys(c.cf.errors).map(function (n) { return { field: n, msg: c.cf.errors[n] }; });
    Object.keys(p).forEach(function (n) { if (!c.cf.errors[n]) list.push({ field: n, msg: p[n] }); });
    errors(c, list, focus);
    return list.length === 0;
  }

  function busy(c, on) {
    c.busy = on;
    if (c.shows()) c.modal.busy(on);
    if (c.busyChanged) c.busyChanged();
  }

  // send posts the answer, what as the toast says it. The modal is busy
  // until the run takes it, and then closes; Start and Cancel stay disabled
  // until the request closes. A refusal gives them back and shows its
  // errors, which stay for the request.
  function send(c, body, what) {
    if (c.busy || !c.cf.answers) return;
    busy(c, true);
    c.posting = true;
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (res.status >= 200 && res.status < 300) { delete kept[c.r.id]; c.sent(what); return; }
      c.posting = false;
      if (!c.alive()) return;
      busy(c, false);
      var b = res.body || {};
      if (Array.isArray(b.errors) && b.errors.length) errors(c, b.errors, c.shows());
      else say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (!c.shows()) return;
      var a = document.activeElement;
      if (!c.modal.sheet.contains(a) || a.closest('.lrc-x')) { var f = first(c); if (f) f.focus({ preventScroll: true }); }
    });
  }

  function submit(c) {
    if (!c.cf.answers || !check(c, true)) return;
    var cf = confOf(c.r), v = c.cf.values;
    if (c.r.kind === 'inputs') {
      var values = {};
      c.cf.inputs.forEach(function (f) { values[f.name] = v[f.name] || ''; });
      send(c, { values: values }, 'Start the run');
      return;
    }
    var body = { start: true, inputs: {}, models: {}, limits: {}, kinds: {} };
    c.cf.inputs.forEach(function (f) { body.inputs[f.name] = v[f.name] || ''; });
    (cf.agents || []).forEach(function (a) {
      if (a.models.length < 2) return;
      var row = v[modelsOf(a.name)];
      body.models[a.name] = row === '' || row === undefined ? null : Number(row);
    });
    (cf.limits || []).forEach(function (l) { body.limits[l.key] = v[limitOf(l.key)] || ''; });
    (cf.kinds || []).forEach(function (l) { body.kinds[l.key] = v[kindOf(l.key)] || ''; });
    send(c, { confirm: body }, 'Start the run');
  }

  function cancel(c) { send(c, c.r.kind === 'inputs' ? { cancel: true } : { confirm: { start: false } }, 'Cancel the run'); }

  function copy(c, from) {
    var text = commandOf(c);
    c.cf.cmd.hidden = false;
    c.cf.cmd.textContent = text;
    window.LooprailKit.copy(text).then(function (ok) {
      say(c, ok ? 'Copied the command line.' : 'Select the command line to copy it.');
      if (from && from.isConnected) from.focus();
    });
  }

  // edit takes what a person typed or picked in a control.
  function edit(c, input) {
    var name = input.dataset.field;
    if (!name || !c.cf.fields[name] || !c.cf.answers) return;
    if (name.indexOf('models.') === 0) {
      var wrap = input.closest('.lrc-field'), how = /** @type {HTMLSelectElement} */ (wrap.querySelector('[data-part="how"]')), pin = /** @type {HTMLSelectElement} */ (wrap.querySelector('[data-part="pin"]'));
      pin.hidden = how.value !== 'pin';
      if (how.value === 'pin' && !pin.value) pin.value = '0';
      c.cf.values[name] = how.value === 'pin' ? pin.value : '';
    } else {
      c.cf.values[name] = /** @type {HTMLInputElement} */ (input).value;
    }
    remember(c, name);
    clearError(c, name);
    refresh(c);
  }

  // remember keeps the text of an edited field for the request.
  function remember(c, name) {
    var k = keptOf(c.r.id);
    if (c.cf.values[name] === c.cf.initial[name]) delete k.values[name];
    else k.values[name] = c.cf.values[name];
  }

  function clearError(c, name) {
    delete c.cf.errors[name];
    var f = c.cf.fields[name];
    if (f) { f.err.textContent = ''; f.input.removeAttribute('aria-invalid'); }
    keep(c);
  }

  function resetField(c, name) {
    c.cf.values[name] = c.cf.initial[name] || '';
    show(c, name);
    remember(c, name);
    clearError(c, name);
    refresh(c);
  }

  // update takes the request again: the parts keep what was typed, and show
  // the errors the request carries when they changed.
  function update(c, r) {
    c.r = r;
    var now = JSON.stringify(r.errors || null);
    if (now === c.cf.rErrs) return;
    c.cf.rErrs = now;
    errors(c, r.errors, false);
  }

  function first(c) {
    return c.cf && c.cf.start && !c.cf.start.disabled ? c.cf.start : null;
  }

  function reqOf(t) {
    var holder = /** @type {HTMLElement} */ (t && t.closest('[data-lrc-id]'));
    return holder && finder ? finder(holder.dataset.lrcId) : null;
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrc]'));
    var c = b && reqOf(b);
    if (!c || !c.cf || b.disabled) return;
    e.preventDefault();
    var how = b.dataset.lrc;
    if (how === 'dismiss') c.close();
    else if (how === 'toggle') openSection(c, b.dataset.value, b.getAttribute('aria-expanded') !== 'true');
    else if (how === 'reset') resetField(c, b.dataset.value);
    else if (how === 'reset-section') {
      Object.keys(c.cf.fields).filter(function (n) { return sectionOf(n) === b.dataset.value; }).forEach(function (n) { resetField(c, n); });
    } else if (how === 'start') submit(c);
    else if (how === 'cancel') cancel(c);
    else if (how === 'copy') copy(c, b);
  });

  function edited(e) {
    var t = e.target instanceof Element ? e.target : null, c = t && reqOf(t);
    if (c && c.cf) edit(c, /** @type {HTMLElement} */ (t));
  }
  document.addEventListener('input', edited);
  document.addEventListener('change', edited);

  // key hears a key pressed in the modal while it shows c, before the
  // shell: Enter in a line, or Ctrl or Cmd with Enter in a box, presses
  // Start, and answers true. One with an error does not send, and puts the
  // keys on the first field in error.
  function key(c, e) {
    if (e.key !== 'Enter' || e.isComposing || !(e.target instanceof Element) || !c || !c.cf || !c.cf.answers) return false;
    var t = e.target, line = t.tagName === 'INPUT', box = t.tagName === 'TEXTAREA' && (e.ctrlKey || e.metaKey);
    if (!line && !box) return false;
    e.preventDefault();
    if (!c.busy) submit(c);
    return true;
  }

  window.looprailConfirm = {
    use: function (find) { finder = find; },
    fill: fill,
    update: update,
    submit: submit,
    command: commandOf,
    first: first,
    key: key,
  };
})();
