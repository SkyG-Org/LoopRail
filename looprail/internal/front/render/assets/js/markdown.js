// looprailMarkdown renders agent text and briefs as Markdown, through the
// vendored markdown-it, in one container of the class md. Raw HTML shows
// as text, an image as its alt text, never loaded, and a link only to
// http(s), a #section or a relative path, opening in a new tab; any other
// shows as its text. Tables, strikethrough, bare links with a scheme and line breaks
// render; code is not highlighted.
//
// looprailMarkdown(source, opts) is the container, and .html(source, opts)
// its inner HTML. opts.cls adds classes to the container. opts.shift moves
// the headings down, 2 by default: # is an h3, as agent text sits under a
// view's own headings. opts.refs makes each {{ reference }} a placeholder:
// a function gives
// a reference's value as text, or undefined when the run has none yet, and
// true gives none. A value takes the place of its reference before the
// text renders; a reference with no value shows as itself, marked with the
// class ph. Without refs, {{ }} is plain text.
//
// .brief(source, path) is a brief: its headings move down 3, and the
// live page fills in the values its run has for the step at path.
(function (host) {
  'use strict';
  var REF = /\{\{[\s\S]*?\}\}/g, MARK = /\uE000(\d+)\uE001/g, MARK_URL = /%EE%80%80(\d+)%EE%80%81/g, PRIVATE = /[\uE000\uE001]/g;
  var engine = null;

  function esc(s) {
    return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  // allowed is a link to http(s), a #section or a relative path. A path
  // that starts with two slashes, either way, names another host, as a
  // browser drops tabs and line breaks in a link, so it is not relative.
  function allowed(url) {
    var u = String(url).replace(/[\t\n\r]/g, '').trim();
    if (/^(https?:|#)/i.test(u)) return true;
    return !/^[a-z][a-z0-9+.-]*:/i.test(u) && !/^[\/\\]{2}/.test(u);
  }

  // chips marks each reference with no value in escaped text.
  function chips(text, env) {
    return text.replace(MARK, function (m, n) { return env.refs ? '<span class="ph">' + esc(env.refs[+n]) + '</span>' : ''; });
  }

  function make(markdownit) {
    var md = markdownit({ html: false, linkify: true, breaks: true, typographer: false });
    // Only a bare link with its scheme is one: README.md, main.py or
    // www.e.com, whose endings are domains, stay text.
    md.linkify.set({ fuzzyLink: false, fuzzyEmail: false });
    md.validateLink = allowed;
    var rules = md.renderer.rules, E = md.utils.escapeHtml;
    rules.text = function (t, i, o, env) { return chips(E(t[i].content), env); };
    rules.code_inline = function (t, i, o, env) { return '<code>' + chips(E(t[i].content), env) + '</code>'; };
    rules.code_block = rules.fence = function (t, i, o, env) { return '<pre><code>' + chips(E(t[i].content), env) + '</code></pre>\n'; };
    rules.image = function (t, i, o, env, self) { return chips(E(self.renderInlineAsText(t[i].children || [], o, env)), env); };
    rules.heading_open = function (t, i, o, env) { return '<' + heading(t[i].tag, env) + '>'; };
    rules.heading_close = function (t, i, o, env) { return '</' + heading(t[i].tag, env) + '>\n'; };
    rules.link_open = function (t, i, o, env, self) {
      t[i].attrSet('target', '_blank');
      t[i].attrSet('rel', 'noopener noreferrer');
      return self.renderToken(t, i, o);
    };
    return md;
  }

  function heading(tag, env) { return 'h' + Math.min(6, Number(tag.slice(1)) + env.shift); }

  function markdownit() {
    if (!engine && typeof host.markdownit === 'function') engine = make(host.markdownit);
    return engine;
  }

  // fill puts each reference's value in source, and a mark for one with
  // none, kept in env.refs.
  function fill(source, refs, env) {
    if (!refs) return source;
    env.refs = [];
    return source.replace(REF, function (ref) {
      var v = typeof refs === 'function' ? refs(ref.slice(2, -2).trim()) : undefined;
      if (v !== undefined && v !== null) return String(v).replace(PRIVATE, '');
      env.refs.push(ref);
      return '\uE000' + (env.refs.length - 1) + '\uE001';
    });
  }

  function html(source, opts) {
    opts = opts || {};
    source = String(source === undefined || source === null ? '' : source);
    try {
      var md = markdownit();
      if (!md) throw new Error('markdown-it is not on the page');
      var env = { shift: opts.shift === undefined ? 2 : opts.shift, refs: null };
      var out = md.render(fill(source.replace(PRIVATE, ''), opts.refs, env), env);
      // A reference with no value in a link or a title is its text.
      return out.trimEnd().replace(MARK_URL, function (m, n) { return esc(encodeURI(env.refs[+n])); }).replace(MARK, function (m, n) { return esc(env.refs[+n]); });
    } catch (e) {
      return '<pre>' + esc(source) + '</pre>';
    }
  }

  function markdown(source, opts) {
    var box = document.createElement('div');
    box.className = opts && opts.cls ? 'md ' + opts.cls : 'md';
    box.innerHTML = html(source, opts);
    return box;
  }

  // briefRefs are the values the live run has for the step at path, or
  // true on a page with no run.
  function briefRefs(path) {
    var live = host.looprailLive;
    return (live && live.refs && path && live.refs(path)) || true;
  }

  // prose says whether a value reads as text to render, not as data: a
  // JSON value, or one word, such as an id or a path, is data.
  function prose(text) {
    if (typeof text !== 'string') return false;
    var t = text.trim();
    if (!/\s/.test(t)) return false;
    try { JSON.parse(t); return false; } catch (e) { return true; }
  }

  markdown.html = html;
  markdown.prose = prose;
  markdown.allowed = allowed;
  markdown.brief = function (source, path) { return markdown(source, { shift: 3, refs: briefRefs(path) }); };
  // hasPlaceholder says whether the brief of the step at path holds a
  // reference the run has no value for yet, so it fills it in later: on a
  // page with no run, any reference.
  markdown.hasPlaceholder = function (source, path) {
    var refs = briefRefs(path);
    return (String(source).match(REF) || []).some(function (ref) {
      var v = typeof refs === 'function' ? refs(ref.slice(2, -2).trim()) : undefined;
      return v === undefined || v === null;
    });
  };
  host.looprailMarkdown = markdown;
  if (typeof module !== 'undefined' && module.exports) module.exports = markdown;
})(typeof window !== 'undefined' ? window : globalThis);
