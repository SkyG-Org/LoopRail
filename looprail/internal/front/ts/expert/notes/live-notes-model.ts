// live-notes-model is what live-notes decides with no page under it, so
// Node tests it (live-notes-model.test.js): what a note says, where the
// notes go for a width, and the toggle's stored choice.
//
//   tail, lastLine, firstLine   The text rules: the end of a growing line
//                               kept behind an ellipsis, a text's last and
//                               first line.
//   layoutFor(pane, win, on)    { mode, cw, nw, cl, chars }: where the notes
//                               go in a Line pane pane px wide in a window
//                               win px wide, with the notes on or off. mode
//                               is margin, under or off; cw, nw and cl the
//                               column's and a note's width and the
//                               column's left, all 0 unless margin; chars
//                               how many characters a note line holds.
//   readToggle(storage)         Whether the notes are on: they are unless
//                               the stored choice is '0'.
//   writeToggle(storage, on)    Stores the choice, leaving it to the page
//                               when the storage refuses.
//   forData(env)                { said, newest, content, lineHTML,
//                               scopeHTML, took } over the data layer env
//                               gives: rows(key), latest(key),
//                               crumbs(key, base), parent(key),
//                               summary(key, loop), within(key, other),
//                               short(path), esc(text) and elapsed(from,
//                               to). It reads no document.
//
// The page has it as looprail.notesModel.
namespace looprail.notesModel {
  // The column runs CMIN to CMAX wide beside a note NMIN to NMAX wide,
  // NPREF if it can, GAP right of it, in a pane PAD in from each side.
  const CMIN = 600;
  const CMAX = 720;
  const NMIN = 240;
  const NPREF = 300;
  const NMAX = 440;
  export const GAP = 22;
  const PAD = 16;
  const WIDE = 900;
  const KEY = 'looprail-notes';
  // A settled node's note is its summary.
  const SETTLED: Record<string, boolean> = { passed: true, skipped: true };
  const TAGS: Record<string, string> = { shell: '$', agent: 'tool', api: 'api', mcp: 'mcp' };

  // Row is what a note reads of a row of looprail.records: its first
  // record's id, its node key and loop, where it came from and what it is,
  // its text, the times of its first and last record, how a call ended,
  // whether it failed, and an output's lines.
  export interface Row {
    id: string;
    key: string;
    loop: number;
    source: string;
    kind: string;
    text: string;
    began?: string;
    ended?: string;
    end?: { text: string } | null;
    failed?: boolean;
    lines?: string[] | null;
  }

  // Layout is where the notes go, as layoutFor says.
  export interface Layout {
    mode: 'margin' | 'under' | 'off';
    cw: number;
    nw: number;
    cl: number;
    chars: number;
  }

  // Storage is the part of localStorage the toggle uses.
  export interface Storage {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
  }

  // Env is the data layer forData reads.
  export interface Env {
    rows(key: string): Row[];
    latest(key: string): { row: Row } | null;
    crumbs(key: string, base: string): string[];
    parent(key: string): string | null;
    summary(key: string, loop: number): string;
    within(key: string, other: string): boolean;
    short(path: string[]): string;
    esc(text: unknown): string;
    elapsed(from: string | undefined, to: string | undefined): string;
  }

  // Said is how a row reads on a note: a tag, its text, how it ended and
  // its class, its own class, what opens it, and the file it names.
  export interface Said {
    tag: string;
    text: string;
    what: string;
    cls?: string;
    end?: string;
    endCls?: string;
    file?: string;
  }

  // Sum is a note line of a settled node's summary, which live-notes gives
  // the node's key and loop; Shown a line of a row, with its path below
  // the note's node.
  export interface Sum {
    sum: string;
    key?: string | null;
    loop?: number;
  }
  export interface Shown {
    w: Row;
    path: string;
  }
  export type Line = Sum | Shown;

  // Node is the node of a note: key, null for a node of several keys, its
  // loop, keys, whether it is a fold, how many lines it shows and its state.
  export interface Node {
    key: string | null;
    loop: number;
    keys: string[];
    fold?: boolean;
    max: number;
    state: string;
  }

  // Notes is what forData gives.
  export interface Notes {
    said(w: Row, chars: number): Said;
    newest(ks: string[], base: string, max: number): Shown[];
    content(n: Node): Line[];
    lineHTML(x: Line, age: number, chars: number): string;
    scopeHTML(ks: string[]): string;
    took(w: Row): string;
  }

  export function lastLine(t: string | null | undefined): string {
    const ls = String(t || '')
      .replace(/\s+$/, '')
      .split('\n');
    return ls[ls.length - 1];
  }
  export function firstLine(t: string | null | undefined): string {
    return String(t || '')
      .replace(/^\s+/, '')
      .split('\n')[0];
  }
  // tail keeps the end of a line that grows: the newest words show.
  export function tail(t: string, n: number): string {
    const c = Array.from(t);
    return c.length > n ? '…' + c.slice(c.length - n + 1).join('') : t;
  }
  function time(t: string | undefined): number {
    const n = t ? Date.parse(t) : NaN;
    return isNaN(n) ? 0 : n;
  }
  function when(w: Row): number {
    return time(w.ended || w.began);
  }

  // layoutFor is where the notes go: in the margin right of a column that
  // narrows to 600-720 px while the pane and the window are 900 px wide or
  // more and the margin holds a note, under their nodes otherwise.
  export function layoutFor(pane: number, win: number, on: boolean): Layout {
    const room = pane - 2 * PAD - GAP;
    const margin = !!on && pane >= WIDE && win >= WIDE && room - CMIN >= NMIN;
    const mode = on ? (margin ? 'margin' : 'under') : 'off';
    let cw = 0;
    let nw = 0;
    let cl = 0;
    let chars: number;
    if (margin) {
      cw = Math.max(CMIN, Math.min(CMAX, room - NPREF));
      nw = Math.min(NMAX, room - cw);
      cl = PAD + Math.max(0, Math.floor((room - cw - nw) / 2));
      chars = Math.max(20, Math.floor((nw - 64) / 7));
    } else chars = Math.max(24, Math.floor((Math.min(pane, CMAX) - 150) / 7));
    return { mode, cw, nw, cl, chars };
  }

  export function readToggle(storage: Storage): boolean {
    try {
      return storage.getItem(KEY) !== '0';
    } catch {
      return true;
    }
  }
  export function writeToggle(storage: Storage, on: boolean): void {
    try {
      storage.setItem(KEY, on ? '1' : '0');
    } catch {
      // the choice lasts until the page reloads
    }
  }

  function isSum(x: Line): x is Sum {
    return 'sum' in x;
  }

  export function forData(env: Env): Notes {
    function took(w: Row): string {
      const ms = time(w.ended) - time(w.began);
      if (!(ms >= 100)) return '';
      return ms < 10000 ? (ms / 1000).toFixed(1) + 's' : env.elapsed(w.began, w.ended);
    }

    // said is how a row reads on a note, its text cut to chars: a tag, its
    // text, how it ended, and what opens it.
    function said(w: Row, chars: number): Said {
      if (w.kind === 'thought' || w.kind === 'message') {
        const t = tail(lastLine(w.text), chars);
        return { tag: w.kind === 'thought' ? 'think' : 'says', text: w.kind === 'thought' ? '“' + t : t, cls: w.kind === 'thought' ? 'is-think' : '', what: 'stream' };
      }
      if (w.kind === 'output') return { tag: 'out', text: firstLine((w.lines || [w.text]).filter((l) => l.trim())[0] || ''), cls: 'is-bad', what: 'failure' };
      if (w.kind === 'file') return { tag: 'file', text: firstLine(w.text), what: 'files', file: firstLine(w.text) };
      if (w.kind === 'call') {
        const end = w.end ? (w.failed ? '✗ ' + tail(firstLine(w.end.text), 24) : '✓' + (took(w) ? ' ' + took(w) : '')) : '⋯';
        return { tag: TAGS[w.source] || w.source, text: firstLine(w.text), end, endCls: w.end ? (w.failed ? 'bad' : 'ok') : '', cls: w.failed ? 'is-failed' : '', what: w.failed ? 'failure' : 'stream' };
      }
      if (w.kind === 'result') return { tag: TAGS[w.source] || w.source, text: firstLine(w.text), cls: w.failed ? 'is-bad' : '', what: w.failed ? 'failure' : 'stream' };
      return { tag: w.kind || w.source, text: firstLine(w.text), what: 'stream' };
    }

    // newest is the rows of the node keys ks to show, oldest first, at most
    // max: their own, and the newest row from inside each, with its path
    // below base.
    function newest(ks: string[], base: string, max: number): Shown[] {
      let out: Shown[] = [];
      ks.forEach((k) => {
        env.rows(k).forEach((w) => {
          out.push({ w, path: base !== k ? env.short(env.crumbs(w.key, base)) : '' });
        });
        const up = env.latest(k);
        if (up) out.push({ w: up.row, path: env.short(env.crumbs(up.row.key, base)) });
      });
      const seen = new Set<Row>();
      out = out.filter((x) => {
        if (seen.has(x.w)) return false;
        seen.add(x.w);
        return true;
      });
      out.sort((a, b) => when(a.w) - when(b.w));
      return out.slice(-max);
    }

    // content is what the note of the node n shows: the summary line of a
    // settled node, else its newest rows. n is { key, loop, keys, fold,
    // max, state }, key null for a node of several keys.
    function content(n: Node): Line[] {
      if (n.key && !n.fold && SETTLED[n.state]) {
        const s = env.summary(n.key, n.loop);
        if (s) return [{ sum: s }];
      }
      // A fold's paths start below its step, a stop's for several
      // executions at the top.
      return newest(n.keys, n.fold ? env.parent(n.keys[0]) || '' : n.key || '', n.max);
    }

    function lineHTML(x: Line, age: number, chars: number): string {
      const E = env.esc;
      if (isSum(x)) {
        return (
          '<button type="button" class="ln-l is-sum" data-row-key="' +
          E(x.key) +
          '" data-row-loop="' +
          x.loop +
          '" title="' +
          E(x.sum) +
          '">' +
          '<span class="ln-tg">∑</span><span class="ln-tx">' +
          E(x.sum) +
          '</span></button>'
        );
      }
      const w = x.w;
      const s = said(w, chars);
      return (
        '<button type="button" class="ln-l o' +
        age +
        (s.cls ? ' ' + s.cls : '') +
        '" data-record="' +
        E(w.id) +
        '" data-row-key="' +
        E(w.key) +
        '" data-row-loop="' +
        w.loop +
        '"' +
        ' data-what="' +
        s.what +
        '"' +
        (s.file ? ' data-file="' + E(s.file) + '"' : '') +
        ' title="' +
        E((x.path ? x.path + ': ' : '') + String(w.text).slice(0, 300)) +
        '">' +
        '<span class="ln-tg">' +
        E(s.tag) +
        '</span><span class="ln-tx">' +
        (x.path ? '<span class="ln-path">' + E(x.path) + '</span>' : '') +
        E(s.text) +
        '</span>' +
        (s.end ? '<span class="ln-end' + (s.endCls ? ' is-' + s.endCls : '') + '">' + E(s.end) + '</span>' : '') +
        '</button>'
      );
    }

    // scopeHTML is the ⟩ of the note of the node keys ks: the nearest key
    // whose subtree holds them all.
    function scopeHTML(ks: string[]): string {
      const E = env.esc;
      let k: string | null | undefined = ks[0];
      while (k) {
        const at: string = k;
        if (ks.every((x) => env.within(at, x))) break;
        k = env.parent(at);
      }
      if (!k) return '';
      return '<button type="button" class="ln-sc" data-scope="' + E(k) + '" title="Show only this in the trail" aria-label="Show only ' + E(k) + ' in the trail">⟩</button>';
    }

    return { said, newest, content, lineHTML, scopeHTML, took };
  }
}

// The scripts still in JavaScript call it as window.looprailNotesModel.
if (typeof window !== 'undefined') window.looprailNotesModel = looprail.notesModel;
