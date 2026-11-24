// The Line view draws a looprail top to bottom as a rail. A clean split, a
// step whose two or more followers each need only it and are joined again
// by the very next step, none with an on_fail path, runs as lanes side by
// side; anything else stays a
// list. on_fail paths run in a gutter on the left, one lane each, the
// shortest innermost. A looprail step opens in place or is gone into, and
// an agent's brief opens in a sheet. Everything is read from the rest of
// the page, so the line always shows what a step's details show. On the
// live page a stop opens nothing: live-io.js gives it one In and out
// button, whose modal holds all of it.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var root = /** @type {HTMLElement} */ (document.querySelector('.railhost .line')), Kit = window.LooprailKit;
  if (!root || !Kit) return;
  var E = Kit.esc;
  var $ = function (sel, el) { return (el || root).querySelector(sel); };
  var $$ = function (sel, el) { return Array.prototype.slice.call((el || document).querySelectorAll(sel)); };
  var TEXT_W = 46, PAD = 8, MIN_TEXT_W = 200, LANE_W = 11;
  var scroller = $('.rl-scroll'), head = $('.rl-head'), body = $('.rl-body'), list = $('.rl-list'), svg = $('.rl-svg');
  var trail = $('.rl-trail'), sum = $('.rl-sum');
  var cache = new Map(), cur = null, path = [], openId = null, W = 0;

  function txt(el) { return el ? el.textContent.replace(/\s+/g, ' ').trim() : ''; }
  function words(s) { return (s || '').split(' ').filter(Boolean); }
  function count(n, one) { return n + ' ' + one + (n === 1 ? '' : 's'); }
  function first(t) { var m = /^[\s\S]*?[.!?](?=\s|$)/.exec(t || ''); return m ? m[0] : (t || ''); }
  function viewEl(id) { return $$('.view[data-view]').filter(function (v) { return v.dataset.view === id; })[0]; }
  function isView(id) { return !!viewEl(id); }

  function readCard(card, s) {
    s.desc = txt($(':scope > .desc', card));
    s.path = card.dataset.path || '';
    $$('.sec', card).forEach(function (sec) {
      var h = txt($('h3', sec));
      var codes = function () { return $$('ul.refs > li', sec).map(function (li) { return txt($('code', li)); }); };
      if (h === 'Reads') s.reads = codes();
      else if (h === 'Writes') s.writes = codes();
      else if (h === 'Flow' || h === 'Configuration') $$('dt', sec).forEach(function (dt) {
        var k = txt(dt), dd = dt.nextElementSibling;
        if (k === 'when') s.when = txt(dd);
        if (k === 'run') s.run = dd.textContent.trim().slice(0, 400);
      });
    });
    var run = $('.runhead .inname', card);
    if (run) s.runs = txt(run);
    $$('.run .open a', card).forEach(function (a) { var id = a.getAttribute('href').slice(1); if (isView(id)) s.view = id; });
    var brief = $('.brief .brieftext', card);
    if (brief) s.brief = { path: txt($('.brief .path', card)), text: brief.textContent };
    if (s.kind === 'inputs') {
      s.inputs = [];
      $$('.group', card).forEach(function (g) {
        if (txt($('h3', g)) !== 'Inputs') return;
        $$('ul.list > li', g).forEach(function (li) {
          s.inputs.push({ name: txt($('.inname', li)), type: txt($('.type', li)), required: !!$('.req', li), desc: txt($('.idesc', li)) });
        });
      });
    }
  }

  // load reads one looprail's steps from its step list and cards, in the
  // order they run: by column, then as the file lists them.
  function load(id) {
    if (cache.has(id)) return cache.get(id);
    var v = viewEl(id), steps = [], byId = new Map();
    $$('.stepdata li[data-id]', v).forEach(function (n, i) {
      var up = n.parentNode.closest('li[data-id]'), card = document.getElementById(n.dataset.id);
      var s = {
        id: n.dataset.id, name: n.dataset.name, kind: n.dataset.kind, parent: up ? up.dataset.id : null,
        needs: words(n.dataset.needs), note: n.dataset.note || '', forEach: n.hasAttribute('data-foreach'),
        layer: +n.dataset.layer, at: i, desc: ''
      };
      if (n.dataset.fail) {
        var loops = /x(\d+)$/.exec(n.dataset.failLabel || '');
        s.onFail = { to: n.dataset.fail, loops: loops ? +loops[1] : null };
      }
      if (card) readCard(card, s);
      steps.push(s);
      byId.set(s.id, s);
    });
    steps.sort(function (a, b) { return a.layer - b.layer || a.at - b.at; });
    var title = $$('.top .title').filter(function (t) { return t.dataset.view === id; })[0];
    var data = { id: id, name: v.dataset.name, summary: txt($('.lead', title)), steps: steps, byId: byId };
    cache.set(id, data);
    return data;
  }

  function step(id) { return cur.byId.get(id); }
  function kids(pid) { return cur.steps.filter(function (s) { return s.parent === pid; }); }
  function inner(s) { return kids(s.id).filter(function (t) { return t.kind !== 'inputs'; }); }
  function chain(id) { var out = []; for (var s = step(id); s; s = s.parent && step(s.parent)) out.unshift(s.id); return out; }

  // model turns one level of steps into items and clean splits.
  function model(level) {
    var out = [], i = 0, ids = new Set(level.map(function (s) { return s.id; }));
    while (i < level.length) {
      var s = level[i];
      out.push({ step: s });
      i++;
      var next = level.slice(i).filter(function (t) { return t.needs.indexOf(s.id) >= 0; });
      if (next.length < 2 || !next.every(function (t) { return t.needs.length === 1; })) continue;
      var lanes = next.map(function (t) { return [t]; }), used = new Set(next.map(function (t) { return t.id; })), n = 0;
      level.slice(i).forEach(function (t) {
        if (used.has(t.id)) return;
        lanes.forEach(function (l) {
          if (!used.has(t.id) && t.needs.length === 1 && t.needs[0] === l[l.length - 1].id) { l.push(t); used.add(t.id); }
        });
      });
      lanes.forEach(function (l) { n += l.length; });
      var join = level[i + n];
      if (!join || !level.slice(i, i + n).every(function (t) { return used.has(t.id); })) continue;
      if (!lanes.every(function (l) { return join.needs.indexOf(l[l.length - 1].id) >= 0; })) continue;
      // A stop whose on_fail path needs the gutter stays on the main line.
      if (lanes.some(function (l) { return l.some(function (t) { return t.onFail; }); })) continue;
      out.push({ lanes: lanes });
      i += n;
    }
    out.forEach(function (m, k) {
      if (!m.step) return;
      var p = out[k - 1], before = !p ? [] : p.step ? [p.step.id] : p.lanes.map(function (l) { return l[l.length - 1].id; });
      m.also = m.step.needs.filter(function (n) { return ids.has(n) && before.indexOf(n) < 0; }).map(function (n) { return step(n).name; });
    });
    return out;
  }

  function pill(kind) { return '<span class="pill k-' + E(kind) + '">' + Kit.icon(kind) + E(kind) + '</span>'; }

  // failText says where a failure sends the run: back up the line, or, for
  // a gate whose on_fail step comes after it, on to that step.
  function failText(s, ahead) {
    var to = E(step(s.onFail.to).name), cap = s.onFail.loops === null ? ', with no cap' : ', up to ' + count(s.onFail.loops, 'time');
    return ahead ? 'If it is rejected: on to ' + to + ', then back here' + cap : 'If it fails: back to ' + to + cap;
  }

  // item draws one stop. o: { compact, lane, ll (left of the rows), d
  // (depth opened in place), also, ahead }.
  function item(s, o) {
    var n = s.kind === 'looprail' ? inner(s).length : 0;
    var h = '<div class="rl-item" data-id="' + E(s.id) + '"' + (s.path ? ' data-path="' + E(s.path) + '"' : '') + (s.onFail ? ' data-fail="' + E(s.onFail.to) + '"' : '') + (s.forEach ? ' data-foreach' : '') + '>';
    // On the live page a stop opens nothing under it: its In and out
    // button (live-io.js) opens its details in a modal.
    h += '<div class="rl-row k-' + E(s.kind) + '"' + (window.looprailLive ? '' : ' role="button" tabindex="0" aria-expanded="false"') + '>' + Kit.mini(s.kind, 36);
    h += '<div class="rl-tx"><div class="rl-l1"><span class="rl-name">' + E(s.name) + '</span>' + pill(s.kind) + '</div>';
    if (!o.compact && s.desc) h += '<p class="rl-ds">' + E(first(s.desc)) + '</p>';
    var tags = (s.when ? '<span class="rl-tag">may be skipped</span>' : '') + (s.forEach ? '<span class="rl-tag">repeats per item</span>' : '');
    if (tags) h += '<div class="rl-tags">' + tags + '</div>';
    if (o.also && o.also.length) h += '<p class="rl-also">also waits for ' + E(o.also.join(', ')) + '</p>';
    if (n && !o.lane) h += '<p class="rl-inner">runs ' + E(s.runs || s.name) + ', ' + count(n, 'step') + ' inside</p>';
    if (s.onFail && step(s.onFail.to)) h += '<p class="rl-fail">' + failText(s, o.ahead) + '</p>';
    var acts = '';
    if (n) {
      var here = !o.lane && W - (o.ll + 12) - TEXT_W - 6 * (o.d + 1) - PAD >= MIN_TEXT_W;
      // The live page shows a run's steps by going inside, never in place.
      if (here && !window.looprailLive) acts += '<button type="button" class="btn rl-act" data-act="here" aria-expanded="false">Show ' + count(n, 'step') + ' here</button>';
      acts += '<button type="button" class="btn rl-act" data-act="in">Go inside ›</button>';
    }
    // On the live page the brief is in the modal of In and out.
    if (s.brief && !window.looprailLive) acts += '<button type="button" class="btn rl-act rl-brief" data-act="brief">Show brief</button>';
    if (acts) h += '<div class="rl-acts">' + acts + '</div>';
    h += '</div></div>';
    if (n && !o.lane) h += '<div class="rl-sub" hidden></div>';
    return h + '</div>';
  }

  // level draws the stops of one looprail level, and the gutter its on_fail
  // paths need when fits says there is room for it.
  function level(pid, ll0, d, fits) {
    var steps = kids(pid), m = model(steps), order = steps.map(function (s) { return s.id; });
    var nf = steps.filter(function (s) { return s.onFail; }).length;
    var gp = nf && fits(nf) ? 14 + nf * LANE_W : 0, ll = ll0 + gp;
    var html = m.map(function (x, k) {
      if (x.step) return item(x.step, { compact: d >= 2, ll: ll, d: d, also: x.also, ahead: x.step.onFail && order.indexOf(x.step.onFail.to) > order.indexOf(x.step.id) });
      return '<div class="rl-split' + (k === 0 ? ' is-first' : '') + '">' + x.lanes.map(function (l) {
        return '<div class="rl-lane">' + l.map(function (s) { return item(s, { compact: true, lane: true, ll: ll, d: d }); }).join('') + '</div>';
      }).join('') + '</div>';
    }).join('');
    return { html: html, gp: gp, n: gp ? nf : 0, ll: ll };
  }

  function fill(el, r, d) {
    el.dataset.gp = r.gp;
    el.dataset.n = r.n;
    el.dataset.ll = r.ll;
    el.dataset.d = d;
    el.style.paddingLeft = r.gp + 'px';
    el.innerHTML = r.html;
  }

  function render(dir, flashId) {
    if (!cur) return;
    W = body.clientWidth || Math.min(root.clientWidth || 390, 720) - 20;
    var pid = path.length ? path[path.length - 1] : null;
    sum.textContent = pid ? step(pid).desc + ' · ' + count(inner(step(pid)).length, 'step') : '';
    sum.hidden = !pid;
    trail.hidden = !path.length;
    if (path.length) {
      var h = '<button type="button" class="btn rl-back" data-k="' + (path.length - 1) + '">‹ Back</button><div class="rl-crumbs">';
      [null].concat(path).forEach(function (id, k) {
        var s = id && step(id), name = s ? s.name : cur.name, at = s && s.path ? ' data-path="' + E(s.path) + '"' : '';
        h += (k ? '<span class="rl-sep">›</span>' : '') + (k === path.length ? '<span class="rl-crumb is-here" aria-current="page"' + at + '>' + E(name) + '</span>' : '<button type="button" class="rl-crumb" data-k="' + k + '"' + at + '>' + E(name) + '</button>');
      });
      trail.innerHTML = h + '</div>';
      $('.rl-crumbs').scrollLeft = 9999;
    }
    closeBrief(false);
    openId = null;
    fill(list, level(pid, 0, 0, function () { return true; }), 0);
    scroller.scrollTop = 0;
    if (dir) { body.classList.remove('is-in-r', 'is-in-l'); void body.offsetWidth; body.classList.add(dir === 'in' ? 'is-in-r' : 'is-in-l'); }
    draw();
    var it = flashId && $$('.rl-item', list).filter(function (e) { return e.dataset.id === flashId; })[0];
    if (it) {
      var row = $(':scope > .rl-row', it);
      scroller.scrollTop = Math.max(0, it.getBoundingClientRect().top - scroller.getBoundingClientRect().top - head.offsetHeight - 24);
      row.classList.add('is-flash');
      setTimeout(function () { row.classList.remove('is-flash'); }, 1300);
    }
    drawn();
  }
  // drawn tells the live page the line's rows changed, to paint them again.
  function drawn() { document.dispatchEvent(new Event('looprail-line-drawn')); }
  function goTo(k) { var id = path[k]; path = path.slice(0, k); render('back', id); }

  function labelled(label, content) { return '<div class="rl-lab">' + label + '</div>' + content; }
  function chips(a) { return '<div class="rl-chips">' + a.map(function (n) { return '<span class="rl-chip">' + E(n) + '</span>'; }).join('') + '</div>'; }
  function inputList(a) {
    if (!a.length) return '<p class="empty">Takes no inputs.</p>';
    return '<ul class="rl-inp">' + a.map(function (i) {
      return '<li><b>' + E(i.name) + '</b><span class="t">' + E(i.type) + '</span>' + (i.required ? '<span class="rq">required</span>' : '') + '<div>' + E(i.desc) + '</div></li>';
    }).join('') + '</ul>';
  }
  function detail(s) {
    var h = '<div class="rl-det"><p>' + E(s.desc) + '</p>';
    if (s.inputs) h += inputList(s.inputs);
    if (s.kind === 'looprail') {
      var door = kids(s.id).filter(function (t) { return t.kind === 'inputs'; })[0];
      if (door) h += labelled('Inputs inside', inputList(door.inputs));
      if (s.view && s.view !== cur.id) h += labelled('Runs the looprail ' + E(s.runs), '<a class="btn rl-own" href="#' + encodeURIComponent(s.view) + '~line">Open ' + E(s.runs) + ' on its own ›</a>');
    }
    if (s.reads && s.reads.length) h += labelled('Takes', chips(s.reads));
    if (s.writes && s.writes.length) h += labelled('Makes', chips(s.writes));
    if (s.run) h += labelled('Command', '<code class="rl-code">' + E(s.run) + '</code>');
    if (s.when) h += labelled('Runs only when', '<code class="rl-code">' + E(s.when) + '</code>');
    return h + '<a class="rl-card" href="#' + encodeURIComponent(s.id) + '">Every detail of ' + E(s.name) + ' ›</a></div>';
  }

  function closeDetail() {
    var o = $('.rl-row.is-open');
    if (o) { o.classList.remove('is-open'); o.setAttribute('aria-expanded', 'false'); }
    var d = $('.rl-det');
    if (d) d.remove();
  }
  function openDetail(it) {
    var row = $(':scope > .rl-row', it);
    row.insertAdjacentHTML('afterend', detail(step(it.dataset.id)));
    row.classList.add('is-open');
    row.setAttribute('aria-expanded', 'true');
    openId = it.dataset.id;
  }
  function toggleDetail(it) {
    var was = openId === it.dataset.id;
    closeDetail();
    openId = null;
    if (!was) openDetail(it);
    keepInView(it);
    drawn();
  }
  function toggleHere(it, btn) {
    var sub = $(':scope > .rl-sub', it), lst = it.closest('.rl-list');
    if (!sub.firstChild) {
      var d = +lst.dataset.d + 1, ll0 = +lst.dataset.ll + 12, el = document.createElement('div');
      el.className = 'rl-list';
      fill(el, level(it.dataset.id, ll0, d, function (nf) { return W - (ll0 + 14 + nf * LANE_W) - TEXT_W - 6 * d - PAD >= MIN_TEXT_W; }), d);
      sub.appendChild(el);
    }
    sub.hidden = !sub.hidden;
    btn.setAttribute('aria-expanded', sub.hidden ? 'false' : 'true');
    btn.textContent = sub.hidden ? 'Show ' + count(inner(step(it.dataset.id)).length, 'step') + ' here' : 'Hide steps';
    keepInView(it);
    drawn();
  }
  // keepInView draws again, then keeps the changed stop under the header.
  function keepInView(it) { draw(); reveal(it, false); }
  // reveal scrolls the line to bring a stop under the header: at once when
  // instant, else gliding over a quarter second, frame by frame, until
  // anything else scrolls the line.
  var glides = 0;
  function reveal(it, instant) {
    var sr = scroller.getBoundingClientRect(), ir = it.getBoundingClientRect(), hh = head.offsetHeight;
    var top = ir.top - sr.top - hh - 8, bottom = ir.bottom - sr.top - scroller.clientHeight + 12, dy = 0;
    if (top < 0) dy = top; else if (bottom > 0) dy = Math.min(bottom, top);
    var from = scroller.scrollTop, last = from, start = performance.now(), id = ++glides;
    if (!dy) return;
    if (instant) { scroller.scrollTop = from + dy; return; }
    requestAnimationFrame(function glide(now) {
      if (id !== glides || Math.abs(scroller.scrollTop - last) > 1) return;
      var t = Math.min(1, Math.max(0, now - start) / 250);
      scroller.scrollTop = from + dy * (1 - Math.pow(1 - t, 3));
      last = scroller.scrollTop;
      if (t < 1) requestAnimationFrame(glide);
    });
  }

  // The live page marks each stop with its state, st-*, and a gate that
  // sent the run back with is-back: the track is drawn as travelled to the
  // last stop that finished, each lane of a split in its own stop's state,
  // and the return path of a gate that sent the run back hot.
  function stateOf(it) { var m = /(?:^|\s)st-([a-z]+)/.exec(it.className); return m ? m[1] : ''; }
  function done(it) { return ['passed', 'failed', 'skipped'].indexOf(stateOf(it)) >= 0; }
  function laneState(lane) {
    var its = $$('.rl-item', lane).filter(function (it) { return it.parentNode === lane; });
    var at = its.filter(function (it) { return !done(it); })[0] || its[its.length - 1];
    return at ? stateOf(at) : '';
  }

  function box(el, br) { var r = el.getBoundingClientRect(); return { x: r.left - br.left, y: r.top - br.top, w: r.width, h: r.height }; }
  function stop(it, br) { var p = box($(':scope > .rl-row > .mini', it), br); p.cx = p.x + p.w / 2; p.cy = p.y + p.h / 2; return p; }
  function isSplit(e) { return e.classList.contains('rl-split'); }

  // returns draws the on_fail paths of one level, each from its stop to
  // the stop it sends the run to, one gutter lane each. The shortest runs
  // innermost and, into one stop, the longest arrives highest, so paths
  // that nest never cross.
  function returns(stops, br, out) {
    var at = new Map();
    stops.forEach(function (k) { at.set(k.dataset.id, k); });
    var paths = stops.filter(function (k) { return k.dataset.fail && at.has(k.dataset.fail); }).map(function (k) {
      var g = stop(k, br), t = stop(at.get(k.dataset.fail), br);
      return { g: g, t: t, to: k.dataset.fail, span: Math.abs(g.cy - t.cy), hot: k.classList.contains('is-back'), taken: +k.dataset.taken || 0 };
    }).sort(function (p, q) { return p.span - q.span; });
    var into = new Map(), seen = new Map();
    paths.forEach(function (p) { into.set(p.to, (into.get(p.to) || 0) + 1); });
    paths.forEach(function (p, lane) {
      var j = seen.has(p.to) ? seen.get(p.to) + 1 : 0;
      seen.set(p.to, j);
      var dir = p.t.cy < p.g.cy ? -1 : 1, r = 8;
      var ty = p.t.cy - dir * ((into.get(p.to) - 1) / 2 - j) * 7, lx = p.g.x - 10 - lane * LANE_W;
      var cls = 'e fail' + (p.hot ? ' hot' : '') + (p.taken ? ' taken' : window.looprailLive ? ' unused' : '');
      out.push('<path class="' + cls + '" marker-end="url(#rail-arrow-fail)" d="M' + (p.g.x - 1) + ' ' + p.g.cy + 'H' + (lx + r) + 'Q' + lx + ' ' + p.g.cy + ' ' + lx + ' ' + (p.g.cy + dir * r) +
        'V' + (ty - dir * r) + 'Q' + lx + ' ' + ty + ' ' + (lx + r) + ' ' + ty + 'H' + (p.t.x - 2) + '"><title>' + (p.taken ? 'on_fail taken ' + count(p.taken, 'time') : 'on_fail') + '</title></path>');
      if (p.taken) out.push('<text class="rl-taken" x="' + (lx + 3) + '" y="' + ((p.g.cy + ty) / 2) + '" transform="rotate(-90 ' + (lx + 3) + ' ' + ((p.g.cy + ty) / 2) + ')" text-anchor="middle">taken ×' + p.taken + '</text>');
    });
  }

  // drawList draws one level's track, its split lanes and its return
  // paths, then the levels opened in place inside it.
  function drawList(lst, br, out, depth) {
    var ks = Array.prototype.filter.call(lst.children, function (c) { return c.classList.contains('rl-item') || isSplit(c); });
    if (!ks.length) return;
    var x0 = box(lst, br).x + (+lst.dataset.gp || 0) + 18, e = 30;
    var top = stop(isSplit(ks[0]) ? $('.rl-item', ks[0]) : ks[0], br), last = ks[ks.length - 1];
    var end = isSplit(last) ? box(last, br).y + box(last, br).h : stop(last, br).cy;
    out.push('<path class="e" d="M' + x0 + ' ' + top.cy + 'V' + end + '"/>');
    var far = -1;
    ks.forEach(function (k, i) { if (isSplit(k) ? $$('.rl-item', k).every(done) : done(k)) far = i; });
    if (far >= 0) {
      var fk = ks[far], fy = isSplit(fk) ? box(fk, br).y + box(fk, br).h : stop(fk, br).cy;
      out.push('<path class="e rl-gone" d="M' + x0 + ' ' + top.cy + 'V' + fy + '"/>');
    }
    ks.forEach(function (k, ki) {
      if (!isSplit(k)) return;
      var sp = box(k, br), y0 = sp.y, y1 = sp.y + sp.h;
      Array.prototype.forEach.call(k.children, function (lane, i) {
        var st = laneState(lane), cls = st ? 'e rl-lane st-' + st : 'e';
        if (!i) {
          if (st) out.push('<path class="' + cls + '" d="M' + x0 + ' ' + (ki === 0 ? stop($('.rl-item', lane), br).cy : y0) + 'V' + y1 + '"/>');
          return;
        }
        var lx = stop($('.rl-item', lane), br).cx;
        var d = ki === 0 ? 'M' + lx + ' ' + stop($('.rl-item', lane), br).cy : 'M' + x0 + ' ' + y0 + 'C' + x0 + ' ' + (y0 + e * .8) + ' ' + lx + ' ' + (y0 + e * .2) + ' ' + lx + ' ' + (y0 + e);
        out.push('<path class="' + cls + '" d="' + d + 'V' + (y1 - e) + 'C' + lx + ' ' + (y1 - e * .2) + ' ' + x0 + ' ' + (y1 - e * .8) + ' ' + x0 + ' ' + y1 + '"/>');
      });
    });
    if (+lst.dataset.n) returns(ks.filter(function (k) { return !isSplit(k); }), br, out);
    ks.forEach(function (k) {
      var sub = !isSplit(k) && $(':scope > .rl-sub', k);
      if (!sub || sub.hidden || !sub.firstChild) return;
      var p = box(sub, br);
      out.push('<rect class="rl-prect p' + (depth % 2) + '" x="' + p.x + '" y="' + p.y + '" width="' + p.w + '" height="' + p.h + '" rx="4"/>');
      out.push('<path class="rl-pedge" d="M' + (p.x + 1.5) + ' ' + (p.y + 12) + 'V' + (p.y + p.h - 12) + '"/>');
      drawList(sub.firstChild, br, out, depth + 1);
    });
  }
  function draw() {
    if (!root.offsetParent || !body.offsetWidth) return;
    var br = body.getBoundingClientRect(), out = [];
    drawList(list, br, out, 0);
    svg.setAttribute('width', br.width);
    svg.setAttribute('height', br.height);
    svg.setAttribute('viewBox', '0 0 ' + br.width + ' ' + br.height);
    svg.innerHTML = Kit.defs('rail') + out.join('');
  }

  $('.rl-bh').insertAdjacentHTML('afterbegin', Kit.mini('agent', 28));
  var sheet = $('.rl-ov'), sheetBody = $('.rl-bb'), closeButton = $('.rl-x'), opener = null;
  function openBrief(it, btn) {
    var s = step(it.dataset.id);
    opener = btn;
    $('.rl-bt .t').innerHTML = 'Brief for <b>' + E(s.name) + '</b>';
    $('.rl-bt .p').textContent = s.brief.path;
    $('.rl-bnote').hidden = !window.looprailMarkdown.hasPlaceholder(s.brief.text);
    sheetBody.replaceChildren.apply(sheetBody, Array.from(window.looprailMarkdown(s.brief.text).childNodes));
    sheetBody.scrollTop = 0;
    sheet.classList.toggle('is-wide', root.clientWidth >= 900);
    sheet.hidden = false;
    scroller.inert = true;
    closeButton.focus({ preventScroll: true });
  }
  function closeBrief(back) {
    if (sheet.hidden) return;
    sheet.hidden = true;
    scroller.inert = false;
    if (back && opener && root.contains(opener)) opener.focus({ preventScroll: true });
    opener = null;
  }
  sheet.addEventListener('click', function (e) { if (e.target.closest('.rl-x') || e.target.classList.contains('rl-scrim')) closeBrief(true); });
  window.addEventListener('keydown', function (e) { if (e.key === 'Escape' && root.offsetParent && !sheet.hidden) { e.preventDefault(); closeBrief(true); } });

  root.addEventListener('click', function (e) {
    var t = /** @type {HTMLElement} */ (e.target), act = /** @type {HTMLElement} */ (t.closest('.rl-act')), crumb = /** @type {HTMLElement} */ (t.closest('.rl-crumb[data-k], .rl-back')), row = t.closest('.rl-row');
    if (crumb) { goTo(+crumb.dataset.k); return; }
    if (act) {
      var it = /** @type {HTMLElement} */ (act.closest('.rl-item'));
      if (act.dataset.act === 'in') { path = chain(it.dataset.id); render('in'); }
      else if (act.dataset.act === 'brief') openBrief(it, act);
      else if (act.dataset.act === 'here') toggleHere(it, act);
      return;
    }
    if (row && !t.closest('a') && !window.looprailLive) toggleDetail(row.parentNode);
  });
  root.addEventListener('keydown', function (e) {
    var t = /** @type {HTMLElement} */ (e.target);
    if ((e.key === 'Enter' || e.key === ' ') && t.classList && t.classList.contains('rl-row') && !window.looprailLive) { e.preventDefault(); toggleDetail(t.parentNode); }
  });
  // fit draws the line again for its width, such as when the live page's
  // trail panel shows or is dragged: its rows anew when the width changed
  // by much, keeping the stop the reader had open and the scroll, else
  // only the track.
  function fit() {
    if (!body.clientWidth || Math.abs(body.clientWidth - W) <= 40) { draw(); return; }
    var keep = openId, top = scroller.scrollTop;
    render(null);
    var it = keep && $$('.rl-item', list).filter(function (e) { return e.dataset.id === keep; })[0];
    if (it) { openDetail(it); draw(); drawn(); }
    scroller.scrollTop = top;
  }
  window.addEventListener('resize', function () { if (root.offsetParent) { fit(); sheet.classList.toggle('is-wide', root.clientWidth >= 900); } });
  // The observer fits the line on the next frame, so redrawing never
  // resizes the body inside the observer's own callback.
  var resizing = false;
  if (window.ResizeObserver) new ResizeObserver(function () {
    if (resizing) return;
    resizing = true;
    requestAnimationFrame(function () { resizing = false; fit(); });
  }).observe(body);

  // looprailLine is how page.js shows the line of a looprail, or hides it
  // in the other views, and how the live page paints the run on it.
  window.looprailLine = {
    sync: function (id, key) {
      document.body.dataset.lr = key || 'index';
      document.body.dataset.rail = id ? 'on' : 'off';
      if (!id) { closeBrief(false); return; }
      var data = load(id);
      if (data !== cur) { cur = data; path = []; render(null); }
      else fit();
    },
    steps: function (id) { return load(id).steps; },
    // draw draws the track again, for the live page after it marked the
    // stops with their states.
    draw: draw,
    // fit draws the rows anew when the column's width changed by much, for
    // the live page after it changed that width itself: the observer of the
    // body may come late, or not at all while no frame is drawn.
    fit: fit,
    // inside is the paths of the steps directly inside the looprail step
    // drawn at path, in the looprail shown.
    inside: function (p) {
      var s = cur && cur.steps.filter(function (t) { return t.path === p; })[0];
      return s ? inner(s).map(function (t) { return t.path; }).filter(Boolean) : [];
    },
    // busy is whether the person has a stop's detail, an item's own
    // line, a brief or the modal of In and out open.
    busy: function () { return !!$('.rl-row.is-open, .rl-fe .is-open') || !sheet.hidden || !!(window.looprailIO && window.looprailIO.isOpen()); },
    // step is the step of the looprail shown with the id, and kids the
    // steps directly inside the looprail step with the id, its inputs
    // left out, as the live page draws the rows of their items.
    step: function (id) { return cur ? step(id) || null : null; },
    kids: function (id) { return cur && step(id) ? inner(step(id)) : []; },
    // stepAt is the step of the looprail shown drawn at a page path.
    stepAt: function (p) { return cur && cur.steps.filter(function (t) { return t.path === p; })[0] || null; },
    reveal: reveal
  };
});
