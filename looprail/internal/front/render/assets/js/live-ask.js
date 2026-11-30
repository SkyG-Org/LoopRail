// live-ask.js draws the card of a question a step's agent asks, one whose
// source is agent, in the panel live-requests.js fills. The prompt shows as
// Markdown, built from text so its raw HTML shows as text, an image as its
// alt text, and a link opens only on a click, in a new tab. The answer's
// control is the kind's: Yes and No for confirm, a radio button per option
// for choice and a checkbox per option for multi_choice, each with its label
// and description, the form's fields for form, each with its error, and a
// text box for text, with the question's default filled in. The files the
// question shows are listed by name, an image previewed, and fetched by the
// question's id and index. Add files sends files with the answer, and lists
// them. The run's operator's proposal shows as a suggestion with its
// evidence and Use this answer; nothing is sent without a click. Let the
// agent decide sends the action decline. A form missing a required field
// shows the error on that field and sends nothing; what the run refuses
// shows on the card, which stays open. Every answer goes through
// looprailLive.answer, every file through looprailLive.upload, and clicks
// bind by delegation on document.
window.looprailAsk = (function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return null;
  var seq = 0, stepLink = null;
  var finder = /** @type {(id: string) => any} */ (function () { return null; });

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = /** @type {HTMLButtonElement} */ (el('button', 'btn' + (cls ? ' ' + cls : ''), words));
    b.type = how === 'submit' ? 'submit' : 'button';
    if (how && how !== 'submit') b.dataset.lra = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function is(r) { return !!r && r.kind === 'question' && r.source === 'agent' && !r.elsewhere; }
  function kindOf(r) { return r.question_kind || 'text'; }
  function given(v) { return v !== undefined && v !== null; }
  function optionWords(o) { return o.label || o.id; }

  // prompt is the question's Markdown as elements. looprailMarkdown builds
  // them from text, and every link it makes opens in a new tab, on a click.
  function prompt(r) {
    var source = typeof r.prompt === 'string' && r.prompt ? r.prompt : r.ask || '', box;
    if (window.looprailMarkdown) box = window.looprailMarkdown(source);
    else { box = el('div'); box.append(el('p', '', source)); }
    box.className = 'lra-prompt';
    box.querySelectorAll('a').forEach(function (a) { a.target = '_blank'; a.rel = 'noopener noreferrer'; });
    return box;
  }

  function size(n) {
    if (!(n > 0)) return '';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return Math.round(n / 1024) + ' KB';
    return (n / 1024 / 1024).toFixed(1) + ' MB';
  }

  function attachmentURL(r, i) { return 'content?' + new URLSearchParams({ of: 'attachment', id: r.id, index: String(i) }).toString(); }

  // files lists the files the question shows: an image previewed, each a
  // link that downloads it.
  function files(r) {
    var list = el('ul', 'lra-files');
    list.setAttribute('aria-label', 'Files the agent shows');
    (r.attachments || []).forEach(function (a, i) {
      var li = el('li', 'lra-file'), link = el('a', 'lra-flink', a.label || a.name || 'file ' + (i + 1));
      link.href = attachmentURL(r, i);
      link.setAttribute('download', a.name || '');
      if (a.image) {
        var img = /** @type {HTMLImageElement} */ (el('img', 'lra-preview'));
        img.src = attachmentURL(r, i);
        img.alt = a.label || a.name || '';
        img.loading = 'lazy';
        li.append(img);
      }
      li.append(link);
      var about = [a.label && a.name ? a.name : '', a.type ? a.type.split(';')[0] : '', size(a.size)].filter(Boolean).join(' · ');
      if (about) li.append(el('span', 'lra-fabout', about));
      list.append(li);
    });
    return list;
  }

  // valueWords is a value of the question's kind as a person reads it.
  function valueWords(r, v) {
    var k = kindOf(r), label = function (id) { var o = (r.options || []).filter(function (x) { return x.id === id; })[0]; return o ? optionWords(o) : String(id); };
    if (k === 'confirm') return v === true ? 'Yes' : v === false ? 'No' : String(v);
    if (k === 'choice') return label(v);
    if (k === 'multi_choice') return Array.isArray(v) ? (v.length ? v.map(label).join(', ') : 'None of them') : String(v);
    if (k === 'form' && v && typeof v === 'object') return Object.keys(v).map(function (n) { return n + ': ' + (Array.isArray(v[n]) ? v[n].join(', ') : String(v[n])); }).join('\n');
    return typeof v === 'string' ? v : JSON.stringify(v);
  }

  // proposalBody is what Use this answer posts: the proposal's value, or
  // its text for a text question with none, and its text beside a value.
  function proposalBody(r) {
    var p = r.proposal || {};
    if (given(p.value)) return p.text ? { values: p.value, text: p.text } : { values: p.value };
    return { values: p.text || '' };
  }

  function proposal(r) {
    var p = r.proposal;
    if (!p || (!given(p.value) && !p.text)) return null;
    var box = el('section', 'lra-proposal');
    box.setAttribute('aria-label', 'The operator proposes an answer');
    box.append(el('p', 'lra-plead', 'The run\'s operator proposes'), el('p', 'lra-pvalue', valueWords(r, given(p.value) ? p.value : p.text)));
    if (given(p.value) && p.text) box.append(el('p', 'lra-pnote', p.text));
    if (p.evidence) box.append(el('p', 'lra-pwhy', 'Why: ' + p.evidence));
    box.append(button('Use this answer', '', 'proposal'));
    return box;
  }

  // choiceList is a fieldset of radio buttons or checkboxes, one per option,
  // with the ids in picked checked.
  function choiceList(r, type, picked) {
    var set = el('fieldset', 'lra-choices'), name = 'lra-' + (++seq);
    set.append(el('legend', 'lrq-label', type === 'radio' ? 'Pick one' : 'Pick any'));
    (r.options || []).forEach(function (o) {
      var id = name + '-' + set.children.length, lab = el('label', 'lra-opt'), box = /** @type {HTMLInputElement} */ (el('input'));
      box.type = type;
      box.name = name;
      box.value = o.id;
      box.id = id;
      box.checked = picked.indexOf(o.id) >= 0;
      var words = el('span', 'lra-otext');
      words.append(el('span', 'lra-olabel', optionWords(o)));
      if (o.description) words.append(el('span', 'lra-odesc', o.description));
      lab.htmlFor = id;
      lab.append(box, words);
      set.append(lab);
    });
    return set;
  }

  // formField draws one field of a form question, by its type, with its
  // default, or the question's, filled in.
  function formField(f, value, holder) {
    var id = 'lra-in-' + (++seq), wrap = el('div', 'lrq-field'), lab = el('label', 'lrq-flabel'), input;
    wrap.dataset.field = f.name;
    lab.append(el('span', 'lrq-name', f.title || f.name));
    if (f.title) lab.append(' ', el('code', 'lrq-type', f.name));
    if (f.required) lab.append(' ', el('span', 'lrq-req', 'required'));
    wrap.append(lab);
    if (f.description) wrap.append(el('p', 'lrq-desc', f.description));
    if (f.type === 'array' && (f.enum || []).length) {
      input = el('div', 'lra-checks');
      input.setAttribute('role', 'group');
      var picked = Array.isArray(value) ? value : [];
      f.enum.forEach(function (v, i) {
        var o = el('label', 'lra-opt'), box = /** @type {HTMLInputElement} */ (el('input'));
        box.type = 'checkbox';
        box.value = v;
        box.id = id + '-' + i;
        box.checked = picked.indexOf(v) >= 0;
        o.htmlFor = box.id;
        o.append(box, el('span', 'lra-olabel', v));
        input.append(o);
      });
      lab.htmlFor = '';
      lab.id = id + '-l';
      input.setAttribute('aria-labelledby', lab.id);
    } else if ((f.enum || []).length || f.type === 'boolean') {
      input = el('select', 'lrq-input');
      var none = el('option', '', 'Choose a value');
      none.value = '';
      input.append(none);
      var values = f.type === 'boolean' ? [['true', 'Yes'], ['false', 'No']] : f.enum.map(function (v) { return [v, v]; });
      values.forEach(function (v) { var o = el('option', '', v[1]); o.value = v[0]; input.append(o); });
      input.value = given(value) ? String(value) : '';
    } else {
      input = el('input', 'lrq-input');
      input.type = 'text';
      if (f.type === 'integer') input.inputMode = 'numeric';
      if (f.type === 'number') input.inputMode = 'decimal';
      input.value = given(value) ? String(value) : '';
    }
    if (input.tagName !== 'DIV') { input.id = id; lab.htmlFor = id; }
    input.name = f.name;
    if (f.required) input.setAttribute('aria-required', 'true');
    var err = el('p', 'lrq-ferr');
    err.id = id + '-e';
    input.setAttribute('aria-describedby', err.id);
    wrap.append(input, err);
    holder.append(wrap);
    return { f: f, input: input, err: err };
  }

  // valueOf reads a form field: a list of the boxes checked, true or false,
  // or the text typed, which the server reads by the field's type;
  // undefined when it is left empty.
  function valueOf(x) {
    var f = x.f, input = x.input;
    if (input.tagName === 'DIV') {
      var picked = Array.from(input.querySelectorAll('input:checked')).map(function (b) { return b.value; });
      return picked.length ? picked : undefined;
    }
    if (f.type === 'boolean') return input.value === 'true' ? true : input.value === 'false' ? false : undefined;
    var v = input.value;
    if (f.type !== 'string' && !v.trim()) return undefined;
    return v === '' ? undefined : v;
  }

  // fill draws the card c of an agent's question.
  function fill(c) {
    var r = c.r, e = c.el, k = kindOf(r), def = r.default, acts = el('div', 'lrq-acts');
    c.fields = null;
    c.ask = { kind: k };
    e.replaceChildren();
    e.className = 'lrq lrq-question lrq-agent';
    e.append(stepLink ? stepLink(r, 'asks') : el('p', 'lrq-from', 'An agent asks'), prompt(r));
    if ((r.attachments || []).length) e.append(files(r));
    var p = proposal(r);
    if (p) e.append(p);
    var body = el('div', 'lra-answer');
    if (k === 'confirm') {
      var yes = button('Yes', def === true ? 'primary' : '', 'confirm', true), no = button('No', def === false ? 'primary' : '', 'confirm', false);
      acts.append(yes, no);
    } else if (k === 'choice') {
      body.append(choiceList(r, 'radio', given(def) ? [def] : []));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'multi_choice') {
      body.append(choiceList(r, 'checkbox', Array.isArray(def) ? def : []));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'form') {
      var values = def && typeof def === 'object' ? def : {};
      c.fields = (r.form || []).map(function (f) { return formField(f, given(values[f.name]) ? values[f.name] : f.default, body); });
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else {
      var id = 'lra-box-' + (++seq), lab = el('label', 'lrq-label', 'Your answer'), ta = /** @type {HTMLTextAreaElement} */ (el('textarea', 'lrq-box lra-text'));
      ta.id = id;
      ta.rows = 3;
      lab.htmlFor = id;
      if (typeof def === 'string') ta.value = def;
      body.append(lab, ta);
      acts.append(button('Send the answer', 'primary', 'submit'));
    }
    if (body.children.length) e.append(body);
    e.append(uploads(c));
    acts.append(button('Let the agent decide', '', 'decline'));
    var msg = el('p', 'lrq-msg');
    msg.setAttribute('role', 'alert');
    e.append(acts, msg);
    if (r.errors) showErrors(c, r.errors, false);
    if (c.busy) busy(c, true);
  }

  // uploads is Add files and the names of the files the answer gives.
  function uploads(c) {
    var box = el('div', 'lra-uploads'), id = 'lra-up-' + (++seq), lab = el('label', 'btn lra-add', 'Add files'), input = /** @type {HTMLInputElement} */ (el('input', 'lra-upin'));
    input.type = 'file';
    input.multiple = true;
    input.id = id;
    lab.htmlFor = id;
    box.append(input, lab, el('ul', 'lra-sent'));
    paintUploads(c, box);
    return box;
  }

  function paintUploads(c, box) {
    var list = (box || c.el).querySelector('.lra-sent'), names = c.uploads || c.r.uploads || [];
    if (!list) return;
    list.replaceChildren.apply(list, names.map(function (n) { return el('li', '', n); }));
    list.setAttribute('aria-label', names.length ? 'Files sent with the answer' : '');
    list.hidden = !names.length;
  }

  function say(c, words) { var m = c.el.querySelector('.lrq-msg'); if (m) m.textContent = words; }

  function busy(c, on) {
    c.busy = on;
    if (on) c.el.setAttribute('aria-busy', 'true'); else c.el.removeAttribute('aria-busy');
    c.el.querySelectorAll('button, input[type="file"]').forEach(function (b) { b.disabled = on; });
  }

  // showErrors puts each error under its form field, and what names no
  // field in the card's message. With focus it moves to the first field in
  // error.
  function showErrors(c, errs, focus) {
    var general = [], first = null, byName = new Map();
    (c.fields || []).forEach(function (x) { x.err.textContent = ''; x.input.removeAttribute('aria-invalid'); byName.set(x.f.name, x); });
    (errs || []).forEach(function (e) {
      var x = e && byName.get(e.field);
      if (x) { x.err.textContent = x.err.textContent ? x.err.textContent + ' ' + e.msg : e.msg; x.input.setAttribute('aria-invalid', 'true'); if (!first) first = x.input; }
      else if (e) general.push(e.msg);
    });
    say(c, general.join('\n'));
    if (focus && first) (first.tagName === 'DIV' ? first.querySelector('input') : first).focus();
  }

  // post sends an answer. The buttons stay disabled until the question
  // closes, or until the server refuses the answer, whose reason shows.
  function post(c, body, from) {
    if (c.busy) return;
    busy(c, true);
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (!c.alive()) return;
      if (res.status >= 200 && res.status < 300) return;
      busy(c, false);
      var b = res.body || {};
      if (Array.isArray(b.errors) && b.errors.length) { showErrors(c, b.errors, true); return; }
      say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (from && from.isConnected && document.activeElement === document.body) from.focus();
    });
  }

  // submit sends the answer the card's control holds, in the kind's shape.
  // A form missing a required field, or a choice with none picked and no
  // default, sends nothing and says why.
  function submit(c) {
    var r = c.r, k = kindOf(r), from = c.el.querySelector('button[type="submit"]');
    if (k === 'choice') {
      var picked = c.el.querySelector('.lra-choices input:checked');
      if (!picked && !given(r.default)) { say(c, 'Pick an option first.'); return; }
      post(c, { values: picked ? picked.value : '' }, from);
    } else if (k === 'multi_choice') {
      post(c, { values: Array.from(c.el.querySelectorAll('.lra-choices input:checked')).map(function (b) { return b.value; }) }, from);
    } else if (k === 'form') {
      var values = {}, errs = [];
      (c.fields || []).forEach(function (x) {
        var v = valueOf(x);
        if (v !== undefined) values[x.f.name] = v;
        else if (x.f.required) errs.push({ field: x.f.name, msg: 'is required' });
      });
      if (errs.length) { showErrors(c, errs, true); return; }
      showErrors(c, [], false);
      post(c, { values: values }, from);
    } else if (k === 'text') {
      var ta = /** @type {HTMLTextAreaElement} */ (c.el.querySelector('textarea.lra-text')), text = ta ? ta.value : '';
      if (!text.trim() && !given(r.default)) { say(c, 'Write an answer first, or let the agent decide.'); return; }
      post(c, { values: text }, from);
    }
  }

  // sendFiles uploads each file picked, one after another, and lists what
  // the answer gives once each is stored.
  function sendFiles(c, input) {
    var picked = Array.from(input.files || []);
    input.value = '';
    if (!picked.length || c.busy) return;
    busy(c, true);
    say(c, 'Sending ' + picked.length + (picked.length === 1 ? ' file…' : ' files…'));
    var errors = [];
    picked.reduce(function (done, f) {
      return done.then(function () {
        return live.upload(c.r.id, f).then(function (res) {
          var b = res.body || {};
          if (res.status >= 200 && res.status < 300) c.uploads = Array.isArray(b.files) ? b.files : (c.uploads || c.r.uploads || []).concat(f.name);
          else errors.push(b.error || f.name + ' was refused (' + res.status + ').');
        });
      });
    }, Promise.resolve()).then(function () {
      if (!c.alive()) return;
      busy(c, false);
      paintUploads(c);
      say(c, errors.join('\n'));
    });
  }

  // sameShape says the request r asks what the card c draws, so taking it
  // again keeps what the person entered.
  function shape(r) { return JSON.stringify([r.prompt, r.ask, r.question_kind, r.options, r.form, r.default, r.attachments]); }

  // update takes the question again: the proposal, the files sent and the
  // errors change in place, and anything else draws the card again.
  function update(c, r) {
    var before = c.r;
    c.r = r;
    if (shape(before) !== shape(r)) { fill(c); return; }
    if (JSON.stringify(before.proposal || null) !== JSON.stringify(r.proposal || null)) {
      var old = c.el.querySelector('.lra-proposal'), p = proposal(r);
      if (old && p) old.replaceWith(p);
      else if (old) old.remove();
      else if (p) { var at = c.el.querySelector('.lra-files') || c.el.querySelector('.lra-prompt'); at.after(p); }
      if (c.busy) busy(c, true);
    }
    if (r.uploads) c.uploads = r.uploads;
    paintUploads(c);
    if (r.errors) showErrors(c, r.errors, false);
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null, b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lra]'));
    if (!b) return;
    var holder = /** @type {HTMLElement} */ (b.closest('[data-lrq-id]')), c = holder && finder(holder.dataset.lrqId);
    if (!c || b.disabled || !is(c.r)) return;
    e.preventDefault();
    if (b.dataset.lra === 'confirm') post(c, { values: b.dataset.value === 'true' }, b);
    else if (b.dataset.lra === 'decline') post(c, { action: 'decline' }, b);
    else if (b.dataset.lra === 'proposal') post(c, proposalBody(c.r), b);
  });

  document.addEventListener('change', function (e) {
    var input = e.target instanceof HTMLInputElement && e.target.type === 'file' ? e.target : null;
    if (!input || !input.classList.contains('lra-upin')) return;
    var holder = /** @type {HTMLElement} */ (input.closest('[data-lrq-id]')), c = holder && finder(holder.dataset.lrqId);
    if (c && is(c.r)) sendFiles(c, input);
  });

  return {
    is: is,
    fill: fill,
    update: update,
    submit: submit,
    // use gives the card of a request by its id, as live-requests.js keeps
    // it, and the link to the step a request comes from.
    use: function (find, link) { finder = find; stepLink = link; }
  };
})();
