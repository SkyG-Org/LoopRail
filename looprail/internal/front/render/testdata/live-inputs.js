// live-inputs.js feeds the Expert page run --web serves a faked run, and
// its view stream the inputs part as the Simple page draws it, and checks
// the header's +N chip: it opens every input of the run in a modal of its
// own, without leaving the page, and a value its line holds shows whole
// in its chip. With the Stop modal open, the header's
// row of inputs stays pressable above the scrim, its fold too, and the
// modal starts below it; +N then opens the inputs above the Stop modal,
// out of the modal queue, and Esc closes the inputs alone.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const viewer = () => $('dialog.jv-dlg[open]');
 const shut = dlg => click($('.jv-close', dlg));
 const key = (target, k) => target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const more = () => $('header.top [data-inputs-all-open]');
 const run = { state: 'running', loop: 'ship', dir: '/tmp/runs/ship-1', controls: true };
 const code = { name: 'code', path: 'code', kind: 'agent', status: 'running', started: '2026-11-12T01:00:00Z' };
 // branch is an input its line holds, too long to fit the old chip.
 const branch = 'feature/1404/web-make-expert-s-modal-flows-the-only-way-on-simple';
 const inputs = '<span class="foldsum inputs">4 <span class="sw">set</span></span><p class="inchips" role="group" aria-label="The run\'s inputs">' +
  '<span class="inchip" title="slug=fix-login"><b>slug</b>=<span class="jv jv-line">fix-login</span></span>' +
  '<span class="inchip" title="target=unit"><b>target</b>=<span class="jv jv-line">unit</span></span>' +
  '<span class="inchip" title="branch=' + branch + '"><b>branch</b>=<span class="jv jv-line">' + branch + '</span></span>' +
  '<button type="button" class="inchip more" data-inputs-all-open aria-haspopup="dialog" title="See every input of the run">+2</button></p>' +
  '<template data-inputs-all data-title="Inputs · 4"><dl class="jv-rows"><dt>api_token</dt><dd><span class="jv jv-line">••••</span></dd>' +
  '<dt>files</dt><dd><span class="jv jv-line">2 items: a.go, b.go</span></dd><dt>slug</dt><dd><span class="jv jv-line">fix-login</span></dd>' +
  '<dt>target</dt><dd><span class="jv jv-line">unit</span></dd></dl></template>';

 await send({ type: 'snapshot', run, steps: [code], requests: [], limits: {} });
 await sendParts({ inputs });
 check(more(), 'the header drew no +N chip from the view stream');

 // A value its line holds shows whole in its chip: the chip wraps it, and
 // cuts none of it.
 const long = $$('header.top .inchip').find(c => c.textContent.includes('branch='));
 const line = long && $('.jv-line', long);
 check(line && line.textContent === branch && long.scrollWidth <= long.clientWidth && line.getBoundingClientRect().right <= long.getBoundingClientRect().right + 1, 'the branch chip cuts its value: ' + (long && long.outerHTML));

 // +N opens every input, and the page stays where it is.
 const href = location.href;
 click(more());
 check(viewer() && $$('dt', viewer()).map(d => d.textContent).join() === 'api_token,files,slug,target' && viewer().textContent.includes('••••'), '+N shows ' + (viewer() && viewer().textContent));
 check(location.href === href, '+N left the page for ' + location.href);
 shut(viewer());
 await until(() => !viewer(), 'the inputs modal to close');

 // With the Stop modal open, the row of inputs stays pressable.
 const kill = $('header.top .nowbox .runkill');
 await until(() => visible(kill), 'Stop… in the status bar');
 click(kill);
 const cov = $('.lm-ov[data-el="controls"]');
 check(cov && !cov.hidden && looprail.modal.openName() === 'controls', 'Stop… opened no Stop modal');
 check(!more().closest('[inert]') && kill.closest('[inert]'), 'the Stop modal left the row of inputs inert, or the rest of the header pressable');
 if (!visible(more())) click($('header.top .fold[data-fold="inputs"]'));
 await until(() => visible(more()), 'the +N chip shown over the Stop modal');
 await until(() => $('.lm-sheet', cov).getBoundingClientRect().top >= $('header.top .inrow').getBoundingClientRect().bottom - 1, 'the Stop modal below the inputs');
 const at = more().getBoundingClientRect(), hit = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2);
 check(hit && more().contains(hit), 'the +N chip is under ' + (hit && hit.outerHTML.slice(0, 120)));
 click(more());
 check(viewer() && viewer().matches(':modal') && $$('dt', viewer()).length === 4, 'the +N chip opened no inputs modal over the Stop modal');
 check(!cov.hidden && looprail.modal.openName() === 'controls' && !looprail.modal.queue.has('jv'), 'the inputs modal took the place of the Stop modal, or joined its queue');
 key(document.activeElement, 'Escape');
 check(!cov.hidden, 'Esc in the inputs modal closed the Stop modal');
 shut(viewer());
 await until(() => !viewer(), 'the inputs modal to close');
 check(!cov.hidden, 'closing the inputs modal closed the Stop modal');
 looprail.modal.open().close();
 check(cov.hidden && !kill.closest('[inert]') && !document.body.classList.contains('lm-keep'), 'the closed Stop modal left the page inert or lifted');
 pass();
});
