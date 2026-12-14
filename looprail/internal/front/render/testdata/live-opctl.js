// live-opctl.js feeds the Expert page run --web serves a faked run with an
// operator, and the header's op part as the Simple page's view stream
// sends it, and checks the Ask Operator control there: the Simple page's
// own, in the Simple page's place, first in the title row's right, before
// the selector of the views, with the Simple page's look and no entry of
// its own in the selector;
// none before the part comes; its badge counts the updates new to this
// browser; Ask Operator opens the Ask Operator view, where the control
// reads Close Operator and is current, no entry of the selector is,
// and what the view shows is seen; Close Operator returns to the view it
// was opened from and keeps Expert as the mode last used; from the view,
// the selector's Expert opens the Line, in place, and its Simple leads to
// the Simple page; and back on the Line a new update
// counts again.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const ctl = () => $('header.top [data-op-open]');
 const badge = () => $('[data-op-new]', ctl());
 const cta = () => $('.opcta', ctl()).textContent;
  const sw = mode => $('header.top .pageswitch a[data-to="' + mode + '"]');
 const current = a => a.getAttribute('aria-current') === 'page';
 const run = 'r' + Date.now();
 // went is whether a click on the selector's Simple went on to the
 // Simple page: the page left it as a link, and this stops it there.
 let went = null;
 window.addEventListener('click', e => {
  if (!(e.target instanceof Element) || !e.target.closest('.pageswitch a[data-to="simple"]')) return;
  went = !e.defaultPrevented;
  e.preventDefault();
 });
 // op is the part as web/simple's op template draws it, for the updates marked
 // updates.
 const op = updates => '<button type="button" class="opctl op-watching" data-op-open data-updates="' + updates + '" data-run="' + run + '" title="Coding the parser.">\n' +
  '<svg class="opring" viewBox="0 0 48 48" width="44" height="44" aria-hidden="true"><g transform="rotate(-90 24 24)"><circle class="rtrack" cx="24" cy="24" r="20" pathLength="100"/></g><circle class="reye" cx="24" cy="24" r="9"/><circle class="rpupil" cx="24" cy="24" r="3.6"/></svg>\n' +
  '<span class="optext"><span class="opcta">Ask Operator</span><span class="sr">, the operator: </span><span class="opword">watching</span><span class="opline">Coding the parser.</span></span>\n' +
  '<span class="opnew" data-op-new hidden></span>\n</button>';
 // opened opens the Ask Operator view from the control.
 const opened = async () => {
  click($('.opcta', ctl()));
  await until(() => document.body.dataset.mode === 'operator' && visible($('.opview')), 'the Ask Operator view');
 };

 await until(() => $('header.top .hdr-right .pageswitch') && document.body.dataset.mode === 'line', 'the selector of the views');
 const right = $('header.top .hdr-right'), wrap = $('.opwrap', right);
 check(wrap && wrap.dataset.part === 'op' && !wrap.previousElementSibling && wrap.nextElementSibling.dataset.part === 'views' && wrap.nextElementSibling.nextElementSibling.id === 'theme-open',
  'the title row\'s right is not Ask Operator, the selector and the Theme button: ' + [...right.children].map(e => e.className).join(', '));
 check(!$('.opmode') && !$('.modes') && !sw('operator'), 'the Expert page has an Ask Operator link of its own');
 check(!ctl(), 'the control shows before the part came');
 check(current(sw('expert')) && !current(sw('simple')), 'the selector does not mark Expert: ' + $('.pageswitch').outerHTML);

 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: { state: 'running', ask: true } },
  steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running' }], requests: [], limits: {} });
 await sendParts({ op: op('1 2') });
 check(visible(ctl()) && cta() === 'Ask Operator', 'the control does not show, or reads ' + (ctl() && cta()));
 check(!ctl().hasAttribute('aria-pressed') && !ctl().hasAttribute('aria-current'), 'the control says the view shows');
 check(visible(badge()) && badge().textContent === '1 new', 'the badge says ' + badge().textContent);
 const look = getComputedStyle(ctl());
 check(look.cursor === 'pointer' && look.fontFamily === getComputedStyle(document.body).fontFamily && look.borderTopLeftRadius === '3px' && parseFloat(look.minHeight) === (innerWidth > 700 ? 40 : 44),
  'the control does not look as on the Simple page: ' + [look.cursor, look.fontFamily, look.borderTopLeftRadius, look.minHeight].join(' | '));
 const box = ctl().getBoundingClientRect();
 check(box.right <= innerWidth + 1 && box.left >= -1, 'the control runs off the screen: ' + box.left + ' to ' + box.right + ' of ' + innerWidth);

 // Expert, then Operator, then Close Operator: what the view shows is
 // seen, and Close Operator returns to the Line it was opened from.
 await opened();
 check(location.hash === '#overview~operator', 'the click went to ' + location.hash);
 check(ctl().getAttribute('aria-current') === 'page' && cta() === 'Close Operator', 'the control does not say the view shows: ' + cta());
 check(!current(sw('expert')) && !current(sw('simple')), 'the selector marks an entry on the view');
 check(!visible(badge()), 'the badge shows on the view: ' + badge().textContent);
 await sendParts({ op: op('1 2 3') });
 check(ctl().getAttribute('aria-current') === 'page' && !ctl().hasAttribute('aria-pressed') && cta() === 'Close Operator', 'the control drawn again lost its state');
 check(!visible(badge()), 'an update the view shows counts as new');
 click($('.opcta', ctl()));
 await until(() => document.body.dataset.mode === 'line', 'the Line view after Close Operator');
 check(location.hash === '#overview~line' && cta() === 'Ask Operator' && !ctl().hasAttribute('aria-current') && current(sw('expert')),
  'Close Operator went to ' + location.hash + ', and the control reads ' + cta());
 check(localStorage.getItem('looprail-mode') === 'expert', 'the mode last used is ' + localStorage.getItem('looprail-mode'));

 // Opened from Setup, Close Operator returns to Setup.
 location.hash = '#overview~setup';
 await until(() => document.body.dataset.mode === 'setup', 'the Setup view');
 await opened();
 click($('.opcta', ctl()));
 await until(() => document.body.dataset.mode === 'setup', 'the Setup view after Close Operator');
 check(location.hash === '#overview~setup', 'Close Operator went to ' + location.hash);

 // From the view, the selector's Expert opens the Line, in place.
 await opened();
 window.stayed = true;
 click(sw('expert'));
 await until(() => document.body.dataset.mode === 'line', 'the Line after Expert');
 check(window.stayed && location.hash === '#overview~line' && current(sw('expert')) && cta() === 'Ask Operator', 'Expert went to ' + location.hash + ' and left the control reading ' + cta());

 // From the view, the selector's Simple leads to the Simple page.
 await opened();
 click(sw('simple'));
 check(went === true, 'Simple did not lead to the Simple page: ' + went);

 // Back on the Line, a new update counts.
 location.hash = '#overview~line';
 await until(() => document.body.dataset.mode === 'line', 'the Line view');
 check(!ctl().hasAttribute('aria-current'), 'the control stays current on the Line');
 await sendParts({ op: op('1 2 3 4') });
 check(visible(badge()) && badge().textContent === '1 new', 'the badge says ' + badge().textContent + ' once a new update came');
 pass();
});
