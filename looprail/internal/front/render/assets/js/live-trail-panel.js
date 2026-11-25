// live-trail-panel.js is the frame of the trail beside the Line view: a
// sidebar on the right on a desktop, whose left edge drags its width, and a
// sheet at the bottom on a phone, whose handle drags it to peek, half or
// full. Both collapse. It shows nothing by itself: it stays hidden until
// something mounts in it, as window.looprailPanel.
//
//   mount()           Shows the frame; answers { head, body }, where to put
//                     a title and controls, and what scrolls.
//   collapse(), open(), collapsed()
//   width()           The sidebar's width in pixels.
//   sheet(), sheet(s) The phone sheet's state: peek, half or full.
//   peek(what)        What the peek bar says: text or a node.
//
// It dispatches looprail-panel on document, with { width, collapsed,
// sheet }, when one of them changes. The width and whether it is collapsed
// last in localStorage.
window.looprailPanel = (function () {
  'use strict';
  var MIN = 300, DEFAULT = 460, SNAP = 240, SHUT = 44, PEEK = 52, STEP = 20, FAST = 80;
  var WIDTH_KEY = 'looprail-trail-width', SHUT_KEY = 'looprail-trail-collapsed';
  var phone = window.matchMedia('(max-width: 899px)');
  var host = null, el = null, grip = null, badge = null, handle = null, peekText = null, head = null, body = null;
  var width = DEFAULT, shut = false, state = 'peek', shown = false, told = '';

  function stored(key) { try { return localStorage.getItem(key); } catch (e) { return null; } }
  function store(key, value) { try { localStorage.setItem(key, value); } catch (e) { /* the choice lasts until the page reloads */ } }
  function maxWidth() { return Math.max(MIN, Math.round(window.innerWidth * 0.7)); }
  function clamp(w) { return Math.max(MIN, Math.min(maxWidth(), Math.round(w))); }

  function tell() {
    var now = width + ' ' + shut + ' ' + state;
    if (now === told) return;
    told = now;
    document.dispatchEvent(new CustomEvent('looprail-panel', { detail: { width: width, collapsed: shut, sheet: state } }));
  }

  function paint() {
    if (!el) return;
    el.style.setProperty('--lp-w', width + 'px');
    host.classList.toggle('lp-shut', shut);
    host.dataset.lpSheet = state;
    grip.setAttribute('aria-valuemax', maxWidth());
    grip.setAttribute('aria-valuenow', shut ? MIN : width);
    grip.setAttribute('aria-valuetext', shut ? 'collapsed' : width + ' pixels');
    handle.setAttribute('aria-label', 'The trail, ' + state + ': drag or tap to resize');
    if (shown) tell();
  }

  function setWidth(w, save) {
    width = clamp(w);
    if (save) store(WIDTH_KEY, String(width));
    paint();
  }
  function setShut(off, save) {
    shut = !!off;
    if (save) store(SHUT_KEY, shut ? '1' : '');
    paint();
  }
  function setSheet(s) {
    if (s !== 'peek' && s !== 'half' && s !== 'full') return;
    state = s;
    paint();
  }
  function cycle() { setSheet(state === 'peek' ? 'half' : state === 'half' ? 'full' : 'peek'); }

  function say(text, snap) {
    badge.hidden = !text;
    badge.textContent = text || '';
    badge.classList.toggle('is-snap', !!snap);
  }

  // The grip: a drag below SNAP shuts the sidebar, and a drag out of the
  // shut edge opens it again.
  var drag = null;
  function gripDown(e) {
    if (e.button) return;
    e.preventDefault();
    try { grip.setPointerCapture(e.pointerId); } catch (x) { /* a synthetic pointer has nothing to capture */ }
    drag = { x: e.clientX, w: shut ? SHUT : width };
    host.classList.add('lp-dragging');
  }
  function gripMove(e) {
    if (!drag) return;
    var raw = drag.w + drag.x - e.clientX;
    if (raw < SNAP) { setShut(true); say('release: collapse', true); return; }
    setShut(false);
    setWidth(raw);
    say(width + 'px' + (raw < MIN ? ' · min' : width >= maxWidth() ? ' · max' : ''));
  }
  function gripUp() {
    if (!drag) return;
    drag = null;
    host.classList.remove('lp-dragging');
    say('');
    setWidth(width, true);
    setShut(shut, true);
  }
  function gripKey(e) {
    var step = e.shiftKey ? FAST : STEP;
    switch (e.key) {
      case 'ArrowLeft': if (shut) setShut(false, true); else setWidth(width + step, true); break;
      case 'ArrowRight': if (shut) break; if (width - step < MIN) setShut(true, true); else setWidth(width - step, true); break;
      case 'Enter': case ' ': setShut(!shut, true); break;
      case 'Home': setShut(false, true); setWidth(MIN, true); break;
      case 'End': setShut(false, true); setWidth(maxWidth(), true); break;
      default: return;
    }
    e.preventDefault();
    e.stopPropagation();
  }

  // The sheet's handle: a drag sets its height and snaps on release to
  // the nearest state; a tap cycles the states.
  var pull = null;
  function handleDown(e) {
    if (!phone.matches || e.button || e.target.closest('.lp-fold')) return;
    try { handle.setPointerCapture(e.pointerId); } catch (x) { /* a synthetic pointer has nothing to capture */ }
    pull = { y: e.clientY, h: el.offsetHeight, moved: false };
    host.classList.add('lp-pulling');
  }
  function handleMove(e) {
    if (!pull) return;
    var dy = pull.y - e.clientY;
    if (Math.abs(dy) > 6) pull.moved = true;
    if (pull.moved) el.style.height = Math.max(PEEK, Math.min(host.clientHeight, pull.h + dy)) + 'px';
  }
  function handleUp() {
    if (!pull) return;
    var moved = pull.moved, h = el.offsetHeight, room = host.clientHeight;
    pull = null;
    host.classList.remove('lp-pulling');
    el.style.height = '';
    if (!moved) { cycle(); return; }
    var snaps = { peek: PEEK, half: room * 0.55, full: room }, best = 'peek';
    Object.keys(snaps).forEach(function (s) { if (Math.abs(snaps[s] - h) < Math.abs(snaps[best] - h)) best = s; });
    setSheet(best);
  }

  function on(target, events, fn) { events.split(' ').forEach(function (ev) { target.addEventListener(ev, fn); }); }

  function build() {
    if (el) return true;
    host = document.querySelector('.railhost');
    if (!host) return false;
    var chevron = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3l5 5-5 5"/></svg>';
    var fold = '<button type="button" class="lp-fold" aria-label="Collapse the trail" title="Collapse the trail">' + chevron +
      '<svg class="lp-min" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 12.5h9"/></svg></button>';
    host.insertAdjacentHTML('beforeend',
      '<aside class="lp" data-el="trail" aria-label="The trail of the run" hidden>' +
      '<div class="lp-grip" data-el="trail-grip" role="separator" tabindex="0" aria-orientation="vertical" aria-label="Resize the trail" aria-valuemin="' + MIN + '"' +
      ' title="Drag to resize · double-click resets · arrows, Enter, Home and End when focused"><span class="lp-wd" hidden></span></div>' +
      '<div class="lp-peek" data-el="trail-sheet" role="button" tabindex="0"><span class="lp-peek-t"></span><span class="lp-peek-a">' + chevron + '</span>' + fold + '</div>' +
      '<div class="lp-top"><div class="lp-head"></div>' + fold + '</div>' +
      '<div class="lp-body"></div>' +
      '<button type="button" class="lp-open" aria-label="Open the trail" title="Open the trail">Trail</button>' +
      '</aside>');
    el = host.lastElementChild;
    grip = el.querySelector('.lp-grip');
    badge = el.querySelector('.lp-wd');
    handle = el.querySelector('.lp-peek');
    peekText = el.querySelector('.lp-peek-t');
    head = el.querySelector('.lp-head');
    body = el.querySelector('.lp-body');
    var w = parseInt(stored(WIDTH_KEY), 10);
    width = clamp(isNaN(w) ? DEFAULT : w);
    shut = stored(SHUT_KEY) === '1';

    on(grip, 'pointerdown', gripDown);
    on(grip, 'pointermove', gripMove);
    on(grip, 'pointerup pointercancel lostpointercapture', gripUp);
    on(grip, 'dblclick', function () { setShut(false, true); setWidth(DEFAULT, true); });
    on(grip, 'keydown', gripKey);
    on(handle, 'pointerdown', handleDown);
    on(handle, 'pointermove', handleMove);
    on(handle, 'pointerup pointercancel lostpointercapture', handleUp);
    on(handle, 'keydown', function (e) {
      if (e.target !== handle || (e.key !== 'Enter' && e.key !== ' ')) return;
      e.preventDefault();
      cycle();
    });
    on(el, 'click', function (e) {
      if (e.target.closest('.lp-fold')) setShut(true, true);
      else if (e.target.closest('.lp-open')) setShut(false, true);
    });
    on(window, 'resize', function () { if (el) setWidth(width); });
    paint();
    return true;
  }

  window.LooprailKit.ready(build);

  return {
    mount: function () {
      if (!build()) return null;
      if (!shown) {
        shown = true;
        el.hidden = false;
        host.classList.add('has-lp');
        paint();
      }
      return { head: head, body: body };
    },
    collapse: function () { if (el) setShut(true, true); },
    open: function () { if (el) setShut(false, true); },
    collapsed: function () { return shut; },
    width: function () { return width; },
    sheet: function (s) { if (s !== undefined && el) setSheet(s); return state; },
    peek: function (what) {
      if (!build()) return;
      if (what && what.nodeType) peekText.replaceChildren(what);
      else peekText.textContent = what == null ? '' : String(what);
    }
  };
})();
