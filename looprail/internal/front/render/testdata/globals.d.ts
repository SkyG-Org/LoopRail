// The globals the page's scripts, and the scripts its tests put on the
// page, hang on window. TestPageScriptsTypeCheck reads it with --checkJs.

interface LooprailKit {
  mini(kind: string, size?: number): string;
  icon(kind: string): string;
  defs(prefix?: string): string;
  esc(s: unknown): string;
  short(path: string | string[]): string;
  count(n: number): string;
  copy(text: string): Promise<boolean>;
  ready(fn: () => void): void;
  start(): void;
  schema: LooprailSchema;
}

// LooprailSchema reads the JSON Schema of an input or a state entry, which
// the forms and the state view draw from.
interface LooprailSchema {
  types(s: any): string[];
  only(s: any, name: string): boolean;
  numeric(s: any): boolean;
  word(v: any): string;
  choices(s: any): string[] | null;
  typeWord(s: any): string;
  control(s: any): { kind: string; values?: string[]; mode?: string };
  read(s: any, text: string): any;
  empty(s: any): any;
  columns(s: any): { name: string; words: string; description: string }[];
}

interface LooprailTab {
  name: string;
  title: string;
  lead: string;
  text(base: string): string;
  whole(text: string): string;
  base(): string;
  paint(): void;
}

// LooprailModal is the shell of the live page's modals, whose API the header
// of live-modal.js gives.
interface LooprailModalPart {
  ov: HTMLElement;
  scrim: HTMLElement;
  sheet: HTMLElement;
  head: HTMLElement;
  body: HTMLElement;
  foot: HTMLElement;
  name: string;
  open(from?: Element | null): boolean;
  close(quiet?: boolean, why?: string): void;
  isOpen(): boolean;
  focusIn(): void;
  busy(on: boolean): void;
  key(e: KeyboardEvent): void;
}

interface LooprailModal {
  make(opts: {
    el: string;
    size?: string;
    tint?: string;
    label?: string;
    describe?: string;
    cls?: { ov?: string; scrim?: string; sheet?: string; head?: string; body?: string; foot?: string };
    close?: string;
    answers?: string;
    first?: () => Element | null;
    fallback?: () => Element | null;
    onKey?: (e: KeyboardEvent) => boolean;
    onOpen?: () => void;
    onClose?: (why: string) => void;
  }): LooprailModalPart | null;
  open(): LooprailModalPart | null;
  openName(): string;
  other(): boolean;
  busy(): boolean;
  onFree(fn: () => void): () => void;
  queue: { add(key: string, fn: () => void): void; remove(key: string): void; has(key: string): boolean };
  hold(fn: () => void): void;
  toast(words: string): void;
}

interface Window {
  LooprailKit: LooprailKit;
  looprailModal: LooprailModal;
  looprailAsk: any;
  looprailConfirm: any;
  looprailDesign: any;
  looprailDetail: any;
  looprailFailure: any;
  looprailGraph: any;
  looprailHash: any;
  looprailIcons: Record<string, string>;
  looprailFrames: Record<string, string[]>;
  looprailIO: any;
  looprailItems: any;
  looprailLine: any;
  looprailLineFit: { redraws(width: number, fitted: number, rendered: number): boolean; THRESHOLD: number };
  looprailLive: any;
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
  looprailMarkdown: any;
  markdownit: any;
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
  looprailTab: LooprailTab;
  looprailTabName: (name: string) => void;
  looprailTabTitle: (title: string) => void;
  looprailTabLead: (lead: string) => void;
  looprailTrack: any;
  looprailTrail: any;
  looprailTrailNames: {
    named(label: string): { text: string; raw: string };
    tail(labels: string[]): string;
    cut(text: string): string;
    WIDE: number;
  };
  feed: any;
  testBriefs: any;
  testDesign: any;
  testOutputs: any;
  testSnapshot: any;
  testRecords: any;
  testStateRun: any;
  testStates: any;
  testElements: any;
  searchRecords: any;
  searchCap: number;
  statusFed: any;
}

declare var LooprailKit: LooprailKit;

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
