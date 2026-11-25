// live-title.js feeds the live page of ship.toml a run with no title,
// then the title its operator set, and checks the header: with no title it
// is as it always was, and with one the title shows above the looprail's
// name, in larger text, with the name kept under it. The tab's text takes
// the title in place of the looprail's name, keeps it through the step's
// details, Setup and Ask Operator, puts the count of open failures before
// it, and brings the name back once the title goes away.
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
 check(document.title === 'ship - looprail', 'the tab of a run with no title reads ' + document.title);

 const title = 'Fix flaky trail test';
 await send({ type: 'run', run: { state: 'running', loop: 'ship', title } });
 const shown = $('.runtitle', head());
 check(visible(shown) && shown.textContent === title, 'the title does not show: ' + (shown && shown.textContent));
 check(h1.textContent === before.name && visible(h1), 'the name is gone under the title: ' + h1.textContent);
 check(shown.getBoundingClientRect().bottom <= h1.getBoundingClientRect().top + 1, 'the title is not above the name');
 check(size(shown) > size(h1) && size(h1) < before.size, 'the title is not the larger text: ' + size(shown) + 'px over ' + size(h1) + 'px');
 check(document.title === title + ' - looprail', 'the tab with a title reads ' + document.title);

 await send({ type: 'run', run: { state: 'running', loop: 'ship', title: 'Issue #123: named agents' } });
 check(shown.textContent === 'Issue #123: named agents', 'a new title did not replace the old: ' + shown.textContent);
 const tab = 'Issue #123: named agents - looprail';
 check(document.title === tab, 'the tab with a new title reads ' + document.title);

 // Each view keeps the title, with its own text before it.
 const view = async (hash, mode, want) => {
  location.hash = hash;
  await until(() => document.body.dataset.mode === mode, 'the ' + mode + ' view');
  check(document.title === want, 'the tab of ' + hash + ' reads ' + document.title);
 };
 await view('#step-code', 'detail', 'code - ' + tab);
 await view('#overview~setup', 'setup', 'Setup - ' + tab);
 await view('#overview~operator', 'operator', 'Ask Operator - ' + tab);
 await view('#overview~line', 'line', tab);

 // Open failures count before the title, through a navigation, and the
 // count goes once they are answered.
 await send({ type: 'request', request: { id: 'f1', kind: 'question', step: 'review', path: 'review', ask: 'Step review failed. Continue, or stop?',
  choices: ['retry', 'skip', 'stop'], failure: { error: 'exit 1: the tests failed' } } });
 check(document.title === '(1) failed · ' + tab, 'the tab with a failure open reads ' + document.title);
 await view('#step-code', 'detail', '(1) failed · code - ' + tab);
 await view('#overview~line', 'line', '(1) failed · ' + tab);
 await send({ type: 'closed', id: 'f1' });
 check(document.title === tab, 'the tab with no failure open reads ' + document.title);

 // A title that goes away brings back the looprail's name.
 await send({ type: 'run', run: { state: 'running', loop: 'ship' } });
 check(document.title === 'ship - looprail', 'the tab once the title went away reads ' + document.title);
 check(!visible($('.runtitle', head())), 'a title that went away still shows');
 await view('#step-code', 'detail', 'code - ship - looprail');
 await view('#overview~line', 'line', 'ship - looprail');
 pass();
});
