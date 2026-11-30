// live-ask.js draws a question a step's agent asks, one whose source is
// agent, in the request modal that live-requests.js makes and mounts: the
// parts it draws for a request c, c.view, are its head (the title, whose id
// names the dialog, and the close button, through
// window.looprailRequests.head, read at fill time, never as this script
// loads), its body and its foot. The body holds the prompt as Markdown,
// built from text so its raw HTML shows as text, an image as its alt text,
// and a link opens only on a click, in a new tab; the files the question
// shows, listed by name, an image previewed, and fetched by the question's
// id and index; the run's operator's proposal, as a suggestion with its
// evidence and Use this answer, so nothing is sent without a click; the
// answer's control, the kind's: a radio button per option for choice and a
// checkbox per option for multi_choice, each with its label and
// description, the form's fields for form, each with its error, and a text
// box for text, with the question's default filled in; and Add files,
// which sends files with the answer and lists them. The foot holds Yes and
// No for confirm, else Send the answer, and Let the agent decide, which
// sends the action decline. Focus lands on the first control of the answer
// in the body; a yes-or-no question has none, so focus lands on the button
// its default names, else on the modal's close button. Ctrl or Cmd with
// Enter in the body sends the answer, and so does Enter in a line of text
// of the answer, such as a form's field. A form missing a required field
// shows the error on that field and sends nothing. While an answer is in
// flight the modal is busy the shell's way; once the run took it
// live-requests.js moves on, and a refusal shows in the modal, which stays
// open. What was picked or typed, and the errors that show, stay by
// request id while the page is open: across a close, a reopen and a redraw.
// Every answer goes through looprailLive.answer, every file through
// looprailLive.upload, and clicks bind by delegation on document. It is
// window.looprailAsk:
//
//   is(r)          Whether r is a question a step's agent asks, to answer
//                  on this page.
//   fill(c)        Draws c.view for the request c.r.
//   update(c, r)   Takes the question again: the proposal, the files sent
//                  and the errors change in place, and anything else draws
//                  the parts again, with what was entered kept.
//   submit(c)      Sends the answer the control holds.
//   first(c)       Where focus lands when the modal opens.
//   key(c, e)      Hears a key pressed in the modal first.
//   use(find)      find(id) gives the request c by its id.
window.looprailAsk = (function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return null;
  var seq = 0;
  var finder = /** @type {(id: string) => any} */ (function () { return null; });
  // kept holds, by request id, what was entered, and the errors and the
  // message that show: { entered, errors, msg }.
  var kept = {};

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  // button makes a button of the parts; one that answers carries
  // data-answer, which the shell disables while the answer is in flight.
  function button(words, cls, how, value) {
    var b = /** @type {HTMLButtonElement} */ (el('button', 'btn' + (cls ? ' ' + cls : ''), words));
    b.type = 'button';
    if (how) b.dataset.lra = how;
    b.dataset.answer = '';
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function is(r) { return !!r && r.kind === 'question' && r.source === 'agent' && !r.elsewhere; }
  function kindOf(r) { return r.question_kind || 'text'; }
  function given(v) { return v !== undefined && v !== null; }
  function optionWords(o) { return o.label || o.id; }
  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }
  function keptOf(id) { return kept[id] || (kept[id] = { entered: null, errors: null, msg: '' }); }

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

  function checked(root) { return Array.from(root.querySelectorAll('input:checked')).map(function (b) { return /** @type {HTMLInputElement} */ (b).value; }); }

  // valueOf reads a form field: a list of the boxes checked, true or false,
  // or the text typed, which the server reads by the field's type;
  // undefined when it is left empty.
  function valueOf(x) {
    var f = x.f, input = x.input;
    if (input.tagName === 'DIV') {
      var picked = checked(input);
      return picked.length ? picked : undefined;
    }
    if (f.type === 'boolean') return input.value === 'true' ? true : input.value === 'false' ? false : undefined;
    var v = input.value;
    if (f.type !== 'string' && !v.trim()) return undefined;
    return v === '' ? undefined : v;
  }

  // entered is what the control holds now, to draw it again as it was.
  function entered(c) {
    var k = kindOf(c.r), body = c.view.body;
    if (k === 'choice') { var p = /** @type {HTMLInputElement} */ (body.querySelector('.lra-choices input:checked')); return p ? p.value : null; }
    if (k === 'multi_choice') return checked(body.querySelector('.lra-choices') || body);
    if (k === 'form') {
      var o = {};
      (c.fields || []).forEach(function (x) { o[x.f.name] = x.input.tagName === 'DIV' ? checked(x.input) : x.input.value; });
      return o;
    }
    if (k === 'text') { var ta = /** @type {HTMLTextAreaElement} */ (body.querySelector('textarea.lra-text')); return ta ? ta.value : null; }
    return null;
  }

  // restore puts back in the control what was entered, where it still fits.
  function restore(c, v) {
    var k = kindOf(c.r), body = c.view.body;
    if (v === null || v === undefined) return;
    if (k === 'choice' || k === 'multi_choice') {
      var want = Array.isArray(v) ? v : [v];
      body.querySelectorAll('.lra-choices input').forEach(function (/** @type {HTMLInputElement} */ b) { b.checked = want.indexOf(b.value) >= 0; });
    } else if (k === 'form' && typeof v === 'object') {
      (c.fields || []).forEach(function (x) {
        var w = v[x.f.name];
        if (w === undefined) return;
        if (x.input.tagName === 'DIV') x.input.querySelectorAll('input').forEach(function (/** @type {HTMLInputElement} */ b) { b.checked = Array.isArray(w) && w.indexOf(b.value) >= 0; });
        else x.input.value = String(w);
      });
    } else if (k === 'text') {
      var ta = /** @type {HTMLTextAreaElement} */ (body.querySelector('textarea.lra-text'));
      if (ta) ta.value = String(v);
    }
  }

  // fill draws the parts of c, whose request is c.r, in c.view.
  function fill(c) {
    var r = c.r, k = kindOf(r), def = r.default, acts = el('div', 'lrq-acts lrc-acts'), R = window.looprailRequests;
    var v = c.view || (c.view = { head: el('div', 'lrc-vhead'), body: el('div', 'lrc-vbody lra-vbody'), foot: el('div', 'lrc-vfoot') });
    [v.head, v.body, v.foot].forEach(function (p) { p.replaceChildren(); p.dataset.lrqId = r.id; });
    c.fields = null;
    c.yes = c.no = null;
    v.head.append(R.head(r, [el('code', '', nameOf(r)), ' asks'], ['Its agent asks, and the run waits for your answer.']));
    v.body.append(prompt(r));
    if ((r.attachments || []).length) v.body.append(files(r));
    var p = proposal(r);
    if (p) v.body.append(p);
    var answer = el('div', 'lra-answer');
    if (k === 'confirm') {
      c.yes = button('Yes', def === true ? 'primary' : '', 'confirm', true);
      c.no = button('No', def === false ? 'primary' : '', 'confirm', false);
      acts.append(c.yes, c.no);
    } else if (k === 'choice') {
      answer.append(choiceList(r, 'radio', given(def) ? [def] : []));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'multi_choice') {
      answer.append(choiceList(r, 'checkbox', Array.isArray(def) ? def : []));
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (k === 'form') {
      var values = def && typeof def === 'object' ? def : {};
      c.fields = (r.form || []).map(function (f) { return formField(f, given(values[f.name]) ? values[f.name] : f.default, answer); });
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else {
      var id = 'lra-box-' + (++seq), lab = el('label', 'lrq-label', 'Your answer'), ta = /** @type {HTMLTextAreaElement} */ (el('textarea', 'lrq-box lra-text'));
      ta.id = id;
      ta.rows = 3;
      lab.htmlFor = id;
      if (typeof def === 'string') ta.value = def;
      answer.append(lab, ta);
      acts.append(button('Send the answer', 'primary', 'submit'));
    }
    if (answer.children.length) v.body.append(answer);
    v.body.append(uploads(c));
    acts.append(button('Let the agent decide', '', 'decline'));
    c.msg = el('p', 'lrq-msg');
    c.msg.setAttribute('role', 'alert');
    v.foot.append(c.msg, acts);
    var k2 = keptOf(r.id), msg = k2.msg;
    restore(c, k2.entered);
    showErrors(c, r.errors || k2.errors || [], false);
    if (msg) say(c, msg);
  }

  // uploads is Add files and the names of the files the answer gives.
  function uploads(c) {
    var box = el('div', 'lra-uploads'), id = 'lra-up-' + (++seq), lab = el('label', 'btn lra-add', 'Add files'), input = /** @type {HTMLInputElement} */ (el('input', 'lra-upin'));
    input.type = 'file';
    input.multiple = true;
    input.id = id;
    input.dataset.answer = '';
    lab.htmlFor = id;
    box.append(input, lab, el('ul', 'lra-sent'));
    paintUploads(c, box);
    return box;
  }

  function paintUploads(c, box) {
    var list = (box || c.view.body).querySelector('.lra-sent'), names = c.uploads || c.r.uploads || [];
    if (!list) return;
    list.replaceChildren.apply(list, names.map(function (n) { return el('li', '', n); }));
    list.setAttribute('aria-label', names.length ? 'Files sent with the answer' : '');
    list.hidden = !names.length;
  }

  // say shows words in the foot's message, and keeps them for the request.
  function say(c, words) {
    if (c.msg) c.msg.textContent = words;
    keptOf(c.r.id).msg = words;
  }

  function busy(c, on) {
    c.busy = on;
    if (c.shows()) c.modal.busy(on);
    c.busyChanged();
  }

  // showErrors puts each error under its form field, and what names no
  // field in the foot's message, and keeps them for the request. With focus
  // it moves to the first field in error.
  function showErrors(c, errs, focus) {
    var general = [], first = null, byName = new Map();
    (c.fields || []).forEach(function (x) { x.err.textContent = ''; x.input.removeAttribute('aria-invalid'); byName.set(x.f.name, x); });
    (errs || []).forEach(function (e) {
      var x = e && byName.get(e.field);
      if (x) { x.err.textContent = x.err.textContent ? x.err.textContent + ' ' + e.msg : e.msg; x.input.setAttribute('aria-invalid', 'true'); if (!first) first = x.input; }
      else if (e) general.push(e.msg);
    });
    keptOf(c.r.id).errors = errs && errs.length ? errs : null;
    say(c, general.join('\n'));
    if (focus && first) (first.tagName === 'DIV' ? first.querySelector('input') : first).focus();
  }

  // post sends an answer, what as the toast says it. The modal is busy
  // until the run takes it; a refusal gives the buttons back and shows its
  // reason, which stays for the request.
  function post(c, body, what) {
    if (c.busy) return;
    busy(c, true);
    c.posting = true;
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (res.status >= 200 && res.status < 300) { delete kept[c.r.id]; c.sent(what); return; }
      c.posting = false;
      if (!c.alive()) return;
      busy(c, false);
      var b = res.body || {};
      if (Array.isArray(b.errors) && b.errors.length) showErrors(c, b.errors, c.shows());
      else say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (!c.shows()) return;
      var a = document.activeElement;
      if (!c.modal.sheet.contains(a) || a.closest('.lrc-x')) { var f = first(c); if (f) f.focus({ preventScroll: true }); }
    });
  }

  // submit sends the answer the control holds, in the kind's shape. A form
  // missing a required field, or a choice with none picked and no default,
  // sends nothing and says why.
  function submit(c) {
    var r = c.r, k = kindOf(r), body = c.view.body;
    if (k === 'choice') {
      var picked = /** @type {HTMLInputElement} */ (body.querySelector('.lra-choices input:checked'));
      if (!picked && !given(r.default)) { say(c, 'Pick an option first.'); return; }
      post(c, { values: picked ? picked.value : '' }, 'your answer');
    } else if (k === 'multi_choice') {
      post(c, { values: checked(body.querySelector('.lra-choices') || body) }, 'your answer');
    } else if (k === 'form') {
      var values = {}, errs = [];
      (c.fields || []).forEach(function (x) {
        var v = valueOf(x);
        if (v !== undefined) values[x.f.name] = v;
        else if (x.f.required) errs.push({ field: x.f.name, msg: 'is required' });
      });
      if (errs.length) { showErrors(c, errs, true); return; }
      showErrors(c, [], false);
      post(c, { values: values }, 'your answer');
    } else if (k === 'text') {
      var ta = /** @type {HTMLTextAreaElement} */ (body.querySelector('textarea.lra-text')), text = ta ? ta.value : '';
      if (!text.trim() && !given(r.default)) { say(c, 'Write an answer first, or let the agent decide.'); return; }
      post(c, { values: text }, 'your answer');
    }
  }

  // first is the first control of the answer in the body, or for a
  // yes-or-no question the button its default names; null leaves focus to
  // the shell, which puts it on the close button.
  function first(c) {
    if (!c.view || c.busy) return null;
    if (kindOf(c.r) === 'confirm') return c.r.default === true ? c.yes : c.r.default === false ? c.no : null;
    return c.view.body.querySelector('.lra-answer :is(input, select, textarea):not([disabled])');
  }

  // key sends the answer on Ctrl or Cmd with Enter in the body, and on a
  // plain Enter in a line of text of the answer, such as a form's field.
  function key(c, e) {
    if (e.key !== 'Enter' || e.isComposing || kindOf(c.r) === 'confirm') return false;
    if (!(e.target instanceof Element) || !c.view.body.contains(e.target)) return false;
    var line = e.target instanceof HTMLInputElement && e.target.type === 'text' && !!e.target.closest('.lra-answer');
    if (!(e.ctrlKey || e.metaKey) && !(line && !e.altKey && !e.shiftKey)) return false;
    e.preventDefault();
    if (!c.busy) submit(c);
    return true;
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

  // shape says what the parts draw, so taking the request again with the
  // same shape keeps the controls as they are.
  function shape(r) { return JSON.stringify([r.prompt, r.ask, r.step, r.item, r.question_kind, r.options, r.form, r.default, r.attachments]); }

  function update(c, r) {
    var before = c.r;
    c.r = r;
    if (shape(before) !== shape(r)) {
      keptOf(r.id).entered = entered(c);
      fill(c);
      if (c.busy && c.shows()) c.modal.busy(true);
      return;
    }
    if (JSON.stringify(before.proposal || null) !== JSON.stringify(r.proposal || null)) {
      var body = c.view.body, old = body.querySelector('.lra-proposal'), p = proposal(r);
      if (old && p) old.replaceWith(p);
      else if (old) old.remove();
      else if (p) (body.querySelector('.lra-files') || body.querySelector('.lra-prompt')).after(p);
      if (c.busy && c.shows()) c.modal.busy(true);
    }
    if (r.uploads) c.uploads = r.uploads;
    paintUploads(c);
    if (r.errors) showErrors(c, r.errors, false);
  }

  function reqOf(t) {
    var holder = /** @type {HTMLElement} */ (t.closest('[data-lrq-id]')), c = holder && finder(holder.dataset.lrqId);
    return c && c.view && is(c.r) ? c : null;
  }

  document.addEventListener('click', function (e) {
    var t = e.target instanceof Element ? e.target : null, b = /** @type {HTMLButtonElement} */ (t && t.closest('[data-lra]'));
    var c = b && reqOf(b);
    if (!c || b.disabled) return;
    e.preventDefault();
    var how = b.dataset.lra;
    if (how === 'confirm') post(c, { values: b.dataset.value === 'true' }, b.textContent);
    else if (how === 'decline') post(c, { action: 'decline' }, 'Let the agent decide');
    else if (how === 'proposal') post(c, proposalBody(c.r), 'the operator\'s answer');
    else if (how === 'submit') submit(c);
  });

  // What is picked or typed stays for the request, and a file picked is
  // sent.
  function edited(e) {
    var t = e.target instanceof Element ? e.target : null, c = t && reqOf(t);
    if (!c) return;
    if (t instanceof HTMLInputElement && t.type === 'file') { if (e.type === 'change' && t.classList.contains('lra-upin')) sendFiles(c, t); return; }
    keptOf(c.r.id).entered = entered(c);
  }
  document.addEventListener('input', edited);
  document.addEventListener('change', edited);

  return {
    is: is,
    fill: fill,
    update: update,
    submit: submit,
    first: first,
    key: key,
    use: function (find) { finder = find; }
  };
})();
