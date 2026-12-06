// live-migrate.js feeds the live page of ship.toml the offer to update its
// files before any design, as a run of an older spec major sends it, and
// answers it as a person would: the modal over an empty Line lists each
// file with its counts, the step that runs it and its notes, a diff opens
// and closes by its button and by D, Answer later shuts it to a card that
// opens it again, a file that will not load once updated is listed apart
// from the files, Update and start posts update true, and once the offer
// closes the design draws the Line with the modal gone. The page draws no
// design until the scenario sends it.
const heldDesign = window.testDesign;
window.testDesign = null;

document.addEventListener('DOMContentLoaded', async function () {
 const visible = e => !!e && e.getClientRects().length > 0;
 const box = () => $('#requests');
 const dialog = () => /** @type {HTMLDialogElement} */ ($('dialog.lrm-sheet', box()));
 const named = (root, words) => $$('button', root).find(b => b.textContent.replace(/[A-Z]$/, '') === words || b.textContent === words);
 const key = k => dialog().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
 const files = [
  { path: 'ship.toml', version: '0.9.0', automatic: 14, by_hand: 0, counts: '14 automatic, 0 by hand',
   diff: '--- ship.toml\n+++ ship.toml\n@@ -1 +1 @@\n-spec_version = "0.9.0"\n+spec_version = "1.0.0"\n', tracked: true, dirty: true, writable: true },
  { path: 'review.toml', version: '0.9.0', step: 'code/review', automatic: 6, by_hand: 0, counts: '6 automatic, 0 by hand',
   diff: '--- review.toml\n+++ review.toml\n@@ -1 +1 @@\n-spec_version = "0.9.0"\n+spec_version = "1.0.0"\n', backup: 'review.toml.bak', writable: true }];
 const offer = { id: 'migrate', kind: 'migrate', migrate: { file: 'ship.toml', from_version: '0.9.0', to_version: '1.0.0', by_hand: false, files,
  warnings: [{ path: 'deploy.toml', step: 'ship', kind: 'does_not_load', version: '0.9.0', messages: ['step.bad: kind nope is no kind'],
   line: 'deploy.toml (run by step ship) does not load once updated:', listed: ['step.bad: kind nope is no kind'] }],
  actions: [{ id: 'update', key: 'u', label: 'update the files and start the run' }, { id: 'diff', key: 'd', label: 'show the diff' }, { id: 'cancel', key: 'c', label: 'cancel' }] } };

 // The offer comes with the snapshot, before any design: the modal shows
 // over an empty Line, inside #requests, with Update first and focused.
 await send({ type: 'snapshot', run: { state: 'starting' }, steps: [], requests: [offer], limits: {} });
 await until(() => dialog() && dialog().open, 'the modal of the offer');
 check(!liveApi().design() && !$('.view') && document.body.dataset.rail !== 'on', 'a Line was drawn before the design');
 check(box().contains(dialog()) && !box().hidden, 'the modal is not drawn inside #requests');
 check($('#lrm-title', dialog()).textContent === 'Update ship.toml to spec 1.0.0', 'the title is ' + $('#lrm-title', dialog()).textContent);
 const rows = $$('.lrm-file', dialog()).map(f => $('.lrm-path', f).textContent + '=' + $('.lrm-counts', f).textContent).join(';');
 check(rows === 'ship.toml=14 automatic, 0 by hand;review.toml=6 automatic, 0 by hand', 'the files are ' + rows);
 check($$('.lrm-by', dialog())[1].textContent.includes('code/review'), 'a file does not name the step that runs it');
 check($$('.lrm-file', dialog())[0].textContent.includes('changes not committed'), 'a tracked file with changes is not noted');
 check($$('.lrm-file', dialog())[1].textContent.includes('review.toml.bak'), 'a file that gets a copy is not noted');
 const warned = $$('.lrm-warning', dialog());
 check(warned.length === 1 && !warned[0].closest('.lrm-files') && $('.lrm-wline', warned[0]).textContent === 'deploy.toml (run by step ship) does not load once updated:' &&
  $('.lrm-wlisted li', warned[0]).textContent === 'step.bad: kind nope is no kind', 'the warnings are ' + warned.map(w => w.textContent).join(';'));
 const up = named(dialog(), 'Update the files and start the run'), cancel = named(dialog(), 'Cancel');
 check(up && cancel && $('.lrq-acts button', dialog()) === up, 'the first button is not Update and start');
 check(document.activeElement === up, 'Update does not have the keys');
 check(document.querySelector('#runbar').textContent.includes('waits for an answer'), 'the run bar does not say the run waits');

 // A diff opens and closes by its button, and D opens or closes every one.
 const toggles = () => $$('[data-lrm="diff"]', dialog()), diff = i => document.getElementById(toggles()[i].getAttribute('aria-controls'));
 check(!visible(diff(0)) && !visible(diff(1)), 'a diff shows before it is opened');
 click(toggles()[0]);
 check(visible(diff(0)) && toggles()[0].getAttribute('aria-expanded') === 'true' && toggles()[0].textContent === 'Hide the diff', 'the diff does not open');
 check($('.is-add', diff(0)).textContent === '+spec_version = "1.0.0"' && $('.is-del', diff(0)).textContent === '-spec_version = "0.9.0"', 'the diff does not mark its lines');
 click(toggles()[0]);
 check(!visible(diff(0)), 'the diff does not close');
 key('d');
 check(visible(diff(0)) && visible(diff(1)), 'D does not open every diff');
 key('d');
 check(!visible(diff(0)) && !visible(diff(1)), 'D does not close every diff');

 // Answer later shuts the modal to a card, and the card opens it again.
 click(named(dialog(), 'Answer later'));
 check(!dialog().open, 'Answer later did not shut the modal');
 const review = named(box(), 'Review the update');
 check(visible(review) && document.activeElement === review, 'the card of the offer does not show with the keys');
 click(review);
 check(dialog().open && document.activeElement === named(dialog(), 'Update the files and start the run'), 'the card does not open the modal again');

 // Both themes draw the modal on the theme's card.
 const bg = () => getComputedStyle(dialog()).backgroundColor;
 document.documentElement.dataset.theme = 'light';
 const light = bg();
 document.documentElement.dataset.theme = 'dark';
 check(bg() !== light && bg() !== 'rgba(0, 0, 0, 0)', 'the modal does not follow the theme: ' + light + ' and ' + bg());
 delete document.documentElement.dataset.theme;

 // Update and start posts update true, and the modal waits for the run.
 click(named(dialog(), 'Update the files and start the run'));
 await until(() => posted().length === 1, 'the answer posted');
 check(posted()[0].id === 'migrate' && JSON.stringify(posted()[0].migrate) === '{"update":true}', 'Update posted ' + JSON.stringify(posted()[0]));
 check(named(dialog(), 'Update the files and start the run').disabled && named(dialog(), 'Cancel').disabled, 'the modal is not busy while the answer is on its way');

 // The offer closes, the design comes, and the page draws the Line.
 await send({ type: 'closed', id: 'migrate' });
 check(!dialog() && box().hidden, 'a closed offer left its modal in #requests');
 await send({ type: 'design', design: heldDesign });
 await until(() => document.body.dataset.rail === 'on', 'the Line view');
 check(liveApi().design() && $('.view') && !dialog() && !visible(named(box(), 'Review the update')), 'the Line does not draw, or the modal stayed');
 pass();
});

function liveApi() { return looprail.live; }
