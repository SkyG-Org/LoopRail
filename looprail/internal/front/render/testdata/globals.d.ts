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
  text(base: string): string;
  base(): string;
  paint(): void;
}

interface Window {
  LooprailKit: LooprailKit;
  looprailAsk: any;
  looprailConfirm: any;
  looprailDesign: any;
  looprailDetail: any;
  looprailFailure: any;
  looprailGraph: any;
  looprailHash: any;
  looprailIcons: Record<string, string>;
  looprailIO: any;
  looprailItems: any;
  looprailLine: any;
  looprailLineFit: { redraws(width: number, fitted: number, rendered: number): boolean; THRESHOLD: number };
  looprailLive: any;
  looprailMarkdown: any;
  looprailMigrate: any;
  looprailNodes: any;
  looprailNotesModel: any;
  looprailOp: any;
  looprailOpStatus: any;
  looprailPanel: any;
  looprailRecords: any;
  looprailState: any;
  looprailStateFile: any;
  looprailTab: LooprailTab;
  looprailTabName: (name: string) => void;
  looprailTabTitle: (title: string) => void;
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
