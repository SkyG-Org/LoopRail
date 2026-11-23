// live-requests.js lets the live V2 page answer the run. It fills
// #requests with a card per open request, in the order they arrived: the
// inputs form, a step's question, a checkpoint to continue from, or a run
// to proceed with. A question that carries a failure or choices is a
// failure: its card offers the choices, and Answer the failure opens the
// failure modal, as does looprail-answer for its path; looprail-answer for
// the path of any other request brings its card into view. A question
// marked elsewhere, as status --web shows one, is drawn with no way to
// answer it: it is answered where the run was started. Once the run's
// operator investigated a failure, its card and modal show the operator's
// response, marked as the operator's, with the recommended answer marked
// on its choice, and a fix step's command or brief in a field a person may
// edit: Fix posts the fix action, with the field's text when it was
// edited. An investigation a person stopped shows only that it was
// stopped. Every answer goes through looprailLive.answer, and clicks bind
// by delegation on document.
(function () {
  'use strict';
  var live = window.looprailLive;
  if (!live) return;
  var cards = new Map(), seq = 0;
  var box = null, heading = null, list = null;
  var ov = null, sheet = null, failing = null, opener = null, inerted = [];

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined && words !== null) e.textContent = words;
    return e;
  }

  function button(words, cls, how, value) {
    var b = el('button', 'btn' + (cls ? ' ' + cls : ''), words);
    b.type = how === 'submit' ? 'submit' : 'button';
    if (how && how !== 'submit') b.dataset.lrq = how;
    if (value !== undefined) b.dataset.value = String(value);
    return b;
  }

  function nameOf(r) { return (r.step || '') + (r.item !== undefined && r.item !== null ? '[' + r.item + ']' : ''); }

  function cardOf(path) {
    if (!path) return null;
    var esc = window.CSS && CSS.escape ? CSS.escape(path) : path.replace(/"/g, '\\"');
    return document.querySelector('article.card[id][data-path="' + esc + '"]');
  }

  // stepLink names the step a request comes from, as a link that opens it.
  function stepLink(r, said) {
    var card = cardOf(r.path), a;
    if (card) { a = el('a', 'lrq-step', nameOf(r)); a.href = '#' + card.id; }
    else a = el('code', 'lrq-step', nameOf(r));
    var p = el('p', 'lrq-from');
    p.append(a, ' ' + said);
    return p;
  }

  // A failure is a question that carries its failure or its choices; the
  // wording of ask never decides it.
  function isFailure(r) { return r.kind === 'question' && (!!r.failure || Array.isArray(r.choices)); }
  function answerable(r) { return !r.elsewhere; }

  function failureText(r) {
    if (r.failure && typeof r.failure.error === 'string' && r.failure.error) return r.failure.error;
    return r.ask || '';
  }

  // choicesOf is what a failure offers: each usable choice of the request,
  // posted as its action, or Continue and Stop the run, posted as the text
  // the question takes. A choice that is not a non-empty string is left out.
  var choiceLabels = { retry: 'Retry Step', skip: 'Skip', stop: 'Stop', feedback: 'Feedback', ask: 'Ask', fix: 'Fix' };
  function choicesOf(r) {
    var offered = Array.isArray(r.choices) ? r.choices.filter(function (c) { return typeof c === 'string' && c !== ''; }) : [];
    if (!offered.length) return [{ how: 'say', value: 'continue', label: 'Continue' }, { how: 'say', value: 'stop', label: 'Stop the run' }];
    return offered.map(function (c) {
      return { how: 'action', value: c, label: choiceLabels[c] || c.charAt(0).toUpperCase() + c.slice(1) };
    });
  }

  // Feedback and Ask send the box's text to the agent that did the work;
  // every other choice sends none.
  function takesText(action) { return action === 'feedback' || action === 'ask'; }

  function textBox(label, holder) {
    var id = 'lrq-box-' + (++seq), lab = el('label', 'lrq-label', label), ta = el('textarea', 'lrq-box');
    ta.id = id;
    ta.rows = 3;
    lab.htmlFor = id;
    holder.append(lab, ta);
    return ta;
  }

  // responseOf is the operator's response to a failure, null before it
  // investigated or with no operator.
  function responseOf(r) { var o = r.failure && r.failure.operator; return o && typeof o === 'object' ? o : null; }
  function recommended(r) { var o = responseOf(r); return o && o.recommended && o.recommended.choice || ''; }

  function choiceButtons(r, acts, holder) {
    var choices = choicesOf(r), best = recommended(r);
    if (choices.some(function (c) { return c.how === 'action' && takesText(c.value); })) {
      textBox('To the agent that did the work: Feedback runs the step again with it, Ask gets its reply here', holder);
    }
    choices.forEach(function (c, i) {
      var b = button(c.label, i === 0 && !acts.children.length ? 'primary' : '', c.how, c.value);
      if (best && c.how === 'action' && c.value === best) {
        b.classList.add('is-recommended');
        b.title = 'The operator recommends this answer';
        b.append(el('span', 'lrq-rec', 'recommended'));
      }
      acts.append(b);
    });
  }

  // fixText is what the operator's fix step runs: its commands, a line
  // each, or its brief.
  function fixText(fix) { return Array.isArray(fix.commands) && fix.commands.length ? fix.commands.join('\n') : String(fix.brief || ''); }

  function bullets(items) {
    var ul = el('ul', 'lrq-oplist');
    items.forEach(function (t) { ul.append(el('li', '', t)); });
    return ul;
  }

  // operatorPanel adds the operator's response to a failure to holder, its
  // fix in a field when edit is set and as text otherwise.
  function operatorPanel(holder, r, edit) {
    var o = responseOf(r);
    if (!o) return;
    if (o.verdict === 'stopped') {
      var quiet = el('p', 'lrq-opstopped');
      quiet.append(el('span', 'op-mark', 'operator'), ' stopped by you');
      holder.append(quiet);
      return;
    }
    var p = el('section', 'lrq-op'), gave = o.verdict === 'give_up';
    p.setAttribute('aria-label', 'The operator\'s response');
    var by = el('p', 'lrq-opby');
    by.append(el('span', 'op-mark', 'operator'), gave ? ' looked into it and found no answer' : ' looked into it');
    p.append(by);
    function part(title, text) { if (text) p.append(el('h4', '', title), el('p', 'lrq-optext', text)); }
    function many(title, items) { if (Array.isArray(items) && items.length) p.append(el('h4', '', title), bullets(items.map(String))); }
    part('What happened', o.what_happened);
    part('Likely cause' + (o.confidence ? ', ' + o.confidence + ' confidence' : ''), o.likely_cause);
    many('Looked at', o.looked_at);
    many('Ruled out', o.ruled_out);
    if (o.recommended && o.recommended.choice) {
      var rec = el('p', 'lrq-optext lrq-oprec');
      rec.append(el('strong', '', o.recommended.choice), o.recommended.text ? ': ' + o.recommended.text : '');
      p.append(el('h4', '', 'Recommended answer'), rec);
      if (o.recommended.evidence) p.append(el('p', 'lrq-meta', 'Evidence: ' + o.recommended.evidence));
    }
    if (o.fix) {
      var what = o.fix.kind === 'agent' ? 'brief' : 'command';
      p.append(el('h4', '', 'Fix step fix-' + o.fix.number + (o.fix.description ? ': ' + o.fix.description : '')));
      if (edit && (r.choices || []).indexOf('fix') >= 0) {
        var id = 'lrq-fix-' + (++seq), lab = el('label', 'lrq-label', 'Its ' + what + ', which Fix runs as a step of this run: edit it first if it needs to'), ta = el('textarea', 'lrq-fix');
        ta.id = id;
        lab.htmlFor = id;
        ta.rows = Math.min(8, fixText(o.fix).split('\n').length + 1);
        ta.value = ta.dataset.orig = fixText(o.fix);
        ta.spellcheck = false;
        p.append(lab, ta);
      } else p.append(el('pre', 'lrq-pre', fixText(o.fix)));
    }
    var access = Array.isArray(o.access_missing) && o.access_missing.length ? o.access_missing.map(function (a) { return a.what + (a.why ? ': ' + a.why : ''); }) : ['none'];
    many('Access it did not have', access);
    many('What else would help', o.would_help);
    holder.append(p);
  }

  function message() {
    var p = el('p', 'lrq-msg');
    p.setAttribute('role', 'alert');
    return p;
  }

  // fill draws a request's card, all but the inputs form's fields.
  function fill(c) {
    var r = c.r, e = c.el, acts = el('div', 'lrq-acts');
    e.replaceChildren();
    e.className = 'lrq lrq-' + r.kind + (isFailure(r) ? ' is-failure' : '') + (answerable(r) ? '' : ' is-elsewhere');
    if (!answerable(r)) {
      if (isFailure(r)) {
        e.append(stepLink(r, 'failed'), el('p', 'lrq-error', failureText(r) || 'The step left no error.'));
        failureDetails(e, r.failure || {});
        operatorPanel(e, r, false);
      } else e.append(stepLink(r, 'asks'), el('pre', 'lrq-ask', r.ask || ''));
      e.append(el('p', 'lrq-text lrq-where', 'Answer it where the run was started: this page only follows the run.'));
      return;
    }
    if (isFailure(r)) {
      e.append(stepLink(r, 'failed'), el('p', 'lrq-error', failureText(r) || 'The step left no error.'));
      operatorPanel(e, r, true);
      acts.append(button('Answer the failure', 'primary', 'open'));
      choiceButtons(r, acts, e);
    } else if (r.kind === 'question') {
      e.append(stepLink(r, 'asks'), el('pre', 'lrq-ask', r.ask || ''));
      textBox('Your answer', e);
      acts.append(button('Send the answer', 'primary', 'submit'));
    } else if (r.kind === 'checkpoint') {
      var from = el('p', 'lrq-from', 'A checkpoint is in ');
      from.append(el('code', '', r.dir || ''));
      var saved = r.saved ? new Date(r.saved) : null;
      var when = saved && !isNaN(saved.getTime()) ? saved.toLocaleString() : r.saved || 'at an unknown time';
      var done = r.finished && r.finished.length ? 'Finished: ' + r.finished.join(', ') + '.' : 'No step had finished.';
      e.append(from, el('p', 'lrq-text', 'It was saved ' + when + '. ' + done));
      acts.append(button('Continue', 'primary', 'continue', true), button('Start over', '', 'continue', false));
    } else if (r.kind === 'proceed') {
      var head = el('p', 'lrq-from', 'The checkpoint in ');
      head.append(el('code', '', r.dir || ''), ' does not match the looprail');
      e.append(head, el('pre', 'lrq-ask', r.why || ''), el('p', 'lrq-text', 'Finished steps are not run again, even if they changed.'));
      acts.append(button('Proceed', 'primary', 'continue', true), button('Stop', '', 'continue', false));
    } else if (r.kind === 'inputs') {
      e.append(el('p', 'lrq-from', 'The run needs its inputs'));
      c.fields = (r.fields || []).map(function (f) { return field(f, e); });
      acts.append(button('Start the run', 'primary', 'submit'));
    } else {
      e.append(el('p', 'lrq-from', 'The run asks something this page cannot answer.'));
    }
    e.append(acts, message());
    if (c.busy) busy(c, true);
  }

  function field(f, form) {
    var id = 'lrq-in-' + (++seq), wrap = el('div', 'lrq-field'), lab = el('label', 'lrq-flabel'), described = [];
    lab.htmlFor = id;
    lab.append(el('code', 'lrq-name', f.name), ' ', el('span', 'lrq-type', f.describe || f.type));
    if (f.required) lab.append(' ', el('span', 'lrq-req', 'required'));
    wrap.append(lab);
    if (f.description) { var d = el('p', 'lrq-desc', f.description); d.id = id + '-d'; described.push(d.id); wrap.append(d); }
    var input, given = f.given !== undefined && f.given !== null ? String(f.given) : '';
    var values = f.type === 'bool' ? ['true', 'false'] : Array.isArray(f.values) ? f.values : null;
    if (values && values.length) {
      input = el('select');
      var none = el('option', '', f.default ? 'Default: ' + f.default : 'Choose a value');
      none.value = '';
      input.append(none);
      values.forEach(function (v) { var o = el('option', '', v); o.value = v; input.append(o); });
      if (given && values.indexOf(given) < 0) { var o = el('option', '', given); o.value = given; input.append(o); }
    } else if (f.type === 'string') {
      input = el('textarea');
      input.rows = 3;
    } else {
      input = el('input');
      input.type = 'text';
      if (f.type === 'int') input.inputMode = 'numeric';
      if (f.type === 'float') input.inputMode = 'decimal';
    }
    if (f.default && input.tagName !== 'SELECT') {
      input.placeholder = f.default;
      var h = el('p', 'lrq-hint', 'Default: ' + f.default);
      h.id = id + '-h';
      described.push(h.id);
      wrap.append(h);
    }
    input.id = id;
    input.name = f.name;
    input.className = 'lrq-input';
    input.value = given;
    if (f.required) input.setAttribute('aria-required', 'true');
    var err = el('p', 'lrq-ferr');
    err.id = id + '-e';
    described.push(err.id);
    input.setAttribute('aria-describedby', described.join(' '));
    wrap.insertBefore(input, wrap.querySelector('.lrq-hint'));
    wrap.append(err);
    form.append(wrap);
    return { f: f, input: input, err: err };
  }

  // showErrors puts each error under its field, and what names no field in
  // the card's message. With focus it moves to the first field in error.
  function showErrors(c, errs, focus) {
    var general = [], first = null, byName = new Map();
    (c.fields || []).forEach(function (x) { x.err.textContent = ''; x.input.removeAttribute('aria-invalid'); byName.set(x.f.name, x); });
    (errs || []).forEach(function (e) {
      var x = e && byName.get(e.field);
      if (x) { x.err.textContent = x.err.textContent ? x.err.textContent + ' ' + e.msg : e.msg; x.input.setAttribute('aria-invalid', 'true'); }
      else if (e) general.push((e.field ? e.field + ': ' : '') + e.msg);
    });
    (c.fields || []).forEach(function (x) { if (!first && x.input.getAttribute('aria-invalid')) first = x.input; });
    say(c, general.join('\n'));
    if (focus && first) first.focus();
  }

  function holders(c) {
    var hs = [c.el];
    if (failing && failing.id === c.r.id) hs.push(sheet);
    return hs;
  }

  function say(c, words) { holders(c).forEach(function (h) { var m = h.querySelector('.lrq-msg'); if (m) m.textContent = words; }); }

  function busy(c, on) {
    c.busy = on;
    holders(c).forEach(function (h) {
      if (on) h.setAttribute('aria-busy', 'true'); else h.removeAttribute('aria-busy');
      h.querySelectorAll('button[data-lrq]:not([data-lrq="dismiss"]), button[type="submit"]').forEach(function (b) { b.disabled = on; });
    });
  }

  // post sends an answer. The buttons stay disabled until the request
  // closes, or until the server refuses the answer, whose error shows.
  function post(c, body, from) {
    if (c.busy) return;
    busy(c, true);
    say(c, '');
    live.answer(c.r.id, body).then(function (res) {
      if (cards.get(c.r.id) !== c) return;
      if (res.status >= 200 && res.status < 300) {
        if (failing && failing.id === c.r.id) closeFailure();
        return;
      }
      busy(c, false);
      var b = res.body || {};
      if (c.r.kind === 'inputs' && Array.isArray(b.errors) && b.errors.length) { showErrors(c, b.errors, true); return; }
      say(c, b.error || 'The run refused the answer (' + res.status + ').');
      if (from && from.isConnected && document.activeElement === document.body) from.focus();
    });
  }

  function textIn(holder) {
    var ta = holder.querySelector('textarea.lrq-box');
    return ta ? ta.value : '';
  }

  function bodyOf(b, holder) {
    var v = b.dataset.value;
    switch (b.dataset.lrq) {
      case 'action':
        var body = { action: v }, t = textIn(holder), fix = /** @type {HTMLTextAreaElement} */ (holder.querySelector('textarea.lrq-fix'));
        if (takesText(v) && t.trim()) body.text = t;
        if (v === 'fix' && fix && fix.value !== fix.dataset.orig && fix.value.trim()) body.text = fix.value;
        return body;
      case 'say': return { text: v };
      case 'continue': return { continue: v === 'true' };
    }
    return null;
  }

  function submit(c) {
    if (c.r.kind === 'inputs') {
      var values = {};
      (c.fields || []).forEach(function (x) { values[x.f.name] = x.input.value; });
      post(c, { values: values }, c.el.querySelector('button[type="submit"]'));
    } else if (c.r.kind === 'question' && !isFailure(c.r) && answerable(c.r)) {
      post(c, { text: textIn(c.el) }, c.el.querySelector('button[type="submit"]'));
    }
  }

  function build(r) {
    var tag = answerable(r) && (r.kind === 'inputs' || (r.kind === 'question' && !isFailure(r))) ? 'form' : 'article';
    var c = { r: r, el: el(tag), busy: false, fields: null };
    c.el.dataset.lrqId = r.id;
    c.el.dataset.kind = r.kind;
    if (r.path) c.el.dataset.path = r.path;
    if (tag === 'form') c.el.noValidate = true;
    c.el.setAttribute('aria-label', isFailure(r) ? 'Step ' + nameOf(r) + ' failed' : r.kind === 'question' ? 'Step ' + nameOf(r) + ' asks' : r.kind === 'inputs' ? 'The run needs its inputs' : 'The checkpoint');
    fill(c);
    if (r.kind === 'inputs' && r.errors) showErrors(c, r.errors, false);
    return c;
  }

  // update takes a request that came again: the inputs form keeps what was
  // typed and shows the errors it carries; another card is drawn again and
  // keeps the text in its box.
  function update(c, r) {
    var kindWas = c.r.kind, failureWas = isFailure(c.r), answerableWas = answerable(c.r);
    c.r = r;
    if (r.kind === 'inputs' && kindWas === 'inputs') { showErrors(c, r.errors, false); return false; }
    if (r.kind !== kindWas || isFailure(r) !== failureWas || answerable(r) !== answerableWas) return true;
    var text = textIn(c.el), fixed = fixIn(c.el);
    fill(c);
    var ta = c.el.querySelector('textarea.lrq-box');
    if (ta) ta.value = text;
    keepFix(c.el, fixed);
    if (failing && failing.id === r.id) {
      var said = textIn(sheet), mfixed = fixIn(sheet);
      drawFailure(r);
      var mta = sheet.querySelector('textarea.lrq-box');
      if (mta) mta.value = said;
      keepFix(sheet, mfixed);
      if (!sheet.contains(document.activeElement) && focusables()[0]) focusables()[0].focus();
    }
    return false;
  }

  // fixIn is the edit a person made to the fix field in holder, null when
  // none; keepFix puts it back once the card is drawn again, unless the fix
  // it edited changed.
  function fixIn(holder) {
    var f = /** @type {HTMLTextAreaElement} */ (holder.querySelector('textarea.lrq-fix'));
    return f && f.value !== f.dataset.orig ? { orig: f.dataset.orig, value: f.value } : null;
  }
  function keepFix(holder, fixed) {
    var f = /** @type {HTMLTextAreaElement} */ (holder.querySelector('textarea.lrq-fix'));
    if (f && fixed && f.dataset.orig === fixed.orig) f.value = fixed.value;
  }

  function paint() {
    if (!box) return;
    var open = live.requests(), ids = new Set();
    open.forEach(function (r) {
      ids.add(r.id);
      var c = cards.get(r.id);
      if (c && c.r !== r && update(c, r)) { c.el.remove(); cards.delete(r.id); c = null; }
      if (!c) { c = build(r); cards.set(r.id, c); list.append(c.el); }
    });
    cards.forEach(function (c, id) { if (!ids.has(id)) { c.el.remove(); cards.delete(id); } });
    if (failing && !ids.has(failing.id)) closeFailure();
    var order = open.map(function (r) { return cards.get(r.id).el; });
    if (order.some(function (e, i) { return list.children[i] !== e; })) order.forEach(function (e) { list.append(e); });
    heading.textContent = open.length === 1 ? 'The run asks' : 'The run asks ' + open.length + ' things';
    box.hidden = open.length === 0;
  }

  // The failure modal.

  function failureAt(path, item) {
    var found = live.requests().filter(function (r) { return r.path === path && isFailure(r) && answerable(r); });
    if (item !== undefined && item !== null) {
      var same = found.filter(function (r) { return r.item === item; });
      if (same.length) return same[0];
    }
    return found[0] || null;
  }

  function section(body, title, text, cls) {
    if (!text) return;
    body.append(el('h3', '', title), el('pre', cls || 'lrq-pre', text));
  }

  // failureDetails adds what the failure f carries besides its error to
  // body: the failure modal shows them, and so does the card of a failure
  // answered elsewhere, which opens no modal.
  function failureDetails(body, f) {
    section(body, 'Explanation', typeof f.summary === 'string' && f.summary);
    section(body, 'The agent replied', typeof f.reply === 'string' && f.reply);
    section(body, 'The agent\'s session failed', typeof f.session_error === 'string' && f.session_error, 'lrq-pre lrq-err');
    section(body, 'The end of its output', typeof f.output === 'string' && f.output);
    if (typeof f.log === 'string' && f.log) { var lp = el('p', 'lrq-meta', 'The full log is in '); lp.append(el('code', '', f.log)); body.append(lp); }
  }

  function drawFailure(r) {
    var v = live.step(r.step), f = r.failure || {};
    var shut = el('button', 'btn lrq-x');
    shut.type = 'button';
    shut.dataset.lrq = 'dismiss';
    shut.setAttribute('aria-label', 'Close without answering');
    shut.innerHTML = '<svg viewBox="0 0 18 18" aria-hidden="true"><path d="M3 3l12 12M15 3L3 15"/></svg>';
    var title = el('h2', '', 'Step ' + nameOf(r) + ' failed');
    title.id = 'lrq-title';
    var head = el('div', 'lrq-mhead');
    head.append(title, shut);
    var body = el('div', 'lrq-mbody');
    var meta = el('p', 'lrq-meta');
    meta.append(stepLink(r, '').firstChild);
    if (v) {
      meta.append(' · ' + v.kind + ' · ' + live.says(v.status));
      if (v.started) meta.append(' · ' + live.elapsed(v.started, v.finished));
    }
    body.append(meta, el('h3', '', 'Error'));
    var err = el('pre', 'lrq-pre lrq-err', failureText(r) || 'The step left no error.');
    err.id = 'lrq-error';
    body.append(err);
    failureDetails(body, f);
    operatorPanel(body, r, true);
    var acts = el('div', 'lrq-acts');
    choiceButtons(r, acts, body);
    body.append(acts, message());
    sheet.dataset.lrqId = r.id;
    sheet.replaceChildren(head, body);
  }

  function focusables() {
    return Array.from(sheet.querySelectorAll('a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])'))
      .filter(function (e) { return e.getClientRects().length > 0; });
  }

  function openFailure(r, from) {
    var c = cards.get(r.id);
    if (!c || !ov) return false;
    var wasOpen = !!failing;
    failing = { id: r.id };
    if (!wasOpen) opener = from && from !== document.body ? from : null;
    drawFailure(r);
    if (c.busy) busy(c, true);
    if (!wasOpen) {
      inerted = Array.from(document.body.children).filter(function (/** @type {HTMLElement} */ e) { return e !== ov && !e.inert; });
      inerted.forEach(function (e) { e.inert = true; });
      ov.hidden = false;
      document.body.classList.add('lrq-open');
    }
    var first = sheet.querySelector('.lrq-acts .btn:not([disabled])') || focusables()[0];
    if (first) first.focus();
    return true;
  }

  function closeFailure() {
    if (!failing) return;
    var c = cards.get(failing.id);
    failing = null;
    ov.hidden = true;
    sheet.replaceChildren();
    document.body.classList.remove('lrq-open');
    inerted.forEach(function (e) { e.inert = false; });
    inerted = [];
    var back = opener;
    opener = null;
    if (!back || !back.isConnected) back = c && c.el.querySelector('[data-lrq="open"]');
    if (back && back.isConnected) back.focus();
  }

  function keyInModal(e) {
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); closeFailure(); return; }
    if (e.key !== 'Tab') return;
    var all = focusables();
    if (!all.length) { e.preventDefault(); return; }
    var first = all[0], last = all[all.length - 1], at = document.activeElement;
    if (e.shiftKey && (at === first || !sheet.contains(at))) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && (at === last || !sheet.contains(at))) { e.preventDefault(); first.focus(); }
  }

  document.addEventListener('click', function (e) {
    var b = /** @type {HTMLButtonElement} */ (e.target instanceof Element && e.target.closest('[data-lrq]'));
    if (!b) return;
    if (b.dataset.lrq === 'dismiss') { e.preventDefault(); closeFailure(); return; }
    var holder = /** @type {HTMLElement} */ (b.closest('[data-lrq-id]')), c = holder && cards.get(holder.dataset.lrqId);
    if (!c || b.disabled) return;
    e.preventDefault();
    if (b.dataset.lrq === 'open') { openFailure(c.r, b); return; }
    var body = bodyOf(b, holder);
    if (body) post(c, body, b);
  });

  document.addEventListener('submit', function (e) {
    var form = /** @type {HTMLFormElement} */ (e.target instanceof Element && e.target.closest('form[data-lrq-id]')), c = form && cards.get(form.dataset.lrqId);
    if (!c) return;
    e.preventDefault();
    submit(c);
  });

  // Ctrl or Cmd with Enter sends a form from a text box.
  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || !(e.target instanceof Element)) return;
    var form = /** @type {HTMLFormElement} */ (e.target.closest('form[data-lrq-id]'));
    if (!form || e.target.tagName !== 'TEXTAREA') return;
    e.preventDefault();
    if (form.requestSubmit) form.requestSubmit(); else submit(cards.get(form.dataset.lrqId));
  });

  // requestAt is the open request at a path, the one for item first.
  function requestAt(path, item) {
    var found = live.requests().filter(function (r) { return r.path === path; });
    if (item !== undefined && item !== null) {
      var same = found.filter(function (r) { return r.item === item; });
      if (same.length) return same[0];
    }
    return found[0] || null;
  }

  // showCard brings a request's card into view, marks it for a moment and
  // moves focus to the first thing that answers it.
  function showCard(c) {
    if (!box || box.hidden || !c.el.isConnected) return false;
    var still = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    c.el.scrollIntoView({ block: 'nearest', behavior: still ? 'auto' : 'smooth' });
    c.el.classList.remove('is-called');
    void c.el.offsetWidth;
    c.el.classList.add('is-called');
    clearTimeout(c.called);
    c.called = setTimeout(function () { c.el.classList.remove('is-called'); }, 1600);
    var first = c.el.querySelector('input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled])');
    (first || c.el).focus({ preventScroll: true });
    return true;
  }

  // looprail-answer for a path opens the failure modal of a failure there,
  // and brings any other request there into view in #requests.
  document.addEventListener('looprail-answer', function (e) {
    var d = e.detail || {}, f = failureAt(d.path, d.item);
    if (f) { if (openFailure(f, document.activeElement)) e.preventDefault(); return; }
    var r = requestAt(d.path, d.item), c = r && cards.get(r.id);
    if (c && showCard(c)) e.preventDefault();
  });

  document.addEventListener('focusin', function (e) {
    if (failing && !ov.contains(e.target)) { var all = focusables(); if (all.length) all[0].focus(); }
  });

  document.addEventListener('DOMContentLoaded', function () {
    box = document.getElementById('requests');
    if (!box) return;
    heading = el('h2', 'lrq-heading', 'The run asks');
    list = el('div', 'lrq-list');
    box.append(heading, list);
    ov = el('div', 'lrq-ov');
    ov.hidden = true;
    var scrim = el('div', 'lrq-scrim');
    scrim.dataset.lrq = 'dismiss';
    sheet = el('div', 'lrq-sheet');
    sheet.setAttribute('role', 'dialog');
    sheet.setAttribute('aria-modal', 'true');
    sheet.setAttribute('aria-labelledby', 'lrq-title');
    sheet.setAttribute('aria-describedby', 'lrq-error');
    ov.append(scrim, sheet);
    ov.addEventListener('keydown', keyInModal);
    document.body.append(ov);
    live.onPaint(paint);
  });
})();
