// LooprailKit draws the step shapes, so the graph, the Line view, lists and
// chips all draw a kind the same way. size and node follow box in graph.go
// and the "shape" template, so a step drawn here matches its box in the
// server-drawn graph; the v2 browser test checks one against the other.
// A step is { id, name, kind, note, forEach, nest }: nest marks a looprail
// step that holds the picture of its looprail.
window.LooprailKit = (function () {
  'use strict';
  var NODE_MIN_W = 132, NODE_H = 48, NOTE_H = 15, PAD_X = 12, NAME_SIZE = 13, KIND_SIZE = 11, KIND_DOT = 20,
    FOR_EACH_DOT = 20, TOGGLE_W = 28, AGENT_W = 108, AGENT_H = 74, AGENT_NOTE_H = 82, AGENT_PAD_X = 10, EYE_W = 28,
    SHIELD_W = 100, SHIELD_H = 86, BADGE_W = 24, DOOR_W = 72, DOOR_H = 96, FOR_EACH_FROM_RIGHT = 34;
  var PLATE = 'M118 6.5l7.5 2.6v5.4c0 4.8-3.2 8-7.5 9.6-4.3-1.6-7.5-4.8-7.5-9.6v-5.4z', TICK = 'M114.6 15.2l2.5 2.5 4.3-4.8';

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; });
  }
  function textW(text, px) { return Math.trunc(Array.from(text || '').length * px * 3 / 5); }
  function shapeOf(kind) { return kind === 'agent' ? 'agent' : kind === 'shell-gate' ? 'shield' : kind === 'inputs' ? 'door' : ''; }
  function badged(kind) { return kind === 'shell-gate' || kind === 'agent-gate'; }

  // size(step) -> { w, h }: the box node(step) draws, with its picture
  // closed. Edges meet it at mid height.
  function size(step) {
    var name = textW(step.name, NAME_SIZE), kind = textW(step.kind, KIND_SIZE), note = textW(step.note, KIND_SIZE);
    var fe = step.forEach ? FOR_EACH_DOT : 0, w;
    switch (shapeOf(step.kind)) {
      case 'agent':
        w = Math.max(AGENT_W, name + 2 * AGENT_PAD_X, AGENT_PAD_X + KIND_DOT + kind + fe + EYE_W);
        return step.note ? { w: Math.max(w, AGENT_PAD_X + note + EYE_W), h: AGENT_NOTE_H } : { w: w, h: AGENT_H };
      case 'shield':
        w = Math.max(SHIELD_W, name + PAD_X + BADGE_W, PAD_X + KIND_DOT + kind, note + 2 * PAD_X);
        if (fe) w = Math.max(w, note + PAD_X + FOR_EACH_FROM_RIGHT + 2);
        return { w: w, h: SHIELD_H };
      case 'door':
        return { w: Math.max(DOOR_W, name + 2 * PAD_X, PAD_X + KIND_DOT + kind), h: DOOR_H };
    }
    var pad = (step.nest ? TOGGLE_W : 0) + (badged(step.kind) ? BADGE_W : 0);
    w = Math.max(NODE_MIN_W, name + pad + 2 * PAD_X, kind + KIND_DOT + fe + 2 * PAD_X, note + 2 * PAD_X);
    return { w: w, h: step.note ? NODE_H + NOTE_H : NODE_H };
  }

  function shield(w) {
    return 'M3 0H' + (w - 3) + 'Q' + w + ' 0 ' + w + ' 3V52C' + w + ' 72 ' + Math.trunc(w * 74 / 100) + ' 78 ' + Math.trunc(w / 2) +
      ' 86C' + Math.trunc(w * 26 / 100) + ' 78 0 72 0 52V3Q0 0 3 0z';
  }

  function outline(step, w, h) {
    switch (shapeOf(step.kind)) {
      case 'agent':
        var ex = w - 18, ey = Math.trunc(h / 2) + 17;
        return '<rect class="box" width="' + w + '" height="' + h + '" rx="2"/><path class="cap" d="M2 0H' + (w - 2) + 'Q' + w + ' 0 ' + w + ' 2V20L0 10V2Q0 0 2 0z"/>' +
          '<g class="eye"><circle class="white" cx="' + ex + '" cy="' + ey + '" r="10"/><circle class="pupil" cx="' + (ex - 2) + '" cy="' + (ey + 2) + '" r="4.2"/></g>';
      case 'shield':
        return '<path class="box" d="' + shield(w) + '"/>';
      case 'door':
        return '<rect class="box" width="' + w + '" height="' + h + '" rx="2"/><rect class="door-panel" x="10" y="44" width="' + (w - 20) + '" height="18" rx="3"/>' +
          '<rect class="door-panel" x="10" y="72" width="' + (w - 20) + '" height="18" rx="3"/><circle class="door-knob" cx="' + (w - 12) + '" cy="67" r="3.5"/>' +
          '<rect class="door-step" x="-7" y="' + h + '" width="' + (w + 14) + '" height="5" rx="2.5"/>';
    }
    return '<rect class="box" width="' + w + '" height="' + h + '" rx="' + (step.kind === 'looprail' ? 4 : 3) + '"/>';
  }

  // node(step, attrs) -> { svg, w, h }: a <g class="node k-KIND"> with its
  // top left at 0,0, as the graph draws the step; place it with a
  // transform. attrs is a string of extra attributes for the <g>.
  function node(step, attrs) {
    var s = size(step), shape = shapeOf(step.kind), tx = shape === 'agent' ? AGENT_PAD_X : PAD_X, y = shape === 'agent' ? 34 : 21;
    var out = outline(step, s.w, s.h);
    if (badged(step.kind)) out += '<g class="shield" transform="translate(' + (s.w - NODE_MIN_W) + ',0)"><path class="plate" d="' + PLATE + '"/><path class="tick" d="' + TICK + '"/></g>';
    out += '<a' + (step.id ? ' href="#' + esc(step.id) + '" tabindex="-1"' : '') + '><text class="nname" x="' + tx + '" y="' + y + '">' + esc(step.name) + '</text></a>' +
      '<use class="ic kic" href="#icon-' + esc(step.kind) + '" x="' + tx + '" y="' + (y + 5) + '" width="13" height="13"/>' +
      '<text class="nkind" x="' + tx + '" dx="18" y="' + (y + 16) + '">' + esc(step.kind) + '</text>';
    if (step.forEach) {
      var fx = shape === 'shield' ? s.w - FOR_EACH_FROM_RIGHT : tx + KIND_DOT + textW(step.kind, KIND_SIZE), fy = shape === 'shield' ? y + 20 : y + 5;
      out += '<use class="ic fic" href="#icon-foreach" x="' + fx + '" y="' + fy + '" width="13" height="13"><title>for_each ' + esc(step.forEach) + '</title></use>';
    }
    if (step.note) out += '<text class="nnote" x="' + tx + '" y="' + (y + 31) + '">' + esc(step.note) + '</text>';
    return { svg: '<g class="node k-' + esc(step.kind) + (step.nest ? ' nest' : '') + '" ' + (attrs || '') + '>' + out + '</g>', w: s.w, h: s.h };
  }

  // mini(kind, px) -> a small square picture of the kind, for lists, stops
  // and chips, in HTML or SVG.
  function mini(kind, px) {
    var g, f = 'var(--f-' + kind + ')';
    if (kind === 'agent') g = '<rect x="3" y="3" width="26" height="26" rx="4" fill="' + f + '"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>';
    else if (kind === 'shell-gate') g = '<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="' + f + '" stroke="color-mix(in srgb, ' + f + ' 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>';
    else if (kind === 'inputs') g = '<rect x="8" y="2" width="16" height="26" rx="3" fill="' + f + '"/><rect x="11" y="6" width="10" height="7" rx="1.5" fill="var(--ink)" opacity=".16"/><rect x="11" y="17" width="10" height="8" rx="1.5" fill="var(--ink)" opacity=".16"/><circle cx="21" cy="15" r="1.7" fill="var(--f-knob)" stroke="var(--ink)" stroke-width=".8"/><rect x="5" y="28" width="22" height="2.5" rx="1.25" fill="var(--wheel)"/>';
    else if (kind === 'looprail') g = '<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ' + f + ' 16%, var(--panel))" stroke="' + f + '" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>';
    else g = '<rect x="2" y="7" width="28" height="18" rx="9" fill="' + f + '"/><use class="ic" href="#icon-' + esc(kind) + '" x="9" y="9" width="14" height="14"/>';
    return '<svg class="mini k-' + esc(kind) + '" width="' + (px || 28) + '" height="' + (px || 28) + '" viewBox="0 0 32 32" aria-hidden="true">' + g + '</svg>';
  }

  // icon(kind) -> the kind's line icon as inline HTML, in its colour.
  function icon(kind) { return '<svg class="ic" viewBox="0 0 16 16" aria-hidden="true" focusable="false"><use href="#icon-' + esc(kind) + '"/></svg>'; }

  // defs(prefix) -> arrowheads for one <svg>: url(#PREFIX-arrow),
  // url(#PREFIX-arrow-fail) and url(#PREFIX-arrow-hot).
  function defs(prefix) {
    function m(id, cls) { return '<marker id="' + prefix + id + '" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto"><path class="arrow' + cls + '" d="M0 0L8 4L0 8z"/></marker>'; }
    return '<defs>' + m('-arrow', '') + m('-arrow-fail', ' fail') + m('-arrow-hot', ' hot') + '</defs>';
  }

  return { size: size, node: node, mini: mini, icon: icon, defs: defs, esc: esc };
})();
