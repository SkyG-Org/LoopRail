// live-control.js puts the run's controls in the run bar of the live
// page: Pause, which reads Resume while the run is paused, and Kill, which
// asks first. They show only while the run goes and the server offers them,
// and post the action through looprailLive.control. A refused action shows
// the server's reason beside them, and the server's note shows otherwise.
(function () {
  'use strict';
  var live = window.looprailLive;
  var box = null, toggle = null, kill = null, note = null, refused = '', busy = false;
  var KILL = 'Kill the run? Its running steps end at once, with no grace. The run keeps its checkpoint, so you can continue it later.';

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
    toggle.disabled = kill.disabled = busy;
    note.textContent = refused || run.control_note || '';
    note.classList.toggle('refused', !!refused);
    note.hidden = !note.textContent;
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
    toggle.addEventListener('click', function () { send(live.run().pause ? 'resume' : 'pause'); });
    kill.addEventListener('click', function () { if (window.confirm(KILL)) send('kill'); });
    live.onPaint(paint);
  });
})();
