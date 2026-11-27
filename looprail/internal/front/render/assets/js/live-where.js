// live-where.js makes the identity line of the live page's header work,
// once live.js filled it. A path chip, a button, shows its path relative
// to the folder the run started in while the pointer is on it or it has
// the focus; a click, or Enter or Space, copies its absolute path and
// flashes "copied", and a screen reader hears it. A click on the
// description, or Enter or Space on it, opens it to its full text and
// closes it again; its title keeps the full text too.
(function () {
  'use strict';
  // FLASH is how long a chip says it copied, in milliseconds.
  var FLASH = 1200, timers = new WeakMap();

  function chipOf(t) {
    var e = /** @type {Element | null} */ (t instanceof Element ? t : null);
    return /** @type {HTMLButtonElement | null} */ (e && e.closest('.top .runchips .pathchip'));
  }

  function tipOf(c) { var box = c.closest('.runchips'); return /** @type {HTMLElement | null} */ (box && box.querySelector('.chiptip')); }

  function show(c) {
    var tip = tipOf(c);
    if (!tip) return;
    tip.textContent = c.dataset.rel || '';
    tip.hidden = !tip.textContent;
  }

  function hide(c) {
    var tip = tipOf(c);
    if (tip) tip.hidden = true;
  }

  // pick copies text through a selected field, for a page the clipboard
  // API refuses, and answers whether it did.
  function pick(text) {
    var ta = document.createElement('textarea'), had = document.activeElement, ok = false;
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.append(ta);
    ta.select();
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    ta.remove();
    if (had instanceof HTMLElement) had.focus();
    return ok;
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
    if (!path) return;
    var fallback = function () { flash(c, pick(path)); };
    try { navigator.clipboard.writeText(path).then(function () { flash(c, true); }, fallback); } catch (e) { fallback(); }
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
  document.addEventListener('mouseover', function (e) { var c = chipOf(e.target); if (c) show(c); });
  document.addEventListener('mouseout', function (e) { var c = chipOf(e.target); if (c && !c.contains(/** @type {Node} */ (e.relatedTarget))) hide(c); });
  document.addEventListener('focusin', function (e) { var c = chipOf(e.target); if (c) show(c); });
  document.addEventListener('focusout', function (e) { var c = chipOf(e.target); if (c) hide(c); });
})();
