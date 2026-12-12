// live-trail-names is how the jump index of live-trail says the
// items of its entries, with no page under it, so Node tests it
// (live-trail-names.test.js).
//
//   named(label)        { text, raw }: a label that is a JSON value says its
//                       step, else its branch, else its first words, and
//                       keeps the value as raw; any other says itself, raw '',
//                       as does a plain name in brackets, such as [wip] auth.
//                       A value cut short, which does not parse but which
//                       looprail.loopback.cutShort says is one, is read
//                       field by field.
//   entry(lead, item, run, loop)
//                       The name of an entry of the index: its lead and its
//                       item joined by ·, then its run, as tls r1; with
//                       neither lead nor item, run and its loop, as run 2.
//   tail(labels)       The path that every one of two or more labels ends
//                       in and none is only, such as /.worktrees, which the
//                       index leaves out; else ''.
//   cut(text)           text past WIDE characters, cut in its middle.
//   said(raw, title)    What the index names an item episode by, raw its
//                       item's value and title the episode's: raw when the
//                       run cut an object or a list short, which named
//                       reads field by field, else title, so a string cut
//                       short is named as its item is, never by its cut
//                       JSON.
//
// The page loads it as looprail.trailNames.
namespace looprail.trailNames {
  export const WIDE = 60;

  // Named is how the index says an item: text, and its JSON value as raw,
  // or '' for a label that is none.
  export interface Named {
    text: string;
    raw: string;
  }

  export function named(label: string | null | undefined): Named {
    const s = String(label === undefined || label === null ? '' : label);
    if (!/^\s*[{[]/.test(s)) return { text: s, raw: '' };
    let v: unknown = null;
    let text = '';
    try {
      v = JSON.parse(s);
    } catch {
      if (!looprail.loopback.cutShort(s)) return { text: s, raw: '' };
    }
    if (v && typeof v === 'object') {
      const o = v as Record<string, unknown>;
      const vals: unknown[] = Array.isArray(v) ? v : [o.step, o.branch].concat(Object.keys(o).map((k) => o[k]));
      text = vals.filter((x) => (typeof x === 'string' && x !== '') || typeof x === 'number').map(String)[0] || '';
    } else {
      const field = (k: string): string => {
        const f = new RegExp('"' + k + '"\\s*:\\s*"([^"]+)').exec(s);
        return f ? f[1] : '';
      };
      text = field('step') || field('branch') || field('[^"]+');
    }
    return { text: text || '{…}', raw: s };
  }

  export function entry(lead: string, item: string, run: string, loop: number): string {
    const head = [lead, item].filter(Boolean).join(' · ');
    if (!head) return 'run ' + loop;
    return run ? head + ' ' + run : head;
  }

  export function tail(labels: string[]): string {
    if (labels.length < 2) return '';
    let s = labels[0];
    labels.forEach((l) => {
      let n = 0;
      while (n < s.length && n < l.length && s.charAt(s.length - 1 - n) === l.charAt(l.length - 1 - n)) n++;
      s = s.slice(s.length - n);
    });
    const at = s.indexOf('/');
    s = at < 0 ? '' : s.slice(at);
    return s && labels.every((l) => l.length > s.length) ? s : '';
  }

  export function cut(text: string): string {
    if (text.length <= WIDE) return text;
    const back = Math.floor((WIDE - 1) / 2);
    return text.slice(0, WIDE - 1 - back) + '…' + text.slice(text.length - back);
  }

  export function said(raw: unknown, title: string): string {
    if (typeof raw !== 'string') return title;
    try {
      JSON.parse(raw);
      return title;
    } catch {
      return looprail.loopback.cutShort(raw) ? raw : title;
    }
  }
}
