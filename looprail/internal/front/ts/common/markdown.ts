// markdown renders agent text and briefs as Markdown, through the vendored
// markdown-it, in one container of the class md. Raw HTML shows as text,
// an image as its alt text, never loaded, and a link only to http(s), a
// #section or a relative path, opening in a new tab; any other shows as its
// text. Tables, strikethrough, bare links with a scheme and line breaks
// render; inline and block listings are not highlighted.
//
// container(source, opts) is the container, and html(source, opts) its
// inner HTML. opts.cls adds classes to the container. opts.shift moves the
// headings down, 2 by default: # is an h3, as agent text sits under a
// view's own headings. opts.refs makes each {{ reference }} a placeholder:
// a function gives a reference's value as text, or undefined when the run
// has none yet, and true gives none. A value takes the place of its
// reference before the text renders; a reference with no value shows as
// itself, marked with the class ph. Without refs, {{ }} is plain text.
//
// brief(source, path) is a brief: its headings move down 3, and the live
// page fills in the values its run has for the step at path.
namespace looprail.markdown {
  // The part of the vendored markdown-it the wrapper calls, which comes
  // with no declarations of its own. The page loads it as a script, before
  // this one, as the global markdownit.
  interface Token {
    tag: string;
    content: string;
    children: Token[] | null;
    attrSet(name: string, value: string): void;
  }

  // RenderOptions are markdown-it's options as its renderer hands them to a
  // rule, which passes them on and reads none.
  type RenderOptions = unknown;

  type Rule = (tokens: Token[], idx: number, options: RenderOptions, env: Env, self: Renderer) => string;

  interface Renderer {
    rules: Record<string, Rule | undefined>;
    renderToken(tokens: Token[], idx: number, options: RenderOptions): string;
    renderInlineAsText(tokens: Token[], options: RenderOptions, env: Env): string;
  }

  interface MarkdownIt {
    linkify: { set(options: { fuzzyLink: boolean; fuzzyEmail: boolean }): void };
    validateLink: (url: string) => boolean;
    renderer: Renderer;
    utils: { escapeHtml(s: string): string };
    render(source: string, env: Env): string;
  }

  type MarkdownItFactory = (options: { html: boolean; linkify: boolean; breaks: boolean; typographer: boolean }) => MarkdownIt;

  // Refs gives a reference's value as text, or undefined or null when the
  // run has none yet.
  type Refs = (ref: string) => string | undefined | null;

  // Options are the opts of container and html, as the header says.
  export interface Options {
    cls?: string;
    shift?: number;
    refs?: Refs | true | null;
  }

  // Env is what one render carries to the rules: how far the headings
  // move, and the references with no value, by the number of their mark.
  interface Env {
    shift: number;
    refs: string[] | null;
  }

  // Host is the global scope as the wrapper reads it: the vendored
  // markdownit. It is globalThis, so Node, which the tests run in, has one
  // too.
  type Host = typeof globalThis & { markdownit?: MarkdownItFactory };

  const host = globalThis as Host;
  const esc = looprail.escape.esc;
  const REF = /\{\{[\s\S]*?\}\}/g;
  // A reference with no value is its number between U+E000 and U+E001,
  // which pass through markdown-it as text, in a listing and a link too. They
  // are written as escapes: a literal one is invisible, an editor may strip
  // it, and then MARK is every number in the text (sourceRules in
  // render/tslint_test.go fails one).
  const MARK = /\uE000(\d+)\uE001/g;
  const MARK_URL = /%EE%80%80(\d+)%EE%80%81/g;
  const PRIVATE = /[\uE000\uE001]/g;
  let engine: MarkdownIt | null = null;

  // allowed is a link to http(s), a #section or a relative path. A path
  // that starts with two slashes, either way, names another host, as a
  // browser drops tabs and line breaks in a link, so it is not relative.
  export function allowed(url: string): boolean {
    const u = String(url).replace(/[\t\n\r]/g, '').trim();
    if (/^(https?:|#)/i.test(u)) return true;
    return !/^[a-z][a-z0-9+.-]*:/i.test(u) && !/^[/\\]{2}/.test(u);
  }

  // unvalued is the reference with no value that mark n stands for, or
  // null when n is none of this render's: a mark the text spelled as
  // entities, which markdown-it decodes, so it is no reference.
  function unvalued(env: Env, n: string): string | null {
    return env.refs?.[Number(n)] ?? null;
  }

  // chips marks each reference with no value in escaped text, and drops a
  // mark that stands for none.
  function chips(text: string, env: Env): string {
    return text.replace(MARK, (_m, n: string) => {
      const ref = unvalued(env, n);
      return ref === null ? '' : '<span class="ph">' + esc(ref) + '</span>';
    });
  }

  function heading(tag: string, env: Env): string {
    return 'h' + Math.min(6, Number(tag.slice(1)) + env.shift);
  }

  function make(markdownit: MarkdownItFactory): MarkdownIt {
    const md = markdownit({ html: false, linkify: true, breaks: true, typographer: false });
    // Only a bare link with its scheme is one: README.md, main.py or
    // www.e.com, whose endings are domains, stay text.
    md.linkify.set({ fuzzyLink: false, fuzzyEmail: false });
    md.validateLink = allowed;
    const rules = md.renderer.rules;
    const E = md.utils.escapeHtml;
    rules.text = (t, i, _o, env) => chips(E(t[i].content), env);
    // A listing is its text in its token's own tag, unhighlighted: inline
    // in a paragraph, and as a block in a <pre>.
    const listing = (t: Token[], i: number, env: Env): string => '<' + t[i].tag + '>' + chips(E(t[i].content), env) + '</' + t[i].tag + '>';
    rules.code_inline = (t, i, _o, env) => listing(t, i, env);
    rules.code_block = rules.fence = (t, i, _o, env) => '<pre>' + listing(t, i, env) + '</pre>\n';
    rules.image = (t, i, o, env, self) => chips(E(self.renderInlineAsText(t[i].children || [], o, env)), env);
    rules.heading_open = (t, i, _o, env) => '<' + heading(t[i].tag, env) + '>';
    rules.heading_close = (t, i, _o, env) => '</' + heading(t[i].tag, env) + '>\n';
    rules.link_open = (t, i, o, _env, self) => {
      t[i].attrSet('target', '_blank');
      t[i].attrSet('rel', 'noopener noreferrer');
      return self.renderToken(t, i, o);
    };
    return md;
  }

  function markdownit(): MarkdownIt | null {
    if (!engine && typeof host.markdownit === 'function') engine = make(host.markdownit);
    return engine;
  }

  // fill puts each reference's value in source, and a mark for one with
  // none, kept in env.refs.
  function fill(source: string, refs: Options['refs'], env: Env): string {
    if (!refs) return source;
    const marked: string[] = [];
    env.refs = marked;
    return source.replace(REF, (ref) => {
      const v = typeof refs === 'function' ? refs(ref.slice(2, -2).trim()) : undefined;
      if (v !== undefined && v !== null) return String(v).replace(PRIVATE, '');
      marked.push(ref);
      return '\uE000' + (marked.length - 1) + '\uE001';
    });
  }

  // html is source rendered, as the inner HTML of its container. A source
  // of null or undefined is nothing, and with no markdown-it on the page,
  // or when it fails, the source shows as it is.
  export function html(source: unknown, opts?: Options): string {
    const o = opts || {};
    const text = String(source == null ? '' : source);
    try {
      const md = markdownit();
      if (!md) throw new Error('markdown-it is not on the page');
      const env: Env = { shift: o.shift === undefined ? 2 : o.shift, refs: null };
      const out = md.render(fill(text.replace(PRIVATE, ''), o.refs, env), env);
      // A reference with no value in a link or a title is its text.
      return out
        .trimEnd()
        .replace(MARK_URL, (_m, n: string) => esc(encodeURI(unvalued(env, n) ?? '')))
        .replace(MARK, (_m, n: string) => esc(unvalued(env, n)));
    } catch {
      return '<pre>' + esc(text) + '</pre>';
    }
  }

  // container is source rendered in a container of the class md, and of
  // opts.cls.
  export function container(source: unknown, opts?: Options): HTMLDivElement {
    const box = document.createElement('div');
    box.className = opts && opts.cls ? 'md ' + opts.cls : 'md';
    looprail.markup.put(box, html(source, opts));
    return box;
  }

  // briefRefs are the values the live run has for the step at path, or
  // true on a page with no run: looprail.live, which only the live page
  // carries, so it is a check at run time.
  function briefRefs(path?: string): Refs | true {
    const page = looprail as { live?: { refs?(path: string): Refs | null } };
    const live = page.live;
    return (live && live.refs && path && live.refs(path)) || true;
  }

  // prose says whether a value reads as text to render, not as data: a
  // JSON value, or one word, such as an id or a path, is data.
  export function prose(text: unknown): boolean {
    if (typeof text !== 'string') return false;
    const t = text.trim();
    if (!/\s/.test(t)) return false;
    try {
      JSON.parse(t);
      return false;
    } catch {
      return true;
    }
  }

  // brief is the brief of the step at path in its container.
  export function brief(source: unknown, path?: string): HTMLDivElement {
    return container(source, { shift: 3, refs: briefRefs(path) });
  }

  // hasPlaceholder says whether the brief of the step at path holds a
  // reference the run has no value for yet, so it fills it in later: on a
  // page with no run, any reference.
  export function hasPlaceholder(source: unknown, path?: string): boolean {
    const refs = briefRefs(path);
    return (String(source).match(REF) || []).some((ref) => {
      const v = typeof refs === 'function' ? refs(ref.slice(2, -2).trim()) : undefined;
      return v === undefined || v === null;
    });
  }
}
