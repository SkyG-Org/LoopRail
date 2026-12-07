// status-simple-switch.js feeds the Expert page status --web served the
// snapshot it gave, from window.statusFed, and checks its header: one
// Simple link to simple, before the theme toggle, beside Expert marked as
// the page shown, and nothing of the header past the window's right edge,
// which the test makes a phone's. It runs after testdata/live-prelude.js
// of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 await until(() => document.body.dataset.rail === 'on' && $('.top .modes'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);
 const links = $$('[data-el="simple-switch"]');
 check(links.length === 1, 'the page has ' + links.length + ' switches to the simple page');
 const simple = links[0];
 check(simple.tagName === 'A' && simple.getAttribute('href') === 'simple' && simple.textContent === 'Simple', 'the switch is ' + simple.outerHTML);
 check(simple.closest('header.top'), 'the switch is not in the header');
 check(simple.compareDocumentPosition($('#theme-toggle')) & Node.DOCUMENT_POSITION_FOLLOWING, 'the switch comes after the theme toggle');
 const on = $('.pageswitch [aria-current="page"]');
 check(on && on.textContent === 'Expert', 'the switch does not mark Expert as the page shown');
 const css = getComputedStyle(on);
 check(css.backgroundColor !== css.color, 'Expert is drawn ' + css.color + ' on ' + css.backgroundColor);
 const width = document.documentElement.clientWidth;
 check(document.documentElement.scrollWidth <= width, 'the page is ' + document.documentElement.scrollWidth + 'px wide in a window of ' + width);
 for (const e of $$('header.top > *')) {
  const box = e.getBoundingClientRect();
  check(box.width === 0 || box.right <= width + 0.5, 'the header\'s ' + e.className + ' ends at ' + box.right + 'px of ' + width);
 }
 pass();
});
