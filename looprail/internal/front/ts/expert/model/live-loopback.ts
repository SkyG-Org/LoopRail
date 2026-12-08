// live-loopback is how the Line view words an item and a loop back, with no
// page under it, so Node tests it (live-loopback.test.js). live-model names
// items with it and live-rows.js draws the round timelines of the gates
// that sent an item's run back.
//
//   named(raw, i)       { text, full, title }: an item's name from its value
//                       as JSON, by the rule model.Short has in Go, so the
//                       terminal UI's rows name it the same. An object
//                       with a short id (id, number, issue or ticket) is
//                       named by it, as 412; else one with a title (title,
//                       name, summary, merge_main or the first line of
//                       task) by it, shortened, as #863 follow-ups; title
//                       is set for either. Any other object or list is
//                       named by its short words, as eu/b; one with none,
//                       a blank string, null and text that is not JSON,
//                       which is a value the run cut short, as item N, N
//                       being i, counted from 0, plus 1, with bare set,
//                       so its JSON never shows; any other value by
//                       itself. A name is cut at WIDE characters; full is
//                       the name whole, or the JSON of a whole value, for
//                       a hover, never a value cut short.
//   cutShort(text)      Whether a text that does not parse is an object
//                       or a list the run cut short, not a plain name in
//                       brackets; live-trail-names asks it too.
//   short(title)        A title shortened: its issue and the words before
//                       it, as #863 follow-ups, else the title, cut at
//                       WIDE.
//   cap(max, n)         { text, known, left, hint }: a gate's max_loops in
//                       words: max N, no cap for null, or cap not reported
//                       for undefined, as a looprail drawn from the run's
//                       design has; left is how often it can still send the
//                       run back after n, for a known cap.
//   times(n, more)      ×n, and + when earlier runs are no longer kept.
//   more(n)             What the + of times says.
//   path(parts)         The parts { step, text, full } of where a gate
//                       sits, with a text equal to the one before left out.
//
// The page has it as looprail.loopback.
namespace looprail.loopback {
  export const WIDE = 24;
  const IDS = ['id', 'number', 'issue', 'ticket'];
  const TITLES = ['title', 'name', 'summary', 'merge_main', 'task'];

  // Named is an item's name: text to show, full for a hover, title when
  // the name is the item's id or title, and bare when it is item i only.
  export interface Named {
    text: string;
    full: string;
    title: boolean;
    bare?: boolean;
  }

  // Cap is a gate's max_loops in words.
  export interface Cap {
    text: string;
    known: boolean;
    left: number | null;
    hint: string;
  }

  // Part is a step of where a gate sits, with the label of its item.
  export interface Part {
    step: string;
    text: string;
    full: string;
  }

  function given<T>(x: T | null | undefined): x is T {
    return x !== undefined && x !== null;
  }

  // clip is s on one line, cut to n characters, not UTF-16 units, as
  // model.Short's labels are.
  function clip(s: string, n: number): string {
    const c = Array.from(s.replace(/\s+/g, ' ').trim());
    return c.length > n ? c.slice(0, n - 1).join('').replace(/\s+$/, '') + '…' : c.join('');
  }

  // line is the first line of a text, with no heading marks and no
  // ellipsis where the run cut it short.
  function line(t: string): string {
    return t
      .split('\n')[0]
      .replace(/^\s*#+\s*/, '')
      .replace(/(?:\s|…|\.\.\.)+$/, '')
      .trim();
  }

  export function short(t: string): string {
    const r = /#\d+/.exec(t);
    if (!r) return clip(t, WIDE);
    const head = t
      .split(':')[0]
      .replace(/\s*(?:\b(?:for|of|on|in)\s+)?#\d+\s*/gi, ' ')
      .replace(/\s+/g, ' ')
      .trim();
    return clip(r[0] + (head ? ' ' + head.toLowerCase() : ''), WIDE);
  }

  function titled(o: Record<string, unknown>): string {
    for (const k of TITLES) {
      const t = o[k];
      if (typeof t === 'string' && line(t)) return line(t);
    }
    return '';
  }

  function id(o: Record<string, unknown>): string {
    for (const k of IDS) {
      const x = o[k];
      if (((typeof x === 'string' && x !== '') || typeof x === 'number') && String(x).length <= 20) return String(x);
    }
    return '';
  }

  // words names an object or a list by its short words, as eu-west/b for
  // a region and a zone, leaving out a long one such as an image's name.
  // An object's words are in the order of its sorted keys, as model.Short
  // reads them in Go.
  function words(o: Record<string, unknown> | unknown[]): string {
    const vals = Array.isArray(o)
      ? o
      : Object.keys(o)
          .sort()
          .map((k) => o[k]);
    const w = vals
      .filter((x) => typeof x === 'string' || typeof x === 'number')
      .map((x) => String(x).replace(/\s+/g, ' ').trim())
      .filter((x) => x !== '');
    const s = w.filter((x) => x.length <= 20);
    return s.length ? s.slice(0, 3).join('/') : w.length ? w[0] : '';
  }

  // cutShort says whether a text that does not parse is an object or a
  // list the run cut short. Its start must be one, as {" or [1, so that a
  // plain name in brackets, as [auth] fix login, [[notes]] or {{tmpl}},
  // stays a name. An ellipsis the run put at the cut is left out.
  const OBJ = /^\{\s*(?:$|"(?:[^"\\]|\\.)*(?:\\?$|"\s*(?::|$)))/;
  const FIRST =
    /^(?:$|"(?:[^"\\]|\\.)*(?:\\?$|"\s*(?:,|$))|-$|-?\d+(?:\.\d*)?(?:[eE][+-]?\d*)?\s*(?:,|$)|(?:true|false|null)\s*(?:,|$)|(?:t(?:r(?:u)?)?|f(?:a(?:l(?:s)?)?)?|n(?:u(?:l)?)?)$)/;
  export function cutShort(text: string): boolean {
    const s = text.replace(/^\s+/, '').replace(/\s*(?:…|\.\.\.)$/, '');
    if (s.charAt(0) === '{') return OBJ.test(s);
    if (s.charAt(0) !== '[') return false;
    const rest = s.slice(1).replace(/^\s+/, '');
    return /^[[{]/.test(rest) ? cutShort(rest) : FIRST.test(rest);
  }

  function isObject(v: unknown): v is Record<string, unknown> {
    return !!v && typeof v === 'object' && !Array.isArray(v);
  }

  export function named(raw: unknown, i: number): Named {
    const item = 'item ' + (i + 1);
    if (!given(raw)) return { text: item, full: item, title: false };
    const s = String(raw);
    let v: unknown;
    let ok = true;
    try {
      v = JSON.parse(s);
    } catch {
      ok = false;
    }
    // Text that is not JSON is a value the run cut short: it shows as
    // item N, even on hover.
    if (!ok || v === null) return { text: item, full: item, title: false, bare: true };
    const obj = isObject(v) ? v : null;
    if (obj) {
      const k = id(obj);
      const t = titled(obj);
      if (k) return { text: clip(k, WIDE), full: t ? k + ' · ' + t : k, title: true };
      if (t) return { text: short(t), full: t, title: true };
    }
    const w = obj ? words(obj) : Array.isArray(v) ? words(v) : '';
    if (w) return { text: clip(w, WIDE), full: w, title: false };
    // A list or an object with no words of its own shows as item N, its
    // JSON kept for the hover.
    if (typeof v === 'object') return { text: item, full: s, title: false, bare: true };
    const plain = typeof v === 'string' ? v : s;
    // A blank string has no name of its own, so it is item N, as in Go.
    if (!plain.trim()) return { text: item, full: item, title: false, bare: true };
    return { text: clip(plain, WIDE), full: plain, title: false };
  }

  export function cap(max: number | null | undefined, n?: number): Cap {
    if (max === undefined) return { text: 'cap not reported', known: false, left: null, hint: 'The run did not report the max_loops of this gate.' };
    if (max === null) return { text: 'no cap', known: false, left: null, hint: 'The gate has no max_loops: it can send the run back again.' };
    return { text: 'max ' + max, known: true, left: Math.max(0, max - (n || 0)), hint: '' };
  }

  export function times(n: number, more: boolean): string {
    return '×' + n + (more ? '+' : '');
  }

  export function more(n: number): string {
    return 'At least ' + n + ': the earlier runs are no longer kept.';
  }

  export function path(parts: Part[]): Part[] {
    let prev = '';
    return parts.map((p) => {
      const same = p.text && p.text === prev;
      if (p.text) prev = p.text;
      return same ? { step: p.step, text: '', full: p.full } : p;
    });
  }
}
