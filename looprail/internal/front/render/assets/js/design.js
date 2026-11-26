// design.js holds the steps of each looprail the page shows, in the shape
// the Line view draws them: of(id) answers the looprail of the view id,
// { id, name, summary, steps, byId }. A step is { id, name, kind, parent,
// needs, note, forEach, layer, at, desc, path, onFail: { to, loops }, runs,
// view, brief: { path, text }, reads, writes, when, run, inputs }, its ids
// those of the page's cards, and what a looprail does not say left out.
//
// The live page puts the looprail it drew from the run's design event with
// put(id, looprail). A page looprail render wrote holds its looprails in
// its step data and cards, and of reads them from there: a step's path is
// there only in a looprail that keeps state, whose chips need it.
window.looprailDesign = (function () {
  'use strict';
  var given = new Map(), read = new Map();
  var $ = function (sel, el) { return el.querySelector(sel); };
  var $$ = function (sel, el) { return Array.prototype.slice.call((el || document).querySelectorAll(sel)); };

  function txt(el) { return el ? el.textContent.replace(/\s+/g, ' ').trim() : ''; }
  function words(s) { return (s || '').split(' ').filter(Boolean); }
  function viewEl(id) { return $$('.view[data-view]').filter(function (v) { return v.dataset.view === id; })[0]; }

  function readCard(card, s) {
    s.desc = txt($(':scope > .desc', card));
    $$('.sec', card).forEach(function (sec) {
      var h = txt($('h3', sec));
      var codes = function () { return $$('ul.refs > li', sec).map(function (li) { return txt($('code', li)); }); };
      if (h === 'Reads') s.reads = codes();
      else if (h === 'Writes') s.writes = codes();
      else if (h === 'Flow' || h === 'Configuration') $$('dt', sec).forEach(function (dt) {
        var k = txt(dt), dd = dt.nextElementSibling;
        if (k === 'when') s.when = txt(dd);
        if (k === 'run') s.run = dd.textContent.trim().slice(0, 400);
      });
    });
    var run = $('.runhead .inname', card);
    if (run) s.runs = txt(run);
    $$('.run .open a', card).forEach(function (a) { var id = a.getAttribute('href').slice(1); if (viewEl(id)) s.view = id; });
    var brief = $('.brief .brieftext', card);
    if (brief) s.brief = { path: txt($('.brief .path', card)), text: brief.textContent };
    if (s.kind === 'inputs') {
      s.inputs = [];
      $$('.group', card).forEach(function (g) {
        if (txt($('h3', g)) !== 'Inputs') return;
        $$('ul.list > li', g).forEach(function (li) {
          s.inputs.push({ name: txt($('.inname', li)), type: txt($('.type', li)), required: !!$('.req', li), desc: txt($('.idesc', li)) });
        });
      });
    }
  }

  // fromPage reads one looprail of a rendered page from its step data and
  // cards, in the order its steps run: by column, then as the file lists
  // them.
  function fromPage(id) {
    var v = viewEl(id), steps = [], byId = new Map();
    if (!v) return null;
    $$('.stepdata li[data-id]', v).forEach(function (n, i) {
      var up = n.parentNode.closest('li[data-id]'), card = document.getElementById(n.dataset.id);
      var s = {
        id: n.dataset.id, name: n.dataset.name, kind: n.dataset.kind, parent: up ? up.dataset.id : null,
        needs: words(n.dataset.needs), note: n.dataset.note || '', forEach: n.hasAttribute('data-foreach'),
        layer: +n.dataset.layer, at: i, desc: '', path: n.dataset.path || ''
      };
      if (n.dataset.fail) {
        var loops = /x(\d+)$/.exec(n.dataset.failLabel || '');
        s.onFail = { to: n.dataset.fail, loops: loops ? +loops[1] : null };
      }
      if (card) readCard(card, s);
      steps.push(s);
      byId.set(s.id, s);
    });
    steps.sort(function (a, b) { return a.layer - b.layer || a.at - b.at; });
    var title = $$('.top .title').filter(function (t) { return t.dataset.view === id; })[0];
    return { id: id, name: v.dataset.name, summary: title ? txt($('.lead', title)) : '', steps: steps, byId: byId };
  }

  function of(id) {
    if (given.has(id)) return given.get(id);
    if (!read.has(id)) read.set(id, fromPage(id));
    return read.get(id);
  }

  function put(id, looprail) {
    looprail.byId = new Map(looprail.steps.map(function (s) { return [s.id, s]; }));
    given.set(id, looprail);
  }

  return { of: of, put: put };
})();
