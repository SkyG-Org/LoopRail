// live-jsonedit.js is the mini JSON code editor the request modals edit a
// complex value in, in place of a plain text box: a form's list edited as
// JSON (live-grid.js), and an input of the run that takes an object or a
// list (live-confirm.js). It wraps a textarea, which keeps its value, its
// id and its events, so a label, a form and a test read it as before, and
// draws behind it the text coloured by token (keys, strings, numbers, true,
// false and null, punctuation), line numbers beside it, a badge under it
// that says whether the text is valid JSON or names the line and column of
// its first error, and Format, which indents it. Blank text is no JSON, and
// the badge says nothing of it. Nothing here needs a dependency. It is
// looprail.jsonedit:
//
//   check(text)    The first error of text as JSON, its line, column and
//                  words, or null when it is valid or blank.
//   tokens(text)   text cut into the tokens it is coloured by.
//   format(text)   text indented two spaces a level, with every number and
//                  string as typed; null when it is not valid JSON.
//   paint(box, text)   Draws text coloured into box.
//   wrap(area, label)  Makes area an editor; label names it to the badge.
//   make(text, label)  An editor of a new textarea holding text.
namespace looprail.jsonedit {
  // Problem is the first error of a text as JSON: where it is, as an offset
  // and as a line and a column counted from 1, and what is wrong.
  export interface Problem {
    at: number;
    line: number;
    col: number;
    msg: string;
  }

  // Token is a run of text of one kind: key, str, num, lit (true, false,
  // null), p (punctuation), ws (white space) or bad (anything else).
  export interface Token {
    k: 'key' | 'str' | 'num' | 'lit' | 'p' | 'ws' | 'bad';
    s: string;
  }

  // Editor is a textarea made an editor: its parts, refresh, which draws the
  // text again after a change no input event told, and problem, the
  // text's first error.
  export interface Editor {
    root: HTMLElement;
    area: HTMLTextAreaElement;
    badge: HTMLElement;
    refresh(): void;
    problem(): Problem | null;
  }

  const numberRe = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?/;

  // where turns an offset of text into its line and column.
  function where(text: string, at: number, msg: string): Problem {
    const before = text.slice(0, at);
    const nl = before.lastIndexOf('\n');
    return { at, line: before.split('\n').length, col: at - nl, msg };
  }

  // shown is what stands at offset i of text, as an error names it.
  function shown(text: string, i: number): string {
    if (i >= text.length) return 'the end of the text';
    const c = text[i];
    if (c === '\n') return 'a new line';
    return JSON.stringify(c);
  }

  class Fail {
    constructor(
      readonly at: number,
      readonly msg: string,
    ) {}
  }

  export function check(text: string): Problem | null {
    if (!text.trim()) return null;
    let i = 0;
    const n = text.length;
    const fail = (msg: string, at = i): never => {
      throw new Fail(at, msg);
    };
    const space = (): void => {
      while (i < n && ' \t\n\r'.indexOf(text[i]) >= 0) i++;
    };
    const str = (): void => {
      const start = i++;
      while (i < n) {
        const c = text[i];
        if (c === '"') {
          i++;
          return;
        }
        if (c === '\n' || c < ' ') fail(c === '\n' ? 'The string has no closing quote on its line' : 'A string cannot hold a control character; write it as an escape');
        if (c === '\\') {
          const e = text[i + 1];
          if (e === 'u') {
            if (!/^[0-9a-fA-F]{4}$/.test(text.slice(i + 2, i + 6))) fail('\\u needs four hex digits');
            i += 6;
            continue;
          }
          if (e === undefined || '"\\/bfnrt'.indexOf(e) < 0) fail('Unknown escape \\' + (e === undefined ? '' : e));
          i += 2;
          continue;
        }
        i++;
      }
      fail('The string has no closing quote', start);
    };
    const value = (): void => {
      space();
      if (i >= n) fail('Expected a value');
      const c = text[i];
      if (c === '{') {
        i++;
        space();
        if (text[i] === '}') {
          i++;
          return;
        }
        for (;;) {
          space();
          if (text[i] !== '"') fail('Expected a property name in double quotes, not ' + shown(text, i));
          str();
          space();
          if (text[i] !== ':') fail('Expected : after the property name, not ' + shown(text, i));
          i++;
          value();
          space();
          if (text[i] === ',') {
            const comma = i++;
            space();
            if (text[i] === '}') fail('A comma cannot end an object', comma);
            continue;
          }
          if (text[i] === '}') {
            i++;
            return;
          }
          fail('Expected , or } after a property, not ' + shown(text, i));
        }
      }
      if (c === '[') {
        i++;
        space();
        if (text[i] === ']') {
          i++;
          return;
        }
        for (;;) {
          value();
          space();
          if (text[i] === ',') {
            const comma = i++;
            space();
            if (text[i] === ']') fail('A comma cannot end a list', comma);
            continue;
          }
          if (text[i] === ']') {
            i++;
            return;
          }
          fail('Expected , or ] after an item, not ' + shown(text, i));
        }
      }
      if (c === '"') return str();
      for (const word of ['true', 'false', 'null']) {
        if (text.startsWith(word, i)) {
          i += word.length;
          return;
        }
      }
      const m = numberRe.exec(text.slice(i));
      if (m) {
        i += m[0].length;
        return;
      }
      if (c === "'") fail('A string takes double quotes');
      fail('Expected a value, not ' + shown(text, i));
    };
    try {
      value();
      space();
      if (i < n) fail('Expected the end after the value, not ' + shown(text, i));
    } catch (e) {
      if (e instanceof Fail) return where(text, e.at, e.msg);
      throw e;
    }
    return null;
  }

  export function tokens(text: string): Token[] {
    const out: Token[] = [];
    const n = text.length;
    let i = 0;
    const push = (k: Token['k'], s: string): void => {
      const last = out[out.length - 1];
      if (last && last.k === k && (k === 'ws' || k === 'bad')) last.s += s;
      else out.push({ k, s });
    };
    while (i < n) {
      const c = text[i];
      if (' \t\n\r'.indexOf(c) >= 0) {
        push('ws', c);
        i++;
      } else if ('{}[],:'.indexOf(c) >= 0) {
        push('p', c);
        i++;
      } else if (c === '"') {
        let j = i + 1;
        while (j < n && text[j] !== '"' && text[j] !== '\n') j += text[j] === '\\' && text[j + 1] !== '\n' ? 2 : 1;
        if (text[j] === '"') j++;
        const s = text.slice(i, j);
        let k = j;
        while (k < n && ' \t\r'.indexOf(text[k]) >= 0) k++;
        push(text[k] === ':' ? 'key' : 'str', s);
        i = j;
      } else {
        const m = numberRe.exec(text.slice(i)) || /^(true|false|null)/.exec(text.slice(i));
        if (m) {
          push(m[0][0] === '-' || (m[0][0] >= '0' && m[0][0] <= '9') ? 'num' : 'lit', m[0]);
          i += m[0].length;
        } else {
          push('bad', c);
          i++;
        }
      }
    }
    return out;
  }

  export function format(text: string): string | null {
    if (!text.trim() || check(text)) return null;
    const toks = tokens(text).filter((t) => t.k !== 'ws');
    let out = '';
    let depth = 0;
    const pad = (): string => '\n' + '  '.repeat(depth);
    for (let i = 0; i < toks.length; i++) {
      const s = toks[i].s;
      if (s === '{' || s === '[') {
        const close = s === '{' ? '}' : ']';
        if (toks[i + 1] && toks[i + 1].s === close) {
          out += s + close;
          i++;
          continue;
        }
        depth++;
        out += s + pad();
      } else if (s === '}' || s === ']') {
        depth--;
        out += pad() + s;
      } else if (toks[i].k === 'p' && s === ',') out += ',' + pad();
      else if (toks[i].k === 'p' && s === ':') out += ': ';
      else out += s;
    }
    return out;
  }

  export function paint(box: HTMLElement, text: string): void {
    const parts: Node[] = [];
    for (const t of tokens(text)) {
      if (t.k === 'ws') {
        parts.push(document.createTextNode(t.s));
        continue;
      }
      const s = document.createElement('span');
      s.className = 'lje-' + t.k;
      s.textContent = t.s;
      parts.push(s);
    }
    box.replaceChildren(...parts);
  }

  let seq = 0;

  function part<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text?: string): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  export function wrap(area: HTMLTextAreaElement, label: string): Editor {
    const root = part('div', 'lje');
    const box = part('div', 'lje-box');
    const nums = part('div', 'lje-nums');
    const code = part('div', 'lje-code');
    const hl = part('pre', 'lje-hl');
    const bar = part('div', 'lje-bar');
    const badge = part('span', 'lje-badge');
    const fmt = part('button', 'btn lje-fmt', 'Format');
    nums.setAttribute('aria-hidden', 'true');
    hl.setAttribute('aria-hidden', 'true');
    badge.id = 'lje-badge-' + ++seq;
    badge.setAttribute('role', 'status');
    fmt.type = 'button';
    fmt.setAttribute('aria-label', 'Format ' + label);
    area.classList.add('lje-area');
    area.spellcheck = false;
    area.wrap = 'off';
    area.setAttribute('autocapitalize', 'off');
    area.setAttribute('autocomplete', 'off');
    if (area.rows < 4) area.rows = 4;
    const described = area.getAttribute('aria-describedby');
    area.setAttribute('aria-describedby', (described ? described + ' ' : '') + badge.id);
    if (area.parentNode) area.parentNode.replaceChild(root, area);
    code.append(hl, area);
    box.append(nums, code);
    bar.append(badge, fmt);
    root.append(box, bar);

    let drawn: string | null = null;
    const problem = (): Problem | null => check(area.value);
    const refresh = (): void => {
      const text = area.value;
      if (text === drawn) return;
      drawn = text;
      // A text that ends with a new line draws one more line behind.
      paint(hl, text + '\n');
      const p = check(text);
      const lines = text.split('\n').length;
      const rows: Node[] = [];
      for (let n = 1; n <= lines; n++) {
        const r = part('span', p && p.line === n ? 'lje-ln is-bad' : 'lje-ln', String(n));
        rows.push(r);
      }
      nums.replaceChildren(...rows);
      root.classList.toggle('is-bad', !!p);
      root.classList.toggle('is-blank', !text.trim());
      badge.textContent = !text.trim() ? '' : p ? 'Invalid JSON: line ' + p.line + ', column ' + p.col + ': ' + p.msg : 'Valid JSON';
      fmt.disabled = !!p || !text.trim() || area.disabled;
      sync();
    };
    const sync = (): void => {
      hl.scrollTop = area.scrollTop;
      hl.scrollLeft = area.scrollLeft;
      nums.scrollTop = area.scrollTop;
    };
    // A value set from a script, such as a reset or a restore, draws as
    // one typed does.
    const proto = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value');
    if (proto && proto.get && proto.set) {
      const get = proto.get;
      const set = proto.set;
      Object.defineProperty(area, 'value', {
        configurable: true,
        get() {
          return get.call(area);
        },
        set(v: string) {
          set.call(area, v);
          refresh();
        },
      });
    }
    area.addEventListener('input', refresh);
    area.addEventListener('scroll', sync);
    fmt.addEventListener('click', (e) => {
      e.preventDefault();
      const out = format(area.value);
      if (out === null) return;
      area.value = out;
      area.dispatchEvent(new Event('input', { bubbles: true }));
      area.focus();
    });
    refresh();
    return { root, area, badge, refresh, problem };
  }

  export function make(text: string, label: string): Editor {
    const area = document.createElement('textarea');
    area.value = text;
    return wrap(area, label);
  }
}
