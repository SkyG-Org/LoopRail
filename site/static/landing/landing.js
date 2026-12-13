// The landing page's own script, cut from site/index.html: the ride of the
// robot down the page, the hero's tour, the mock of the run page, the Line
// figure's callouts and the install command that names the host. site.js
// gives the Theme button and its dialog.
(function () {
  'use strict';
  // K draws the step kinds as render's kit does: esc and mini are copied
  // from looprail/internal/front/ts/common/escape.ts and kit.ts, so a
  // kind looks the same here as on a page looprail render wrote.
  var K = (function () {
    var entities = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };
    function esc(s) { return String(s == null ? '' : s).replace(/[&<>"]/g, function (c) { return entities[c]; }); }
    function mini(kind, px) {
      var f = 'var(--f-' + esc(kind) + ')', g;
      if (kind === 'agent')
        g = '<rect x="3" y="3" width="26" height="26" rx="4" fill="' + f + '"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>';
      else if (kind === 'shell-gate')
        g = '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="' + f + '" stroke="color-mix(in srgb, ' + f + ' 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>';
      else if (kind === 'inputs')
        g = '<rect x="8" y="2" width="16" height="26" rx="3" fill="' + f + '"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>';
      else if (kind === 'looprail')
        g = '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ' + f + ' 16%, var(--panel))" stroke="' + f + '" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>';
      else
        g = '<rect x="2" y="7" width="28" height="18" rx="9" fill="' + f + '"/><use class="ic" href="#icon-' + esc(kind) + '" x="9" y="9" width="14" height="14"/>';
      return '<svg class="mini k-' + esc(kind) + '" width="' + (px || 28) + '" height="' + (px || 28) + '" viewBox="0 0 32 32" aria-hidden="true">' + g + '</svg>';
    }
    return { esc: esc, mini: mini };
  })();
  var reduced = matchMedia('(prefers-reduced-motion: reduce)').matches;
  /** @returns {any} */
  function $(id) { return document.getElementById(id); }

  // The shapes the markup leaves to the kit.
  [].forEach.call(document.querySelectorAll('[data-mini]'), function (el) { el.innerHTML = K.mini(el.dataset.mini, Number(el.dataset.px) || 28); });

  // Served from the site, the install command names the host it came from.
  if (/^https?:$/.test(location.protocol)) $('install-cmd').textContent = 'curl -fsSL ' + new URL('install.sh', location.href).href + ' | sh\nlooprail install';

  // The ride: one rail from the top of the page, through the hero's stops, around and down the gutter past each section's chip.
  var page = $('page'), rail = $('rail'), sections = [].slice.call(document.querySelectorAll('[data-chip]'));
  var stops = [
    { name: 'branch', kind: 'shell', sub: 'git switch -c' }, { name: 'code', kind: 'agent', sub: 'agent, opus' }, { name: 'checks', kind: 'shell-gate', sub: 'go test, exit 0' },
    { name: 'review', kind: 'agent-gate', sub: 'verdict = approve' }, { name: 'ship', kind: 'human', sub: 'a person decides' }];
  var R = 1.25, OFF = 30, HALF = 13 * R, total = 0, builtH = 0, builtW = 0, stageTop = 0, track, gone, hot, maskp, bot, body, pupil, axle, heroL = [], chipL = [], ringsHero = [], ringsChip = [], ptr = null;
  var cur = 0, from = 0, to = 0, t0 = 0, dur = 0, moving = false, dest = 0, leg = null, painted = '', active = -1, k = -1, dwell = 0, back = false;
  // At review the robot is rejected once and goes back to code, then ships.
  var plan = [{ i: 1 }, { i: 2 }, { i: 3, fail: true }, { i: 1, back: true }, { i: 2 }, { i: 3 }, { i: 4, end: true }, { i: 0, reset: true }];
  function ease(t) { return t < .5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2; }
  function stop(x, y, s, kind, cls) {
    return '<g class="stop ' + cls + '"><rect class="ring" x="' + (x - s / 2 - 5) + '" y="' + (y - s / 2 - 5) + '" width="' + (s + 10) + '" height="' + (s + 10) + '" rx="11"/>' +
      '<g class="shape" transform="translate(' + (x - s / 2) + ' ' + (y - s / 2) + ')">' + K.mini(kind, s) + '</g></g>';
  }
  // build draws the rail for the page as laid out now. A rebuild keeps the ride where it was: the stops' states, the section and the step of the tour, and a ride in progress goes on from where the robot is to its stop on the new track.
  function build() {
    var was = { hero: ringsHero.map(function (r) { return r.getAttribute('class'); }), chip: ringsChip.map(function (r) { return r.getAttribute('class'); }) };
    var ride = moving ? track.getPointAtLength(cur) : null, left = t0 + dur - performance.now();
    var pr = page.getBoundingClientRect(), narrow = innerWidth < 700, S = narrow ? 28 : 36, r = 18;
    var inr = document.querySelector('.in').getBoundingClientRect(), RX = inr.left - pr.left + parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--rx')) * 16;
    var st = $('stage').getBoundingClientRect(), sx = st.left - pr.left, sw = st.width, TY = st.top - pr.top + (narrow ? 36 : 56);
    // The loop's right leg stays far enough from the page's edge for the robot, which rides outside it, to stay on screen.
    var pad = narrow ? 26 : 64, tail = narrow ? 30 : 52, edge = pr.width - OFF - HALF - 4, x0 = sx + pad, x4 = Math.min(sx + sw - pad, edge - tail);
    var xs = stops.map(function (s, i) { return x0 + (x4 - x0) * i / (stops.length - 1); });
    var lastX = Math.min(edge, xs[4] + tail), RY = TY + (narrow ? 58 : 82), H = page.offsetHeight;
    var d = 'M' + RX + ' 0V' + (TY - r) + 'A' + r + ' ' + r + ' 0 0 0 ' + (RX + r) + ' ' + TY + 'H' + (lastX - r) + 'A' + r + ' ' + r + ' 0 0 1 ' + lastX + ' ' + (TY + r) +
      'V' + (RY - r) + 'A' + r + ' ' + r + ' 0 0 1 ' + (lastX - r) + ' ' + RY + 'H' + (RX + r) + 'A' + r + ' ' + r + ' 0 0 0 ' + RX + ' ' + (RY + r) + 'V' + H;
    var out = ['<defs><mask id="hotm" maskUnits="userSpaceOnUse" x="0" y="0" width="' + pr.width + '" height="' + H + '"><path id="maskp" d="' + d + '" fill="none" stroke="#fff" stroke-width="8"/></mask></defs>',
      '<path class="e" id="track" d="' + d + '"/>', '<path class="e gone" id="gone" d="' + d + '"/>', '<path class="e hot off" id="hot" d="' + d + '" mask="url(#hotm)"/>'];
    stops.forEach(function (s, i) { out.push(stop(xs[i], TY, S, s.kind, 'hero') + '<text class="lbl" x="' + xs[i] + '" y="' + (TY + S / 2 + 18) + '">' + s.name + '</text><text class="sub" x="' + xs[i] + '" y="' + (TY + S / 2 + 33) + '">' + s.sub + '</text>'); });
    // At a chip the robot waits just above it, its body clear of the heading's text.
    var chips = [];
    sections.forEach(function (sec, i) {
      if (i === 0) return;
      var h = sec.querySelector('h2').getBoundingClientRect(), y = h.top - pr.top + Math.min(h.height, 44) / 2;
      chips.push({ y: y, park: Math.min(h.height, 44) / 2 + HALF + 4 }); out.push(stop(RX, y, 32, sec.dataset.chip, 'chip st-pending'));
    });
    out.push('<g class="bot" id="bot"><line class="axle" id="axle" x1="0" y1="0" x2="0" y2="0"/><circle class="wheel" r="4.5"/><g id="body"><rect x="-13" y="-13" width="26" height="26" rx="4" fill="var(--f-agent)"/><path d="M-11 -13H11Q13 -13 13 -11V-6L-13 -9V-11Q-13 -13 -11 -13z" fill="var(--f-cap)"/><circle cx="4" cy="4" r="5" fill="var(--f-eye)"/><circle id="pupil" cx="3.2" cy="4.8" r="2.1" fill="var(--f-pupil)"/></g></g>');
    builtH = H; builtW = innerWidth; stageTop = st.top + scrollY; rail.setAttribute('width', pr.width); rail.setAttribute('height', H); rail.innerHTML = out.join('');
    track = $('track'); gone = $('gone'); hot = $('hot'); maskp = $('maskp'); bot = $('bot'); body = $('body'); pupil = $('pupil'); axle = $('axle'); total = track.getTotalLength();
    ringsHero = [].slice.call(rail.querySelectorAll('.stop.hero')); ringsChip = [].slice.call(rail.querySelectorAll('.stop.chip'));
    heroL = xs.map(function (x) { return lenAt(x, TY); }); chipL = chips.map(function (c) { return lenAt(RX, c.y) - c.park; });
    moving = false; leg = null; painted = '';
    if (active < 0) { cur = heroL[0]; return; }
    was.hero.forEach(function (c, i) { ringsHero[i].setAttribute('class', c); }); was.chip.forEach(function (c, i) { ringsChip[i].setAttribute('class', c); });
    if (ride) { cur = lenAt(ride.x, ride.y); go(dest, Math.max(250, left)); } else cur = to = spot(dest);
  }
  function lenAt(x, y) { var best = 0, bd = 1e12; for (var l = 0; l <= total; l += 3) { var p = track.getPointAtLength(l), dd = (p.x - x) * (p.x - x) + (p.y - y) * (p.y - y); if (dd < bd) { bd = dd; best = l; } } return best; }
  function state(list, i, st) { list[i].setAttribute('class', 'stop ' + (list === ringsHero ? 'hero' : 'chip') + (st ? ' st-' + st : '')); }
  // spot(n) is where the robot stops: the hero's stops are 0 to 4, the sections' chips 5 on.
  function spot(n) { return n < stops.length ? heroL[n] : chipL[n - stops.length]; }
  // go sends the robot to spot n. It rides there; with reduced motion it appears there at once, the leg it skipped stays lit, and it waits as long as the ride would have taken.
  function go(n, ms) {
    var L = spot(n), now = performance.now();
    dest = n; from = cur; to = L; t0 = now; dur = ms || Math.min(2400, Math.max(500, Math.abs(L - cur) / .9));
    if (!reduced) { moving = true; return; }
    leg = [Math.min(cur, L), Math.max(cur, L)]; cur = L; arrived(now); paint();
  }
  // paint draws the robot, the passed track and the hot span, and only when one of them or the eye changed.
  function paint() {
    if (!track) return;
    var key = cur + ' ' + to + ' ' + moving + ' ' + back + ' ' + leg + ' ' + (ptr ? ptr.x + ',' + ptr.y : '');
    if (key === painted) return; painted = key;
    var p = track.getPointAtLength(cur), q = track.getPointAtLength(Math.min(total, cur + 1)), tx = q.x - p.x, ty = q.y - p.y, n = Math.hypot(tx, ty) || 1, nx = ty / n, ny = -tx / n;
    bot.setAttribute('transform', 'translate(' + p.x + ' ' + p.y + ')'); axle.setAttribute('x2', nx * OFF); axle.setAttribute('y2', ny * OFF);
    body.setAttribute('transform', 'translate(' + nx * OFF + ' ' + ny * OFF + ') scale(' + R + ')');
    gone.setAttribute('stroke-dasharray', cur + ' ' + total);
    var span = moving ? [Math.min(cur, to), Math.max(cur, to)] : leg || [0, 0];
    maskp.setAttribute('stroke-dasharray', span[1] > span[0] ? '0 ' + span[0] + ' ' + (span[1] - span[0]) + ' ' + total : '0 ' + total);
    hot.classList.toggle('fail', back); hot.classList.toggle('off', !(span[1] > span[0]));
    if (ptr) { var ex = p.x + nx * OFF + 4 * R, ey = p.y + ny * OFF + 4 * R, dx = ptr.x - ex, dy = ptr.y - ey, d = Math.hypot(dx, dy) || 1, kk = Math.min(2.4, d / 40); pupil.setAttribute('cx', 4 + dx / d * kk); pupil.setAttribute('cy', 4 + dy / d * kk); }
  }
  function arrived(now) {
    if (active > 0) { state(ringsChip, active - 1, 'running'); return; }
    var p = plan[k], wait = reduced ? dur : 0;
    if (!p) { state(ringsHero, 0, 'running'); dwell = now + 900 + wait; return; }
    if (p.fail) state(ringsHero, 3, 'failed'); else if (p.reset) { ringsHero.forEach(function (r, i) { state(ringsHero, i, ''); }); state(ringsHero, 0, 'running'); } else state(ringsHero, p.i, 'running');
    if (!reduced) back = false;
    dwell = now + (p.end ? 2200 : p.fail ? 700 : 900) + wait;
  }
  function tourNext() {
    k = (k + 1) % plan.length; var p = plan[k], prev = k === 0 ? 0 : plan[k - 1].i;
    back = !!p.back;
    if (p.back) [1, 2].forEach(function (i) { state(ringsHero, i, ''); }); else if (!p.reset) state(ringsHero, prev, 'passed'); else ringsHero.forEach(function (r, i) { state(ringsHero, i, i === 4 ? 'passed' : ''); });
    go(p.i, p.reset ? 1400 : p.back ? 1100 : 900);
  }
  // A section's chip runs while the reader is in it, and the robot goes to it.
  function setActive(i) {
    if (i === active) return; active = i;
    ringsChip.forEach(function (r, j) { state(ringsChip, j, j < i - 1 ? 'passed' : j === i - 1 ? '' : 'pending'); });
    back = false;
    if (i === 0) { k = -1; ringsHero.forEach(function (r, j) { state(ringsHero, j, ''); }); go(0); }
    else { ringsHero.forEach(function (r, j) { state(ringsHero, j, 'passed'); }); go(stops.length + i - 1); }
  }
  // The reader is in the last section whose top has passed a line 42% down the window, or the top of the hero's rail
  // if that is higher, so the hero's tour plays at the top of the page however tall the window; at the page's foot, the last section.
  function onScroll() {
    var y = Math.min(innerHeight * .42, stageTop), a = 0;
    sections.forEach(function (s, i) { if (s.getBoundingClientRect().top <= y) a = i; });
    if (scrollY > 0 && scrollY + innerHeight >= document.documentElement.scrollHeight - 2) a = sections.length - 1;
    setActive(a);
  }
  function frame(now) {
    if (moving) { var t = Math.min(1, (now - t0) / dur); cur = from + (to - from) * ease(t); if (t >= 1) { moving = false; arrived(now); } }
    else if (active === 0 && now > dwell) tourNext();
    paint(); requestAnimationFrame(frame);
  }
  var rt; function rebuild() { clearTimeout(rt); rt = setTimeout(function () { build(); onScroll(); paint(); draw(); }, 60); }
  build(); onScroll(); paint(); addEventListener('scroll', onScroll, { passive: true }); addEventListener('load', rebuild);
  // A phone's address bar showing or hiding resizes the window but not the page: that moves only the reading line.
  addEventListener('resize', function () { if (innerWidth !== builtW || page.offsetHeight !== builtH) rebuild(); else onScroll(); });
  // The page can grow without the window changing, as when a disclosure opens: the chips follow their headings.
  if (window.ResizeObserver) new ResizeObserver(function () { if (page.offsetHeight !== builtH) rebuild(); }).observe(page);
  // A disclosure's toggle comes as a task of its own, while a ResizeObserver hears the change only at a frame, which a hidden window may not draw for long.
  page.querySelectorAll('details').forEach(function (d) { d.addEventListener('toggle', function () { if (page.offsetHeight !== builtH) rebuild(); }); });
  requestAnimationFrame(frame);
  addEventListener('pointermove', function (ev) { var m = rail.getScreenCTM(); if (!m) return; var pt = rail.createSVGPoint(); pt.x = ev.clientX; pt.y = ev.clientY; ptr = pt.matrixTransform(m.inverse()); paint(); });

  // Watch it: a condensed mock of run --web, looping. The Trail's tags are the run page's.
  var steps = [
    { n: 'branch', k: 'shell', d: 'Makes the branch for the change.' }, { n: 'code', k: 'agent', d: 'An agent fixes the issue on the branch.' },
    { n: 'checks', k: 'shell-gate', d: 'The tests must pass; on_fail = "code".' }, { n: 'lint', k: 'shell-gate', d: 'go vet must pass.' },
    { n: 'review', k: 'agent-gate', d: 'A reviewer reads the diff; accept = "approve".' }, { n: 'ship', k: 'human', d: 'Asks a person whether to merge.' }];
  var mon = $('mon'), mlist = $('mlist'), trail = $('trail'), msvg = $('msvg'), runstate = $('runstate'), pauseB = $('pause'), killB = $('kill');
  var items = {}, groups = {}, calls = {}, tokens = 0, added = 0, removed = 0, read = 0, newc = 0, sec = 0, mi = 0;
  var timer = 0, over = false, pausing = false, paused = false, killed = false, armed = 0;
  mlist.innerHTML = steps.map(function (s) { return '<div class="rl-item st-pending" id="it-' + s.n + '"><div class="rl-row">' + K.mini(s.k, 30) + '<div class="rl-tx"><div class="rl-l1"><span class="rl-name">' + s.n + '</span><span class="rl-st st-pending">pending</span></div><div class="rl-ds">' + K.esc(s.d) + '</div><div class="rl-live"></div></div></div></div>'; }).join('');
  steps.forEach(function (s) { items[s.n] = $('it-' + s.n); });
  function stateOf(n) { return items[n].className.match(/st-(\w+)/)[1]; }
  function set(n, st, note, time) {
    var it = items[n]; it.className = 'rl-item st-' + st + (st === 'running' || st === 'asking' ? ' is-active' : '');
    var chip = it.querySelector('.rl-st'); chip.className = 'rl-st st-' + st; chip.textContent = st + (time ? ' · ' + time : '');
    if (note != null) it.querySelector('.rl-live').textContent = note;
    var c = {}; steps.forEach(function (s) { var x = stateOf(s.n); c[x] = (c[x] || 0) + 1; });
    $('sum').textContent = steps.length + ' steps · ' + Object.keys(c).map(function (x) { return c[x] + ' ' + x; }).join(' · ');
    draw(); look();
  }
  function pill(text, st) { runstate.className = 'runstate st-' + st; runstate.textContent = text; }
  // rec adds one record to the Trail: its tag, its text and, for a call, its end (⋯ while it runs, ✓ or ✗ when it ended).
  function rec(n, tag, text, tail, bad) {
    var g = groups[n]; if (!g) { g = groups[n] = document.createElement('div'); g.className = 'tr-g'; g.innerHTML = '<div class="tr-gh"></div>'; g.firstChild.textContent = n; trail.appendChild(g); }
    g.firstChild.className = 'tr-gh st-' + stateOf(n);
    var r = document.createElement('div'); r.className = 'tr-r' + (bad ? ' bad' : ''); r.innerHTML = '<span class="tg"></span><span class="tx"></span><span class="tl"></span>';
    r.children[0].textContent = tag; r.children[1].textContent = text; r.children[2].textContent = tail || ''; g.appendChild(r);
    if (tail === '⋯') calls[n] = r;
    newc++; $('newpill').textContent = newc + ' new'; trail.scrollTop = trail.scrollHeight;
  }
  function ended(n, tail, bad) { var r = calls[n]; if (!r) return; r.children[2].textContent = tail; r.classList.toggle('bad', !!bad); delete calls[n]; }
  function divider(text) { var d = document.createElement('div'); d.className = 'tr-div'; d.textContent = text; trail.appendChild(d); trail.scrollTop = trail.scrollHeight; }
  function draw() {
    var br = $('mbody').getBoundingClientRect();
    if (!br.width) return;
    var ys = steps.map(function (s) { var m = items[s.n].querySelector('.mini').getBoundingClientRect(); return { y: m.top + m.height / 2 - br.top, x: m.left + m.width / 2 - br.left, st: stateOf(s.n) }; });
    msvg.setAttribute('width', br.width); msvg.setAttribute('height', br.height);
    var x0 = ys[0].x, last = ys.length - 1, out = ['<path class="e" d="M' + x0 + ' ' + ys[0].y + 'V' + ys[last].y + '"/>'], done = -1;
    ys.forEach(function (p, i) { if (p.st === 'passed') done = i; });
    if (done > 0) out.push('<path class="e gone" d="M' + x0 + ' ' + ys[0].y + 'V' + ys[done].y + '"/>');
    ys.forEach(function (p, i) { if (i > 0 && (p.st === 'running' || p.st === 'asking' || p.st === 'failed')) out.push('<path class="e rl-lane st-' + p.st + '" d="M' + x0 + ' ' + ys[i - 1].y + 'V' + p.y + '"/>'); });
    if (ys[2].st === 'failed') out.push('<path class="e fail" d="M' + (x0 - 14) + ' ' + ys[2].y + 'C' + (x0 - 40) + ' ' + ys[2].y + ' ' + (x0 - 40) + ' ' + ys[1].y + ' ' + (x0 - 14) + ' ' + ys[1].y + '"/>');
    msvg.innerHTML = out.join('');
  }
  // The robot in the Line's head looks at the stop the run is at.
  function look() {
    var act = document.querySelector('.rl-item.is-active .mini, .rl-item.st-failed .mini'), p = $('mpupil'), e = p.ownerSVGElement.getBoundingClientRect();
    if (!act) { p.setAttribute('cx', 19.2); p.setAttribute('cy', 20.8); return; }
    var a = act.getBoundingClientRect(), dx = a.left + a.width / 2 - (e.left + e.width * .64), dy = a.top + a.height / 2 - (e.top + e.height * .64), d = Math.hypot(dx, dy) || 1;
    p.setAttribute('cx', 20 + dx / d * 2.4); p.setAttribute('cy', 20 + dy / d * 2.4);
  }
  function tok(n) { tokens = n; $('tokens').textContent = tokens.toLocaleString('en') + ' tokens'; $('changes').textContent = 'changes: +' + added + ' -' + removed + ', ' + read + ' files read'; }
  function reset() {
    over = killed = pausing = paused = false; sec = 0; added = removed = read = newc = 0; tok(0); trail.innerHTML = ''; groups = {}; calls = {}; $('newpill').textContent = '0 new'; $('clock').textContent = '0:00';
    steps.forEach(function (s) { set(s.n, 'pending', '', ''); }); pill('running', 'running'); mon.classList.remove('killed');
    pauseB.hidden = killB.hidden = false; pauseB.textContent = 'Pause'; killB.textContent = 'Kill'; killB.classList.remove('armed');
    var b = $('mbody'); b.classList.remove('is-in-r'); void b.offsetWidth; b.classList.add('is-in-r'); mi = 0;
  }
  /** @type {Array<[number, () => void]>} */
  var tl = [
    [300, function () { set('branch', 'running', 'git switch -c feature/222/spec-versioning', '0:00'); rec('branch', '$', 'git switch -c feature/222/spec-versioning', '⋯'); }],
    [900, function () { ended('branch', '✓'); set('branch', 'passed', '', '0:01'); set('code', 'running', 'claude-agent-acp opus · loop 1', '0:01'); rec('code', 'think', 'The loader has to read spec_version first.'); }],
    [1200, function () { rec('code', 'tool', 'Read internal/spec/load.go', '✓'); rec('code', 'file', 'internal/spec/load.go'); set('code', 'running', 'Read internal/spec/load.go'); read++; tok(1842); }],
    [1200, function () { rec('code', 'tool', 'Edit internal/spec/load.go', '✓'); added += 31; removed += 4; tok(5120); set('code', 'running', 'Edit internal/spec/load.go'); }],
    [1200, function () { rec('code', 'msg', 'The loader reads spec_version and refuses a higher major.'); set('code', 'passed', 'The loader reads spec_version and refuses a higher major.', '0:08');
      set('checks', 'running', 'go test ./...', '0:08'); rec('checks', '$', 'go test ./...', '⋯'); set('lint', 'running', 'go vet ./...', '0:08'); rec('lint', '$', 'go vet ./...', '⋯'); }],
    [1500, function () { ended('lint', '✓'); set('lint', 'passed', '', '0:09'); ended('checks', '✗ exit 1', true); rec('checks', 'out', '--- FAIL: TestLoadVersion (0.01s)', '✗', true); set('checks', 'failed', 'exit 1 · sends the run back to code', '0:11'); }],
    [1400, function () { divider('⟲ checks sent the run back to code · 1 of 5'); set('checks', 'pending', '', ''); set('lint', 'pending', '', '');
      set('code', 'running', 'claude-agent-acp opus · loop 2 · fixing TestLoadVersion', '0:13'); rec('code', 'tool', 'Edit internal/spec/load_test.go', '✓'); added += 6; removed += 2; tok(9810); }],
    [1300, function () { set('code', 'passed', 'Fixed the version test.', '0:16'); set('checks', 'running', 'go test ./...', '0:16'); rec('checks', '$', 'go test ./...', '⋯'); set('lint', 'running', 'go vet ./...', '0:16'); rec('lint', '$', 'go vet ./...', '⋯'); }],
    [1300, function () { ended('checks', '✓'); ended('lint', '✓'); set('checks', 'passed', 'exit 0 · accepted', '0:19'); set('lint', 'passed', '', '0:18'); set('review', 'running', 'claude-agent-acp sonnet · reading the diff', '0:19'); read++; }],
    [1400, function () { rec('review', 'msg', 'verdict: approve'); set('review', 'passed', 'verdict = approve · accepted', '0:23'); tok(12950);
      set('ship', 'asking', 'Merge feature/222/spec-versioning into main? · merge / hold', '0:23'); rec('ship', 'ask', 'Merge feature/222/spec-versioning into main?'); }],
    [2400, function () { rec('ship', 'answer', 'merge'); set('ship', 'passed', 'answer: merge', '0:26'); over = true; pill('passed', 'passed'); pauseB.hidden = killB.hidden = true; }],
    [3200, reset]
  ];
  function schedule() { timer = setTimeout(fire, tl[mi][0]); }
  function fire() {
    timer = 0;
    if (pausing) { pausing = false; paused = true; pill('paused', 'asking'); return; }
    var e = tl[mi]; mi = (mi + 1) % tl.length; e[1](); if (!killed) schedule();
  }
  // Pause lets the running step finish and starts nothing new: the pill reads pausing, then paused, and the button Resume.
  pauseB.addEventListener('click', function () {
    if (over || killed) return;
    if (paused) { paused = false; pauseB.textContent = 'Pause'; pill('running', 'running'); if (!reduced) fire(); return; }
    if (pausing) { pausing = false; pauseB.textContent = 'Pause'; pill('running', 'running'); return; }
    pauseB.textContent = 'Resume';
    if (timer) { pausing = true; pill('pausing', 'asking'); } else { paused = true; pill('paused', 'asking'); }
  });
  // Kill asks first, then ends the run at once; the run keeps its checkpoint, and Replay starts the mock again.
  killB.addEventListener('click', function () {
    if (killed) { reset(); if (!reduced) schedule(); return; }
    if (!armed) { killB.textContent = 'Kill the run?'; killB.classList.add('armed'); armed = setTimeout(function () { armed = 0; killB.textContent = 'Kill'; killB.classList.remove('armed'); }, 4000); return; }
    clearTimeout(armed); armed = 0; clearTimeout(timer); timer = 0; killed = true; pausing = paused = false;
    steps.forEach(function (s) { var st = stateOf(s.n); if (st === 'running' || st === 'asking') { ended(s.n, '✗ killed', true); set(s.n, 'failed', 'killed', ''); } });
    divider('looprail: a person killed the run'); pill('killed', 'failed'); mon.classList.add('killed');
    pauseB.hidden = true; killB.classList.remove('armed'); killB.textContent = 'Replay';
  });
  setInterval(function () { if (!over && !killed && !reduced) { sec++; $('clock').textContent = Math.floor(sec / 60) + ':' + ('0' + sec % 60).slice(-2); } }, 1000);
  draw();
  if (reduced) { tl[0][1](); tl[1][1](); tl[2][1](); $('clock').textContent = '0:03'; } else schedule();
  addEventListener('resize', draw);

  // Read a looprail: hovering or focusing a callout dims the rest of the figure and highlights the TOML it comes from.
  var fig = $('fig'), all = [].slice.call(document.querySelectorAll('[data-n]'));
  function hi(n) { fig.classList.toggle('has-hi', !!n); all.forEach(function (el) { el.classList.toggle('hi', !!n && el.dataset.n === n); }); }
  function show(el) {
    var t = document.querySelector('pre [data-n="' + el.dataset.n + '"]');
    if (!t || fig.contains(el)) return;
    t.scrollIntoView({ block: 'center', behavior: reduced ? 'auto' : 'smooth' });
    document.querySelectorAll('pre [data-n="' + el.dataset.n + '"]').forEach(function (s) { s.classList.remove('flash'); void /** @type {HTMLElement} */ (s).offsetWidth; s.classList.add('flash'); });
  }
  all.forEach(function (el) {
    el.addEventListener('mouseenter', function () { hi(el.dataset.n); }); el.addEventListener('mouseleave', function () { hi(null); });
    el.addEventListener('focus', function () { hi(el.dataset.n); }); el.addEventListener('blur', function () { hi(null); });
    el.addEventListener('click', function () { show(el); });
    el.addEventListener('keydown', function (ev) { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); show(el); } });
  });
})();
