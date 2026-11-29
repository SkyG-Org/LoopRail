// live-where.js makes the identity line of the live page's header work,
// once live.js filled it. A path chip, a button, shows its path relative
// to the folder the run started in, in a tip under it, while the pointer
// is on it or it has the focus; a click, or Enter or Space, copies its absolute path and
// flashes "copied", and a screen reader hears it. A click on the
// description, or Enter or Space on it, opens it to its full text and
// closes it again; its title keeps the full text too.
(function () {
  'use strict';
  // FLASH is how long a chip says it copied, in milliseconds.
  var FLASH = 1200, timers = new WeakMap();

  // over is the chip the pointer is on, null when it is on none.
  var over = /** @type {HTMLElement | null} */ (null);

  function chipOf(t) {
    var e = /** @type {Element | null} */ (t instanceof Element ? t : null);
    return /** @type {HTMLButtonElement | null} */ (e && e.closest('.top .runchips .pathchip'));
  }

  // sync shows the tip of box's chips under the chip the pointer is on,
  // else the one with the focus, focused or the active element, and hides
  // it when neither is.
  function sync(box, focused) {
    var tip = /** @type {HTMLElement | null} */ (box && box.querySelector('.chiptip'));
    if (!tip) return;
    var f = focused === undefined ? document.activeElement : focused, c = over && box.contains(over) ? over : f instanceof HTMLElement && box.contains(f) && f.matches('.pathchip') ? f : null;
    tip.textContent = c ? c.dataset.rel || '' : '';
    tip.hidden = !tip.textContent;
    if (c && !tip.hidden) place(tip, c);
  }

  // place puts tip under chip c, starting at its left edge and moved left
  // only as far as it must to stay inside the line that holds it.
  function place(tip, c) {
    var host = /** @type {HTMLElement} */ (tip.offsetParent || document.body), hb = host.getBoundingClientRect(), cb = c.getBoundingClientRect();
    tip.style.left = '0px';
    var room = Math.max(0, hb.width - tip.offsetWidth);
    tip.style.left = Math.round(Math.max(0, Math.min(cb.left - hb.left, room))) + 'px';
    tip.style.top = Math.round(cb.bottom - hb.top + 6) + 'px';
  }

  function flash(c, ok) {
    clearTimeout(timers.get(c));
    if (!c.style.minWidth) c.style.minWidth = c.offsetWidth + 'px';
    c.textContent = ok ? 'copied' : 'not copied';
    c.classList.toggle('copied', ok);
    c.classList.toggle('uncopied', !ok);
    var box = c.closest('.runchips'), said = box && box.querySelector('.chipsaid');
    if (said) said.textContent = ok ? 'Copied the absolute path of ' + c.dataset.what + '.' : 'Could not copy the path of ' + c.dataset.what + ': ' + c.dataset.path;
    timers.set(c, setTimeout(function () {
      c.textContent = c.dataset.chip;
      c.classList.remove('copied', 'uncopied');
      c.style.minWidth = '';
      if (said) said.textContent = '';
    }, FLASH));
  }

  function copy(c) {
    var path = c.dataset.path || '';
    if (path) window.LooprailKit.copy(path).then(function (ok) { flash(c, ok); });
  }

  function toggle(lead) {
    var open = !lead.classList.contains('open');
    lead.classList.toggle('open', open);
    lead.setAttribute('aria-expanded', String(open));
  }

  function leadOf(t) {
    var e = /** @type {Element | null} */ (t instanceof Element ? t : null);
    return /** @type {HTMLElement | null} */ (e && e.closest('.top .vtitle .lead[aria-expanded]'));
  }

  document.addEventListener('click', function (e) {
    var c = chipOf(e.target);
    if (c) { copy(c); return; }
    var lead = leadOf(e.target), sel = window.getSelection();
    // Selecting part of the description to copy it leaves it as it is.
    if (lead && !(sel && !sel.isCollapsed && lead.contains(sel.anchorNode))) toggle(lead);
  });
  document.addEventListener('keydown', function (e) {
    var lead = leadOf(e.target);
    if (lead && e.target === lead && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); toggle(lead); }
  });
  document.addEventListener('mouseover', function (e) { var c = chipOf(e.target); if (c) { over = c; sync(c.closest('.runchips')); } });
  document.addEventListener('mouseout', function (e) {
    var c = chipOf(e.target);
    if (!c || c.contains(/** @type {Node} */ (e.relatedTarget))) return;
    if (over === c) over = null;
    sync(c.closest('.runchips'));
  });
  document.addEventListener('focusin', function (e) { var c = chipOf(e.target); if (c) sync(c.closest('.runchips'), c); });
  document.addEventListener('focusout', function (e) {
    var c = chipOf(e.target);
    if (c) sync(c.closest('.runchips'), e.relatedTarget);
  });
})();
