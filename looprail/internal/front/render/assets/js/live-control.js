// live-control.js puts the run's controls in the run bar of the live
// page: Pause, which reads Resume while the run is paused, and Kill, which
// asks first. They show only while the run goes and the server offers them,
// and post the action through looprailLive.control. A refused action shows
// the server's reason beside them, and the server's note shows otherwise.
//
// Kill asks in a small modal of the shell window.looprailModal, named
// controls: Kill the run closes it and posts kill, while Keep running, which
// has focus, Esc and the scrim post nothing. Focus goes back to Kill in
// every case, and while the kill is sent Kill stays enabled and focused,
// marked aria-disabled, and takes no click. The modal closes itself when
// the controls leave, as when the run ends. This script may load before
// live-modal.js, so it makes the modal at ready time, never as it loads.
(function () {
  'use strict';
  var live = window.looprailLive;
  var box = null, toggle = null, kill = null, note = null, modal = null, keep = null, refused = '', busy = false;
  var ASK = 'Kill the run?';
  var KILL = 'Its running steps end at once, with no grace. The run keeps its checkpoint, so you can continue it later.';

  function el(tag, cls, words) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (words !== undefined) e.textContent = words;
    return e;
  }

  function send(action) {
    busy = true;
    refused = '';
    paint();
    live.control(action).then(function (r) {
      busy = false;
      refused = r.status === 200 ? '' : (r.body && r.body.error) || 'The run did not take the ' + action + '.';
      paint();
    });
  }

  function paint() {
    if (!box) return;
    var run = live.run();
    box.hidden = live.over() || !run.controls;
    toggle.textContent = run.pause ? 'Resume' : 'Pause';
    toggle.title = run.pause ? 'Start new steps again' : 'Let the running steps finish, and start no new one';
    toggle.disabled = busy;
    // A disabled button drops focus to body: Kill stays enabled while busy.
    if (busy) kill.setAttribute('aria-disabled', 'true');
    else kill.removeAttribute('aria-disabled');
    note.textContent = refused || run.control_note || '';
    note.classList.toggle('refused', !!refused);
    note.hidden = !note.textContent;
    if (box.hidden && modal && modal.isOpen()) modal.close(true);
  }

  // makeModal makes the modal Kill asks in, with its words in the head and
  // the body and its two answers in the foot.
  function makeModal() {
    modal = window.looprailModal.make({
      el: 'controls', label: 'runkill-title', describe: 'runkill-words',
      cls: { sheet: 'runkillsheet', head: 'runkillhead', body: 'runkillbody', foot: 'runkillfoot' },
      first: function () { return keep; }
    });
    var title = el('h2', '', ASK), words = el('p', '', KILL);
    title.id = 'runkill-title';
    words.id = 'runkill-words';
    var yes = el('button', 'btn runkill', 'Kill the run');
    keep = el('button', 'btn', 'Keep running');
    yes.type = keep.type = 'button';
    modal.head.append(title);
    modal.body.append(words);
    modal.foot.append(keep, yes);
    keep.addEventListener('click', function () { modal.close(); });
    yes.addEventListener('click', function () { modal.close(); send('kill'); });
  }

  window.LooprailKit.ready(function () {
    var bar = document.getElementById('runbar');
    if (!live || !bar) return;
    box = el('span', 'runcontrols');
    box.dataset.el = 'controls';
    box.hidden = true;
    toggle = el('button', 'btn runpause', 'Pause');
    kill = el('button', 'btn runkill', 'Kill');
    kill.title = 'End the run now, its running steps with it';
    toggle.type = kill.type = 'button';
    note = el('span', 'runcontrolnote');
    note.hidden = true;
    box.append(toggle, kill, note);
    bar.append(box);
    if (window.looprailModal) makeModal();
    toggle.addEventListener('click', function () { send(live.run().pause ? 'resume' : 'pause'); });
    kill.addEventListener('click', function () { if (!busy && modal) modal.open(kill); });
    live.onPaint(paint);
  });
})();
