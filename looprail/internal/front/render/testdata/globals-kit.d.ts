// The globals of kit.js and markdown.js, which every page carries, and of
// the markdown-it they render through. The tests read every globals*.d.ts
// with --checkJs, as globals.d.ts says.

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
// the forms and the state view draw from. A schema and a value are JSON of
// any shape, which the scripts read field by field, so they stay any.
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

// LooprailMarkdownOptions are the opts of looprailMarkdown, as the header of
// markdown.js gives them: cls adds classes to the container, shift moves the
// headings down, and refs gives a reference's value as text, or undefined
// when the run has none yet, or with true gives none.
interface LooprailMarkdownOptions {
  cls?: string;
  shift?: number;
  refs?: ((ref: string) => string | undefined) | true | null;
}

// LooprailMarkdown renders agent text and briefs as Markdown: called, it is
// the container of the class md.
interface LooprailMarkdown {
  (source: string, opts?: LooprailMarkdownOptions): HTMLDivElement;
  html(source: string, opts?: LooprailMarkdownOptions): string;
  prose(text: unknown): boolean;
  allowed(url: string): boolean;
  brief(source: string, path?: string): HTMLDivElement;
  hasPlaceholder(source: string, path?: string): boolean;
}

interface Window {
  LooprailKit: LooprailKit;
  looprailMarkdown: LooprailMarkdown;
  // markdownit is the vendored markdown-it, which no declaration of its own
  // comes with: the page loads it as a script, and markdown.js alone calls it.
  markdownit: any;
}

declare var LooprailKit: LooprailKit;
