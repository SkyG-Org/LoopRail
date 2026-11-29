// live-confirm.js is the review of a new run on the live page, drawn in the
// request modal that live-requests.js opens for it: Inputs, Models and
// Limits in the body, as the run resolved them, and Start, Cancel and Copy
// as command line in the foot, always in view. live-requests.js hands it the
// body and the foot to fill for a request of the confirm kind, and takes it
// again when the request comes again, with the errors the run found. A
// request of the inputs kind, which the run makes when it needs its inputs
// and no review stands before it, is drawn by the same code with only its
// Inputs section, open at once: Start then sends the values, and Cancel
// declines the request. Each section is a short summary with Change, which
// opens its editors in place; an edited field is marked and resets on its
// own, or with its section. A model is Failover, which uses the agent's
// configured order, or Pin model, which names one of the configured models
// and uses only it; an agent with one model is read-only. Start sends the
// text of every field when none is wrong, and the run answers what it finds
// wrong beside the field; Cancel sends no start, and nothing runs. Copy as
// command line shows the command that starts the run with these choices,
// with no --set that the command line gave, and copies it. What was edited
// stays with the request, by its id, while the modal is shut. Clicks bind by
// delegation on document; live-requests.js posts the answers, through
// looprailLive.answer. It is window.looprailConfirm:
//
//   use(find)         Gives the state of a request by its id, as
//                     live-requests.js keeps it.
//   fill(c, body, foot)  Draws the request c.r into body and foot.
//   update(c, r)      Takes the request again, keeping what was edited, and
//                     shows the errors it carries.
//   start(c)          Checks the fields, and answers the body that Start
//                     posts, or null when one is wrong.
//   cancel(c)         The body that Cancel posts.
//   errors(c, errs, focus)  Puts each error beside its field.
//   say(c, words)     Shows words in the foot's message.
//   focusStart(c)     Puts the keys on Start, so Enter starts the run.
//   command(c)        The command line the choices make.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var seq = 0;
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
    b.type = how === 'submit' ? 'submit' : 'button';
    if (how && how !== 'submit') b.dataset.lrc = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  // The names of the fields, as the run's bad input errors give them.
  function modelsOf(agent) { return 'models.' + agent; }
  function limitOf(key) { return 'limits.' + key; }
  function kindOf(key) { return 'kinds.' + key; }

  function sectionOf(field) {
    if (field.indexOf('models.') === 0) return 'models';
    if (field.indexOf('limits.') === 0 || field.indexOf('kinds.') === 0) return 'limits';
    return 'inputs';
  }

  function limitSource(l) { return l.source === 'default' ? 'built in' : sourceWords(l.source); }

  function limitWords(n) { return n ? String(n) : ''; }

  // only is whether the request asks for the inputs alone.
  function only(r) { return r.kind === 'inputs'; }

  // confirmOf is what a request shows: a review's own, or the fields of an
  // inputs request, each as the review shows an input, with nothing else.
  function confirmOf(r) {
    if (r.kind !== 'inputs') return r.confirm || {};
    return {
      inputs: (r.fields || []).map(function (f) {
        var given = f.given !== undefined && f.given !== null ? String(f.given) : '';
        return Object.assign({}, f, { value: given, source: given ? 'given' : f.default ? 'default' : f.required ? 'required' : '' });
      }),
    };
  }

  // initial is the text of every field as the run showed it, by field.
  function initial(r) {
    var v = {}, cf = confirmOf(r);
    (cf.inputs || []).forEach(function (i) { v[i.name] = i.value || ''; });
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

  // problem is what is wrong with a field's text, or ''. The run checks it
  // again; this is what a person sees before Start.
  function problem(f, text) {
    var t = text.trim();
    if (f.type === 'string') t = text;
    if (!t.trim()) return f.required ? 'is required' : '';
    if (f.type === 'int' && !/^[+-]?\d+$/.test(t)) return t + ' is not a whole number';
    if (f.type === 'float' && (isNaN(Number(t)) || !/^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(t))) return t + ' is not a number';
    if (f.type === 'bool' && t !== 'true' && t !== 'false') return t + ' is not true or false';
    if (f.type === 'enum' && f.values && f.values.indexOf(t) < 0) return t + ' is not one of ' + f.values.join(', ');
    return '';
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

  function typed(f, text) {
    var t = text.trim();
    if (f.type === 'int' || f.type === 'float') return Number(t);
    if (f.type === 'bool') return t === 'true';
    return f.type === 'string' ? text : t;
  }

  function commandOf(c) {
    var cf = confirmOf(c.r), v = c.cf.values, want = [], inputs = {};
    (cf.inputs || []).forEach(function (f) {
      var text = v[f.name] || '';
      if (text.trim() || f.type === 'string' && text) inputs[f.name] = typed(f, text);
    });
    want.push('looprail', 'run');
    // An inputs request does not say which looprail file asks.
    want.push(cf.file ? quote(cf.file) : only(c.r) ? '<file>' : '-');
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

  // fieldsOf draws the editor of an input: a menu for a bool or an enum, a
  // line for the rest, and a box for a string of several lines. A string of an
  // inputs request is always a box, as its form was, so Enter adds a line.
  function inputEditor(c, f, wrap) {
    var id = 'lrc-in-' + (++seq), input, text = c.cf.values[f.name] || '';
    var values = f.type === 'bool' ? ['true', 'false'] : Array.isArray(f.values) && f.values.length ? f.values : null;
    if (values) {
      input = el('select');
      if (!f.required || text === '') { var none = el('option', '', f.default ? 'Default: ' + f.default : 'Choose a value'); none.value = ''; input.append(none); }
      values.forEach(function (x) { var o = el('option', '', x); o.value = x; input.append(o); });
      if (text && values.indexOf(text) < 0) { var odd = el('option', '', text); odd.value = text; input.append(odd); }
    } else if (f.type === 'string' && (only(c.r) || text.indexOf('\n') >= 0)) {
      input = el('textarea');
      input.rows = 3;
    } else {
      input = el('input');
      input.type = 'text';
      if (f.type === 'int') input.inputMode = 'numeric';
      if (f.type === 'float') input.inputMode = 'decimal';
    }
    input.id = id;
    input.className = 'lrq-input';
    input.dataset.field = f.name;
    input.value = text;
    if (f.default && input.tagName !== 'SELECT') input.placeholder = f.default;
    if (f.required) input.setAttribute('aria-required', 'true');
    wrap.append(input);
    return input;
  }

  // field draws one editable field: its label, what it is, its control, the
  // error beside it and its own reset. The control is made by make, which
  // returns it, and may add what goes with it.
  function field(c, name, label, what, make) {
    var wrap = el('div', 'lrq-field lrc-field'), lab = el('label', 'lrq-flabel'), err = el('p', 'lrq-ferr');
    var input;
    lab.append(el('code', 'lrq-name', label));
    if (what) lab.append(' ', el('span', 'lrq-type', what));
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
    var change = button('Change', 'lrc-change', 'toggle', s.key);
    change.setAttribute('aria-expanded', 'false');
    change.setAttribute('aria-label', 'Change the ' + s.title.toLowerCase());
    head.append(title, count, change);
    c.cf.secs[s.key] = { head: head, count: count, change: change };
    return head;
  }

  function inputsSection(c, cf, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body'), rows = c.cf.rows;
    body.hidden = true;
    (cf.inputs || []).forEach(function (f) {
      var row = el('div', 'lrc-row'), dt = el('dt', '', f.name), dd = el('dd'), val = el('span', 'lrc-val'), tag = el('span', 'lrc-tag');
      var mark = el('span', 'lrc-edited', 'edited');
      mark.hidden = true;
      dd.append(val, ' ', tag, ' ', mark);
      row.append(dt, dd);
      sum.append(row);
      rows[f.name] = { val: val, mark: mark, tag: tag, source: f.source };
      body.append(field(c, f.name, f.name, f.describe || f.type, function (wrap) {
        if (f.description) wrap.append(el('p', 'lrq-desc', f.description));
        return inputEditor(c, f, wrap);
      }));
    });
    if (!(cf.inputs || []).length) sec.append(el('p', 'lrc-none', 'This looprail takes no inputs.'));
    sec.append(sum, body);
    body.append(resetSection('inputs'));
    c.cf.secs.inputs.body = body;
  }

  function resetSection(key) {
    var b = button('Reset section', 'lrc-resetsec', 'reset-section', key);
    return b;
  }

  function modelsSection(c, cf, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body'), rows = c.cf.rows;
    body.hidden = true;
    (cf.agents || []).forEach(function (a) {
      var name = modelsOf(a.name), row = el('div', 'lrc-row'), dt = el('dt', '', a.name), dd = el('dd'), val = el('span', 'lrc-val');
      var mark = el('span', 'lrc-edited', 'edited');
      mark.hidden = true;
      dd.append(val, ' ', mark);
      row.append(dt, dd);
      sum.append(row);
      rows[name] = { val: val, mark: mark };
      if (a.models.length < 2) {
        var one = el('div', 'lrq-field lrc-field');
        one.append(el('code', 'lrq-name', a.name), ' ', el('span', 'lrq-type', a.models[0] + ' · one model, read-only'));
        body.append(one);
        return;
      }
      body.append(field(c, name, a.name, 'configured models, in order: ' + a.models.join(', '), function (wrap) {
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
        var hint = el('p', 'lrq-hint lrc-hint');
        hint.dataset.part = 'hint';
        wrap.append(how, pin, hint);
        return how;
      }));
    });
    if (!(cf.agents || []).length) sec.append(el('p', 'lrc-none', 'This looprail names no agent with models of its own.'));
    sec.append(sum, body);
    body.append(resetSection('models'));
    c.cf.secs.models.body = body;
  }

  function limitsSection(c, cf, sec) {
    var sum = el('dl', 'lrc-sum'), body = el('div', 'lrc-body'), rows = c.cf.rows;
    body.hidden = true;
    function add(l, name, label, scope) {
      var row = el('div', 'lrc-row'), dt = el('dt', '', label), dd = el('dd'), val = el('span', 'lrc-val'), tag = el('span', 'lrc-tag', scope + ', ' + limitSource(l));
      var mark = el('span', 'lrc-edited', 'edited');
      mark.hidden = true;
      dd.append(val, ' ', tag, ' ', mark);
      row.append(dt, dd);
      sum.append(row);
      rows[name] = { val: val, mark: mark, capped: l.max > 0 };
      body.append(field(c, name, label, scope + ', ' + limitSource(l), function (wrap) {
        var input = /** @type {HTMLInputElement} */ (el('input', 'lrq-input'));
        input.type = 'text';
        input.inputMode = 'numeric';
        input.id = 'lrc-l-' + (++seq);
        input.dataset.field = name;
        input.value = c.cf.values[name] || '';
        input.placeholder = l.max > 0 ? '' : 'no cap';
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

  // sectionsOf is the sections a request shows: all three of a review, the
  // inputs alone of an inputs request.
  function sectionsOf(r) { return only(r) ? SECTIONS.slice(0, 1) : SECTIONS; }

  // fill draws the review of c into body and foot, which live-requests.js
  // made and holds in c.body and c.foot. What was edited stays in c.cf, and
  // the controls are drawn again from it.
  function fill(c, body, foot) {
    var r = c.r, cf = confirmOf(r), first = !c.cf;
    c.body = body;
    c.foot = foot;
    if (first) c.cf = { values: initial(r), initial: initial(r), errs: r.errors || [], errors: {}, open: { inputs: only(r) }, cmdShown: false };
    c.cf.fields = {};
    c.cf.rows = {};
    c.cf.secs = {};
    body.replaceChildren();
    foot.replaceChildren();
    var lead = only(r) ? 'The run waits for these. Start takes what is shown; Change opens the inputs to edit them.'
      : 'Nothing runs until you start. Start takes what is shown; Change opens a section to edit it.';
    body.append(el('p', 'lrq-text lrc-lead', lead));
    sectionsOf(r).forEach(function (s) {
      var sec = el('section', 'lrc-sec');
      sec.dataset.sec = s.key;
      sec.append(sectionHead(c, s));
      if (s.key === 'inputs') inputsSection(c, cf, sec);
      else if (s.key === 'models') modelsSection(c, cf, sec);
      else limitsSection(c, cf, sec);
      body.append(sec);
    });
    var acts = el('div', 'lrq-acts');
    var start = button('Start the run', 'primary lrc-start', 'submit');
    start.setAttribute('form', body.id);
    c.cf.start = start;
    var no = button('Cancel', '');
    no.dataset.lrq = 'cancel';
    acts.append(start, no, button('Copy as command line', 'lrc-copy', 'copy'));
    var cmd = el('pre', 'lrc-cmd');
    cmd.hidden = !c.cf.cmdShown;
    cmd.setAttribute('aria-label', 'The command line');
    c.cf.cmd = cmd;
    var msg = el('p', 'lrq-msg');
    msg.setAttribute('role', 'alert');
    foot.append(cmd, acts, msg);
    Object.keys(c.cf.fields).forEach(function (name) { show(c, name); });
    Object.keys(c.cf.secs).forEach(function (key) { if (c.cf.open[key]) openSection(c, key, true); });
    errors(c, c.cf.errs, false);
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

  // wordsOf is how the summary says the field name now holds.
  function wordsOf(c, name) {
    var cf = confirmOf(c.r), text = c.cf.values[name] || '';
    if (name.indexOf('models.') === 0) {
      var a = (cf.agents || []).filter(function (x) { return modelsOf(x.name) === name; })[0];
      if (!a) return '';
      if (a.models.length < 2) return a.models[0] + ' (one model)';
      return text === '' ? 'Failover: ' + a.models.join(' → ') : 'Pin model: ' + a.models[Number(text)];
    }
    if (name.indexOf('limits.') === 0 || name.indexOf('kinds.') === 0) return text.trim() || 'no cap';
    return text === '' ? '—' : text;
  }

  // refresh makes the summary, the marks and Start say what the fields hold.
  function refresh(c) {
    var counts = { inputs: 0, models: 0, limits: 0 };
    Object.keys(c.cf.rows).forEach(function (name) {
      var row = c.cf.rows[name], f = c.cf.fields[name], now = c.cf.values[name] || '';
      var was = c.cf.initial[name] || '', edited = (name.indexOf('limits.') === 0 || name.indexOf('kinds.') === 0 ? now.trim() !== was : now !== was);
      row.val.textContent = wordsOf(c, name);
      if (row.tag && row.source) row.tag.textContent = sourceWords(row.source);
      row.mark.hidden = !edited;
      if (f) { f.edited.hidden = !edited; f.reset.hidden = !edited; }
      if (edited) counts[sectionOf(name)]++;
    });
    Object.keys(c.cf.secs).forEach(function (key) {
      var n = counts[key];
      c.cf.secs[key].count.textContent = n ? n + ' edited' : '';
    });
    var bad = Object.keys(problems(c)).length > 0 || Object.keys(c.cf.errors).length > 0;
    c.cf.start.setAttribute('aria-disabled', bad ? 'true' : 'false');
    c.cf.start.classList.toggle('is-invalid', bad);
    if (!c.cf.cmd.hidden) c.cf.cmd.textContent = commandOf(c);
  }

  // problems is what is wrong with each field now, by field.
  function problems(c) {
    var cf = confirmOf(c.r), out = {};
    (cf.inputs || []).forEach(function (f) {
      var p = problem(f, c.cf.values[f.name] || '');
      if (p) out[f.name] = p;
    });
    (cf.limits || []).forEach(function (l) { var p = limitProblem(c.cf.values[limitOf(l.key)] || '', l.max > 0); if (p) out[limitOf(l.key)] = p; });
    (cf.kinds || []).forEach(function (l) { var p = limitProblem(c.cf.values[kindOf(l.key)] || '', l.max > 0); if (p) out[kindOf(l.key)] = p; });
    return out;
  }

  function say(c, words) {
    var m = c.foot && c.foot.querySelector('.lrq-msg');
    if (m) m.textContent = words;
  }

  function openSection(c, key, on) {
    var sec = c.cf.secs[key];
    if (!sec) return;
    c.cf.open[key] = on;
    sec.body.hidden = !on;
    sec.change.setAttribute('aria-expanded', on ? 'true' : 'false');
    sec.change.textContent = on ? 'Done' : 'Change';
    c.body.querySelector('[data-sec="' + key + '"]').classList.toggle('is-open', on);
  }

  // errors puts each error beside its field, opening the section that has
  // it, and what names no field in the foot's message. With focus it moves
  // to the first field in error.
  function errors(c, errs, focus) {
    var general = [], first = null;
    c.cf.errs = errs || [];
    c.cf.errors = {};
    Object.keys(c.cf.fields).forEach(function (n) { var f = c.cf.fields[n]; f.err.textContent = ''; f.input.removeAttribute('aria-invalid'); });
    (errs || []).forEach(function (e) {
      var f = e && c.cf.fields[e.field];
      if (f) {
        f.err.textContent = f.err.textContent ? f.err.textContent + ' ' + e.msg : e.msg;
        f.input.setAttribute('aria-invalid', 'true');
        c.cf.errors[e.field] = e.msg;
        openSection(c, sectionOf(e.field), true);
      } else if (e) general.push((e.field ? e.field + ': ' : '') + e.msg);
    });
    Object.keys(c.cf.fields).forEach(function (n) { var f = c.cf.fields[n]; if (!first && f.input.getAttribute('aria-invalid')) first = f.input; });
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

  // start answers what Start posts, or null while a field is wrong.
  function start(c) {
    if (!check(c, true)) return null;
    var cf = confirmOf(c.r), v = c.cf.values;
    if (only(c.r)) {
      var values = {};
      (cf.inputs || []).forEach(function (f) { values[f.name] = v[f.name] || ''; });
      return { values: values };
    }
    var body = { confirm: { start: true, inputs: {}, models: {}, limits: {}, kinds: {} } }, put = body.confirm;
    (cf.inputs || []).forEach(function (f) { put.inputs[f.name] = v[f.name] || ''; });
    (cf.agents || []).forEach(function (a) {
      if (a.models.length < 2) return;
      var row = v[modelsOf(a.name)];
      put.models[a.name] = row === '' || row === undefined ? null : Number(row);
    });
    (cf.limits || []).forEach(function (l) { put.limits[l.key] = v[limitOf(l.key)] || ''; });
    (cf.kinds || []).forEach(function (l) { put.kinds[l.key] = v[kindOf(l.key)] || ''; });
    return body;
  }

  function cancel(c) { return only(c.r) ? { cancel: true } : { confirm: { start: false } }; }

  function copy(c, from) {
    var text = commandOf(c);
    c.cf.cmdShown = true;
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
    if (!name || !c.cf.fields[name]) return;
    if (name.indexOf('models.') === 0) {
      var wrap = input.closest('.lrc-field'), how = /** @type {HTMLSelectElement} */ (wrap.querySelector('[data-part="how"]')), pin = /** @type {HTMLSelectElement} */ (wrap.querySelector('[data-part="pin"]'));
      pin.hidden = how.value !== 'pin';
      if (how.value === 'pin' && !pin.value) pin.value = '0';
      c.cf.values[name] = how.value === 'pin' ? pin.value : '';
    } else {
      c.cf.values[name] = /** @type {HTMLInputElement} */ (input).value;
    }
    delete c.cf.errors[name];
    c.cf.errs = c.cf.errs.filter(function (e) { return !e || e.field !== name; });
    var f = c.cf.fields[name];
    f.err.textContent = '';
    f.input.removeAttribute('aria-invalid');
    refresh(c);
  }

  function resetField(c, name) {
    c.cf.values[name] = c.cf.initial[name] || '';
    show(c, name);
    delete c.cf.errors[name];
    c.cf.errs = c.cf.errs.filter(function (e) { return !e || e.field !== name; });
    var f = c.cf.fields[name];
    if (f) { f.err.textContent = ''; f.input.removeAttribute('aria-invalid'); }
    refresh(c);
  }

  // update takes the request again: the review keeps what was typed and
  // shows the errors the request carries.
  function update(c, r) {
    c.r = r;
    if (c.cf) errors(c, r.errors, false);
  }

  // stateOf is the state of the request whose modal holds t, when it is a
  // review or an inputs request.
  function stateOf(t) {
    var holder = /** @type {HTMLElement} */ (t.closest('[data-lrq-id]'));
    if (!holder || (holder.dataset.kind !== 'confirm' && holder.dataset.kind !== 'inputs') || !finder) return null;
    var c = finder(holder.dataset.lrqId);
    return c && c.cf ? c : null;
  }

  var finder = null;

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null;
    var b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lrc]'));
    if (!b) return;
    var c = stateOf(b);
    if (!c || b.disabled) return;
    e.preventDefault();
    var how = b.dataset.lrc;
    if (how === 'toggle') openSection(c, b.dataset.value, b.getAttribute('aria-expanded') !== 'true');
    else if (how === 'reset') resetField(c, b.dataset.value);
    else if (how === 'reset-section') {
      Object.keys(c.cf.fields).filter(function (n) { return sectionOf(n) === b.dataset.value; }).forEach(function (n) { resetField(c, n); });
    } else if (how === 'copy') copy(c, b);
  });

  function edited(e) {
    var t = e.target instanceof Element ? e.target : null, c = t && stateOf(t);
    if (c) edit(c, /** @type {HTMLElement} */ (t));
  }
  document.addEventListener('input', edited);
  document.addEventListener('change', edited);

  window.looprailConfirm = {
    use: function (find) { finder = find; },
    fill: fill,
    update: update,
    start: start,
    cancel: cancel,
    errors: errors,
    say: say,
    command: commandOf,
    // focusStart puts the keys on Start, so Enter starts the run unchanged.
    focusStart: function (c) { if (c.cf && c.cf.start.isConnected) c.cf.start.focus({ preventScroll: true }); },
  };
})();
