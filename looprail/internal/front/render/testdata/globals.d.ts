// The globals the page's scripts hang on window, split by the scripts that
// own them: globals-kit.d.ts (kit.js and markdown.js), globals-page.d.ts
// (the page's views), globals-live.d.ts (live.js), globals-modal.d.ts
// (live-modal.js) and this file, every other global of the page.
// test-globals.d.ts holds what only the tests put on window.
// TestPageScriptsTypeCheck reads every globals*.d.ts and test-globals.d.ts
// with --checkJs.

interface Window {
  looprailAsk: any;
  looprailConfirm: any;
  looprailDetail: any;
  looprailFailure: any;
  looprailGraph: any;
  looprailIO: any;
  looprailItems: any;
  looprailLoopback: {
    named(raw: unknown, i: number): { text: string; full: string; title: boolean; bare?: boolean };
    short(title: string): string;
    cap(max: number | null | undefined, n?: number): { text: string; known: boolean; left: number | null; hint: string };
    times(n: number, more: boolean): string;
    more(n: number): string;
    path(parts: { step: string; text: string; full: string }[]): { step: string; text: string; full: string }[];
    WIDE: number;
    SHORT: number;
  };
  looprailMigrate: any;
  looprailNodes: any;
  looprailNotesModel: any;
  looprailOp: any;
  looprailOpStatus: any;
  looprailRequests: any;
  looprailPanel: any;
  looprailRecords: any;
  looprailState: any;
  looprailStateFile: any;
  looprailTrack: any;
  looprailTrail: any;
  looprailTrailNames: {
    named(label: string): { text: string; raw: string };
    tail(labels: string[]): string;
    cut(text: string): string;
    WIDE: number;
  };
}

// Node's module object, which the pure page modules export themselves on when it exists.
declare var module: any;

// The events the scripts send each other with a detail.
interface LooprailEvents {
  'looprail-answer': CustomEvent;
  'looprail-card-shown': CustomEvent;
  'looprail-note': CustomEvent;
  'looprail-notes': CustomEvent;
  'looprail-panel': CustomEvent;
  'looprail-state-open': CustomEvent;
  'looprail-state-trace': CustomEvent;
  'looprail-trail': CustomEvent;
}
interface DocumentEventMap extends LooprailEvents {}
interface WindowEventMap extends LooprailEvents {}
interface HTMLElementEventMap extends LooprailEvents {}
