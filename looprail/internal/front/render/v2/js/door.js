// An inputs step is a door. A click opens it to list the names of the
// looprail's inputs, the doorway grows to fit them and the graph is laid out
// again around it; the next click closes it.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var closedW = 72, closedH = 96, lineH = 17, down = null;

  function make(door, tag, cls) { var e = document.createElementNS(door.namespaceURI, tag); e.setAttribute('class', cls); return e; }

  function inputNames(door) {
    var card = document.getElementById(door.dataset.id), out = [];
    if (card) card.querySelectorAll('.group').forEach(function (group) {
      var h = group.querySelector('h3');
      if (h && h.textContent.trim() === 'Inputs') group.querySelectorAll('.inname').forEach(function (c) { out.push(c.textContent); });
    });
    return out;
  }

  function setDoor(door, open) {
    var old = door.querySelector(':scope > .door-inside'), w = door.dataset.closedW, h = door.dataset.closedH;
    if (old) old.remove();
    door.classList.toggle('door-open', open);
    door.setAttribute('aria-expanded', open ? 'true' : 'false');
    if (open) {
      var g = make(door, 'g', 'door-inside'), leaf = make(door, 'path', 'door-leaf'), knob = make(door, 'circle', 'door-knob');
      var names = inputNames(door), none = !names.length, widest = 0;
      if (none) names = ['no inputs'];
      g.append(leaf, knob);
      door.append(g);
      names.forEach(function (name, i) {
        var t = make(door, 'text', none ? 'door-name none' : 'door-name');
        t.setAttribute('x', 24);
        t.setAttribute('y', 24 + i * lineH);
        t.textContent = name;
        g.append(t);
        widest = Math.max(widest, t.getComputedTextLength() || name.length * 6.8);
      });
      w = Math.max(+door.dataset.closedW, Math.ceil(24 + widest + 12));
      h = Math.max(+door.dataset.closedH, 24 + (names.length - 1) * lineH + 16);
      leaf.setAttribute('d', 'M1 1L14 10L14 ' + (h - 10) + 'L1 ' + (h - 1) + 'z');
      knob.setAttribute('cx', 9);
      knob.setAttribute('cy', h / 2);
      knob.setAttribute('r', 2.6);
    }
    door.dataset.w = w;
    door.dataset.h = h;
    var step = door.querySelector(':scope > .door-step');
    step.setAttribute('y', h);
    step.setAttribute('width', +w + 14);
    if (window.looprailGraph) window.looprailGraph.resized();
  }

  window.addEventListener('pointerdown', function (e) { down = [e.clientX, e.clientY]; }, true);
  document.querySelectorAll('svg.flow .node.k-inputs').forEach(function (door) {
    if (!door.querySelector(':scope > .door-step')) return;
    door.dataset.closedW = door.dataset.w || closedW;
    door.dataset.closedH = door.dataset.h || closedH;
    door.setAttribute('aria-expanded', 'false');
    door.addEventListener('click', function (e) {
      if (down && Math.abs(e.clientX - down[0]) + Math.abs(e.clientY - down[1]) >= 5) return;
      setDoor(door, !door.classList.contains('door-open'));
    });
    door.addEventListener('keydown', function (e) {
      if ((e.key === 'Enter' || e.key === ' ') && e.target === door) setDoor(door, !door.classList.contains('door-open'));
    });
  });
});
