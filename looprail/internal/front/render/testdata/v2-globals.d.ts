// The globals the V2 page's scripts, and the scripts its tests put on the
// page, hang on window. TestV2ScriptsTypeCheck reads it with --checkJs.

interface LooprailKit {
  mini(kind: string, size?: number): string;
  icon(kind: string): string;
  defs(prefix?: string): string;
  esc(s: unknown): string;
}

interface Window {
  LooprailKit: LooprailKit;
  looprailDetail: any;
  looprailFailure: any;
  looprailGraph: any;
  looprailHash: any;
  looprailIO: any;
  looprailItems: any;
  looprailLine: any;
  looprailLive: any;
  looprailMarkdown: any;
  looprailNodes: any;
  looprailOp: any;
  looprailOpStatus: any;
  looprailPanel: any;
  looprailRecords: any;
  looprailTrack: any;
  looprailTrail: any;
  feed: any;
  searchRecords: any;
  searchCap: number;
  statusFed: any;
}

declare var LooprailKit: LooprailKit;

// The events the scripts send each other with a detail.
interface LooprailEvents {
  'looprail-answer': CustomEvent;
  'looprail-card-shown': CustomEvent;
  'looprail-note': CustomEvent;
  'looprail-notes': CustomEvent;
  'looprail-panel': CustomEvent;
  'looprail-trail': CustomEvent;
}
interface DocumentEventMap extends LooprailEvents {}
interface WindowEventMap extends LooprailEvents {}
interface HTMLElementEventMap extends LooprailEvents {}
