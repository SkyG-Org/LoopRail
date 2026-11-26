// state-file.js stands in for the run, as window.looprailStateFile, on a
// page looprail render wrote whose looprails keep state, so the scripts
// that draw a run's [state] on the live page, live-state.js,
// live-state-line.js and live-state-view.js, draw a file's the same way. A
// file has no run: it answers what the live page holds for a run that
// changed none of its state yet.
//
//   design()         The state part of the design event of the looprail
//                    the page shows, which each view carries in its
//                    statedata as render built it from the file, or no
//                    step while it shows none, as a folder's list.
//   states()         A state view for the looprail and for each looprail
//                    step whose looprail keeps state, in the design's
//                    order, keyed by its page path, as ticket/checks/ ('' for
//                    the looprail): each entry at its default, no change
//                    and no step seen writing it.
//   state(key)       The state view of key, or null.
//   content(of)      Resolves a records search to no record, the history
//                    of an entry that never changed, and anything else to
//                    an error: a file has no run to read.
//   step, all, elapsed, onState, onPaint
//                    What a run would say of its steps and changes: none.
window.looprailStateFile = (function () {
  'use strict';
  var designs = null, NONE = { looprail: '', path: '', steps: [] };

  function read() {
    if (designs) return designs;
    designs = new Map();
    document.querySelectorAll('.view[data-view] > script.statedata').forEach(function (el) {
      var v = /** @type {HTMLElement} */ (el.parentNode);
      try { designs.set(v.dataset.view, JSON.parse(el.textContent)); } catch (e) { setTimeout(function () { throw e; }); }
    });
    return designs;
  }

  function design() { return read().get(document.body.dataset.lr || '') || NONE; }

  function fresh(key, decls) {
    var S = window.looprailState, values = {};
    decls.forEach(function (e) { values[e.name] = S ? S.initial(e) : null; });
    return { key: key, prefix: key, values: values, changes: 0, entries: {}, units: [] };
  }

  function states() {
    var d = design(), out = [];
    if (d.state && d.state.length) out.push(fresh('', d.state));
    d.steps.forEach(function (s) {
      if (s.runs && s.runs.state && s.runs.state.length) out.push(fresh(s.step + '/', s.runs.state));
    });
    return out;
  }

  function content(of) {
    if (of === 'search') return Promise.resolve({ status: 200, body: { records: [] } });
    return Promise.resolve({ status: 404, body: { error: 'A file looprail render drew has no run to read' } });
  }

  return {
    design: design, states: states,
    state: function (key) { return states().filter(function (v) { return v.key === key; })[0] || null; },
    content: content,
    step: function () { return null; },
    all: function () { return []; },
    elapsed: function () { return ''; },
    onState: function () {},
    onPaint: function () {}
  };
})();
