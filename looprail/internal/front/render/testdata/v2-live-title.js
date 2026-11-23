// v2-live-title.js feeds the live V2 page of ship.toml a run with no title,
// then the title its operator set, and checks the header: with no title it
// is as it always was, and with one the title shows above the looprail's
// name, in larger text, with the name kept under it.
document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const head = () => $$('.vtitle').find(visible);
 const size = e => parseFloat(getComputedStyle(e).fontSize);
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 await until(() => head(), 'the header');
 const h1 = $('h1', head()), before = { size: size(h1), name: h1.textContent };

 await send({ type: 'snapshot', run: { state: 'running', loop: 'ship' }, steps: [], requests: [] });
 check(!visible($('.runtitle', head())) && !head().classList.contains('titled'), 'a run with no title shows one');
 check(size(h1) === before.size && h1.textContent === before.name, 'a run with no title changed the name: ' + size(h1) + 'px ' + h1.textContent);

 const title = 'Fix flaky V2 trail test';
 await send({ type: 'run', run: { state: 'running', loop: 'ship', title } });
 const shown = $('.runtitle', head());
 check(visible(shown) && shown.textContent === title, 'the title does not show: ' + (shown && shown.textContent));
 check(h1.textContent === before.name && visible(h1), 'the name is gone under the title: ' + h1.textContent);
 check(shown.getBoundingClientRect().bottom <= h1.getBoundingClientRect().top + 1, 'the title is not above the name');
 check(size(shown) > size(h1) && size(h1) < before.size, 'the title is not the larger text: ' + size(shown) + 'px over ' + size(h1) + 'px');

 await send({ type: 'run', run: { state: 'running', loop: 'ship', title: 'Issue #123: named agents' } });
 check(shown.textContent === 'Issue #123: named agents', 'a new title did not replace the old: ' + shown.textContent);
 pass();
});
