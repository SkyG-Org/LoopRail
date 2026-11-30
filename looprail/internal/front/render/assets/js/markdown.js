// looprailMarkdown renders a brief's text as headings, lists, quotes, code
// and paragraphs, building elements from text so nothing in it runs: raw
// HTML shows as text, and an image as its alt text, never loaded. A
// {{ reference }}, which the run fills in, is marked with the class ph.
window.looprailMarkdown = (function () {
  'use strict';
  var placeholder = /\{\{[\s\S]*?\}\}/g;

  function text(parent, t) {
    var last = 0, m;
    placeholder.lastIndex = 0;
    while ((m = placeholder.exec(t))) {
      if (m.index > last) parent.append(t.slice(last, m.index));
      var ph = document.createElement('span');
      ph.className = 'ph';
      ph.textContent = m[0];
      parent.append(ph);
      last = placeholder.lastIndex;
    }
    if (last < t.length) parent.append(t.slice(last));
  }

  function inline(parent, t) {
    var re = /`([^`]+)`|\*\*([^*]+)\*\*|\*([^*\s][^*]*)\*|!\[([^\]]*)\]\([^)]*\)|\[([^\]]+)\]\(([^)\s]+)\)|(\{\{[\s\S]*?\}\})/g, last = 0, m;
    function add(tag, inner) { var e = document.createElement(tag); text(e, inner); parent.append(e); }
    while ((m = re.exec(t))) {
      if (m.index > last) parent.append(t.slice(last, m.index));
      if (m[1] !== undefined) add('code', m[1]);
      else if (m[2] !== undefined) add('strong', m[2]);
      else if (m[3] !== undefined) add('em', m[3]);
      else if (m[4] !== undefined) text(parent, m[4]);
      else if (m[7] !== undefined) text(parent, m[7]);
      else if (/^(https?:|#|[^:]*$)/.test(m[6])) { var a = document.createElement('a'); a.textContent = m[5]; a.href = m[6]; parent.append(a); }
      else parent.append(m[0]);
      last = re.lastIndex;
    }
    if (last < t.length) parent.append(t.slice(last));
  }

  function markdown(source) {
    var root = document.createElement('div'), lines = source.replace(/\r\n?/g, '\n').split('\n'), i = 0;
    function el(tag, content) { var e = document.createElement(tag); if (content !== undefined) inline(e, content); root.append(e); return e; }
    while (i < lines.length) {
      var line = lines[i], m;
      if (!line.trim()) { i++; continue; }
      if ((m = /^(```|~~~)/.exec(line))) {
        var code = [];
        for (i++; i < lines.length && lines[i].indexOf(m[1]) !== 0; i++) code.push(lines[i]);
        i++;
        text(el('pre'), code.join('\n'));
      } else if ((m = /^(#{1,6})\s+(.*)$/.exec(line))) { el('h' + Math.min(m[1].length + 3, 6), m[2]); i++; }
      else if (/^(-{3,}|\*{3,})\s*$/.test(line)) { el('hr'); i++; }
      else if (/^>/.test(line)) {
        var quote = [];
        for (; i < lines.length && /^>/.test(lines[i]); i++) quote.push(lines[i].replace(/^>\s?/, ''));
        el('blockquote').append(markdown(quote.join('\n')));
      } else if (/^\s*([-*+]|\d+[.)])\s+/.test(line)) {
        var list = el(/^\s*\d/.test(line) ? 'ol' : 'ul'), li = null;
        for (; i < lines.length && lines[i].trim(); i++) {
          var item = /^\s*(?:[-*+]|\d+[.)])\s+(.*)$/.exec(lines[i]);
          if (item) { li = document.createElement('li'); list.append(li); inline(li, item[1]); }
          else if (li) li.append(' ' + lines[i].trim());
          else break;
        }
      } else {
        var para = [];
        for (; i < lines.length && lines[i].trim() && !/^(```|~~~|#{1,6}\s|>|\s*([-*+]|\d+[.)])\s)/.test(lines[i]); i++) para.push(lines[i].trim());
        el('p', para.join(' '));
      }
    }
    return root;
  }

  return markdown;
})();

// hasPlaceholder says whether a brief holds a reference the run fills in.
window.looprailMarkdown.hasPlaceholder = function (source) { return /\{\{[\s\S]*?\}\}/.test(source); };
