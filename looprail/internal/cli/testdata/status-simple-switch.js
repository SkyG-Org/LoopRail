// status-simple-switch.js feeds the Expert page status --web served the
// snapshot it gave, from window.statusFed, and checks its header: one
// selector of the views, before the theme toggle, whose Simple leads to
// simple, with Expert marked on the Line, where the address opens the
// step; its entries in one row, each at least 44px high; Setup and Expert
// change the view in place, with no page load, though the page is not at
// expert, as at <token>/; and nothing of the header past the window's
// right edge, which the test makes a phone's. It runs after
// testdata/live-prelude.js of the render package.
document.addEventListener('DOMContentLoaded', async function () {
 const fed = window.statusFed;
 const mode = () => document.body.dataset.mode;
 await until(() => document.body.dataset.rail === 'on' && $('header.top .pageswitch'), 'the Line view');
 window.searchRecords = fed.records;
 await send(fed.snapshot);
 const navs = $$('[data-el="view-selector"]');
 check(navs.length === 1 && !$('.modes'), 'the page has ' + navs.length + ' selectors of the views, or a nav of modes');
 const nav = navs[0];
 const entry = to => $('a[data-to="' + to + '"]', nav);
 check($$('a', nav).map(a => a.textContent).join() === 'Simple,Expert,Setup', 'the selector reads ' + $$('a', nav).map(a => a.textContent).join());
 const simple = entry('simple');
 check(simple.getAttribute('href') === 'simple', 'Simple is ' + simple.outerHTML);
 check(nav.closest('header.top .hdr-right'), 'the selector is not in the title row');
 check(nav.compareDocumentPosition($('#theme-toggle')) & Node.DOCUMENT_POSITION_FOLLOWING, 'the selector comes after the theme toggle');
 await until(() => mode() === 'line', 'the Line');
 const on = $('.pageswitch [aria-current="page"]');
 check(on && on === entry('expert'), 'the selector does not mark Expert on the Line: ' + nav.outerHTML);
 const css = getComputedStyle(on);
 check(css.backgroundColor !== css.color, 'Expert is drawn ' + css.color + ' on ' + css.backgroundColor);
 const boxes = $$('a', nav).map(a => a.getBoundingClientRect());
 check(boxes.every(b => b.height >= 44 && Math.abs(b.top - boxes[0].top) < 1), 'the entries are ' + boxes.map(b => b.top + '+' + b.height).join(', '));
 const width = document.documentElement.clientWidth;
 check(document.documentElement.scrollWidth <= width, 'the page is ' + document.documentElement.scrollWidth + 'px wide in a window of ' + width);
 for (const e of $$('header.top > *, header.top .hdr-right > *, header.top .pageswitch > *')) {
  const box = e.getBoundingClientRect();
  check(box.width === 0 || box.right <= width + 0.5, 'the header\'s ' + e.className + ' ends at ' + box.right + 'px of ' + width);
 }

 // Setup and Expert change the view in place: the page does not load.
 window.stayed = true;
 click(entry('setup'));
 await until(() => mode() === 'setup', 'the Setup view');
 check(window.stayed && location.hash === '#overview~setup', 'Setup loaded ' + location.href);
 check(entry('setup').getAttribute('aria-current') === 'page' && !entry('expert').hasAttribute('aria-current'), 'the selector marks ' + nav.outerHTML);
 click(entry('expert'));
 await until(() => mode() === 'line', 'the Line view from Expert');
 check(window.stayed && entry('expert').getAttribute('aria-current') === 'page', 'Expert loaded the page, or is not marked');
 pass();
});
