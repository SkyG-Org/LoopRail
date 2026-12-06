// The globals of the page's own views: design, line, line-fit and page,
// which a page looprail render wrote and the live page both carry. Their
// TypeScript in ts/expert/page/ keeps each as an alias of its namespace
// under looprail, for the scripts still in JavaScript. The tests read every
// globals*.d.ts with --checkJs, as globals.d.ts says.

// LooprailDesignStep is a step as design.js holds it, in the shape the Line
// view draws it: on a page looprail render wrote, from its step data and
// cards, and on the live page from the run's design event. Its ids are
// those of the page's cards, and what a looprail does not say is left out.
interface LooprailDesignStep {
  id: string;
  name: string;
  kind: string;
  parent: string | null;
  needs: string[];
  note: string;
  forEach: boolean;
  layer: number;
  at: number;
  desc: string;
  path: string;
  onFail?: { to: string; loops: number | null | undefined };
  runs?: string;
  view?: string;
  brief?: { path: string; text: string };
  reads?: string[];
  writes?: string[];
  when?: string;
  run?: string;
  inputs?: { name: string; type: string; required: boolean; desc: string }[];
}

// LooprailDesignLooprail is one looprail as design.js holds it.
interface LooprailDesignLooprail {
  id: string;
  name: string;
  summary: string;
  steps: LooprailDesignStep[];
  byId?: Map<string, LooprailDesignStep>;
}

interface LooprailDesignHub {
  of(id: string): LooprailDesignLooprail | null;
  put(id: string, looprail: LooprailDesignLooprail): void;
}

// LooprailLine is how page.js shows the line of a looprail, or hides it in
// the other views, and how the live page paints the run on it.
interface LooprailLine {
  sync(id: string | null, key?: string): void;
  steps(id: string): LooprailDesignStep[];
  draw(): void;
  inside(path: string): string[];
  busy(): boolean;
  step(id: string): LooprailDesignStep | null;
  kids(id: string): LooprailDesignStep[];
  stepAt(path: string): LooprailDesignStep | null;
  reveal(it: Element, instant: boolean): void;
}

// LooprailHash is the address as page.js reads it: id~mode~target.
interface LooprailHash {
  id: string;
  mode: string;
  target: string;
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

interface Window {
  looprailDesign: LooprailDesignHub;
  looprailHash: () => LooprailHash;
  looprailLine: LooprailLine;
  looprailLineFit: { redraws(width: number, fitted: number, rendered: number): boolean; THRESHOLD: number };
  looprailTab: LooprailTab;
  looprailTabName: (name: string) => void;
  looprailTabTitle: (title: string) => void;
  looprailTabLead: (lead: string) => void;
}
