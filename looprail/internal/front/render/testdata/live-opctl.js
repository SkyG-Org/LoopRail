// live-opctl.js feeds the Expert page run --web serves a faked run with an
// operator, and the header's op part as the Simple page's view stream
// sends it, and checks the Ask Operator control there: the Simple page's
// own, in the Simple page's place, between the views and the page switch,
// with the Simple page's look and no switch link of the Expert page's own;
// none before the part comes; its badge counts the updates new to this
// browser; a click opens the Ask Operator view, where the control is
// current and what the view shows is seen; and back on the Line a new
// update counts again.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const ctl = () => $('header.top [data-op-open]');
 const badge = () => $('[data-op-new]', ctl());
 const run = 'r' + Date.now();
 // op is the part as web2's op template draws it, for the updates marked
 // updates.
 const op = updates => '<button type="button" class="opctl op-watching" data-op-open data-updates="' + updates + '" data-run="' + run + '" aria-haspopup="dialog" title="Coding the parser.">\n' +
  '<svg class="opring" viewBox="0 0 48 48" width="44" height="44" aria-hidden="true"><g transform="rotate(-90 24 24)"><circle class="rtrack" cx="24" cy="24" r="20" pathLength="100"/></g><circle class="reye" cx="24" cy="24" r="9"/><circle class="rpupil" cx="24" cy="24" r="3.6"/></svg>\n' +
  '<span class="optext"><span class="opcta">Ask Operator</span><span class="sr">, the operator: </span><span class="opword">watching</span><span class="opline">Coding the parser.</span></span>\n' +
  '<span class="opnew" data-op-new hidden></span>\n</button>';

 await until(() => $('header.top .hdr-right .modes'), 'the views of the looprail');
 const right = $('header.top .hdr-right'), wrap = $('.opwrap', right);
 check(wrap && wrap.dataset.part === 'op' && wrap.previousElementSibling === $('.modes', right) && wrap.nextElementSibling === $('.pageswitch', right),
  'the control\'s place is not between the views and the page switch: ' + [...right.children].map(e => e.className).join(', '));
 check(!$('.opmode') && !$('.modes [data-to="operator"]'), 'the Expert page has an Ask Operator link of its own');
 check(!ctl(), 'the control shows before the part came');

 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', operator: { state: 'running', ask: true } },
  steps: [{ name: 'code', path: 'code', kind: 'agent', status: 'running' }], requests: [], limits: {} });
 await sendParts({ op: op('a b') });
 check(visible(ctl()) && ctl().textContent.includes('Ask Operator'), 'the control does not show');
 check(!ctl().hasAttribute('aria-haspopup'), 'the control says it opens a dialog');
 check(visible(badge()) && badge().textContent === '1 new', 'the badge says ' + badge().textContent);
 const look = getComputedStyle(ctl());
 check(look.cursor === 'pointer' && look.fontFamily === getComputedStyle(document.body).fontFamily && look.borderTopLeftRadius === '3px' && parseFloat(look.minHeight) === 40,
  'the control does not look as on the Simple page: ' + [look.cursor, look.fontFamily, look.borderTopLeftRadius, look.minHeight].join(' | '));
 const box = ctl().getBoundingClientRect();
 check(box.right <= innerWidth + 1 && box.left >= -1, 'the control runs off the screen: ' + box.left + ' to ' + box.right + ' of ' + innerWidth);

 // A click opens the Ask Operator view, and what it shows is seen.
 click($('.opcta', ctl()));
 await until(() => document.body.dataset.mode === 'operator' && visible($('.opview')), 'the Ask Operator view');
 check(location.hash === '#overview~operator', 'the click went to ' + location.hash);
 check(ctl().getAttribute('aria-current') === 'page', 'the control is not current on its view');
 check(!visible(badge()), 'the badge shows on the view: ' + badge().textContent);
 await sendParts({ op: op('a b c') });
 check(ctl().getAttribute('aria-current') === 'page' && !ctl().hasAttribute('aria-haspopup'), 'the control drawn again lost its state');
 check(!visible(badge()), 'an update the view shows counts as new');

 // Back on the Line, a new update counts.
 location.hash = '#overview~line';
 await until(() => document.body.dataset.mode === 'line', 'the Line view');
 check(!ctl().hasAttribute('aria-current'), 'the control stays current on the Line');
 await sendParts({ op: op('a b c d') });
 check(visible(badge()) && badge().textContent === '1 new', 'the badge says ' + badge().textContent + ' once a new update came');
 pass();
});
