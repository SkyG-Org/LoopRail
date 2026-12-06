// values says an input's or a state entry's value in words, as both pages
// show it: a list by its size and its first items, an empty value as
// empty, a string as it is and anything else as JSON, cut to a length; and
// whether a value is a secret by its name, which the page hides until a
// person reveals it. It holds no DOM. web2/details.go draws the Simple
// page's Run details card on the server by the same rules, and
// TestDetailsFollowTheSharedRules in web2 holds the two to the same
// pattern and cases.
namespace looprail.values {
  // secretName is what a secret's name holds, in any case. The rule goes by
  // the name alone: a value is never read to guess.
  export const secretName = /token|secret|password|key/i;

  // mask is what a hidden value shows.
  export const mask = '••••';

  // secret says the input or entry named name holds a secret.
  export function secret(name: string): boolean {
    return secretName.test(name);
  }

  // text is a value as plain text: a string as it is, anything else as
  // JSON.
  export function text(v: unknown): string {
    if (typeof v === 'string') return v;
    if (v === undefined) return '';
    return JSON.stringify(v);
  }

  // clip cuts s to n characters, at a word when it can, with an ellipsis.
  export function clip(s: string, n: number): string {
    const r = Array.from(s);
    if (r.length <= n) return s;
    let cut = r.slice(0, n - 1).join('');
    const i = cut.lastIndexOf(' ');
    if (i > n / 2) cut = cut.slice(0, i);
    return cut.replace(/[ ,;:.]+$/, '') + '…';
  }

  // items is how many items a list holds, in words.
  export function items(n: number): string {
    return n === 0 ? 'empty list' : n + (n === 1 ? ' item' : ' items');
  }

  // words is a value as a line says it: a list by its size, nothing or an
  // empty string as empty (an empty list when the schema says a list), and
  // anything else as text.
  export function words(v: unknown, schema?: unknown): string {
    if (Array.isArray(v)) return items(v.length);
    if (v === null || v === undefined || v === '') return looprail.kit.schema.only(schema, 'array') ? 'empty list' : 'empty';
    return text(v);
  }

  // summary is a value cut to a line of about n characters: a list by its
  // size and as many of its first items as fit, each as text; anything else
  // as words says it, clipped.
  export function summary(v: unknown, n: number, schema?: unknown): string {
    if (!Array.isArray(v) || v.length === 0) return clip(words(v, schema), n);
    const head = items(v.length) + ': ';
    const shown: string[] = [];
    let used = head.length;
    for (const x of v) {
      const t = clip(text(x), Math.max(n - head.length, 8));
      if (shown.length > 0 && used + t.length + 2 > n) break;
      shown.push(t);
      used += t.length + 2;
    }
    return head + shown.join(', ') + (shown.length < v.length ? ', …' : '');
  }

  // changes is how often an entry changed and the step that changed it
  // last, as the State view says it: "2 changes · last set by build", or
  // "last appended by" for a change that added to a list.
  export function changes(n: number, last?: { step: string; op: string } | null): string {
    const count = n === 1 ? '1 change' : n + ' changes';
    if (!last || !last.step) return count;
    return count + ' · last ' + (last.op === 'append' ? 'appended' : 'set') + ' by ' + last.step;
  }
}
