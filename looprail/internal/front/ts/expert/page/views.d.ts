// The views of the page's own scripts, which a page looprail render wrote
// and the live page both carry: the steps design.ts holds and the Line view
// draws, and the shapes page.ts and line.ts give the other scripts.

// LooprailDesignStep is a step as design.ts holds it, in the shape the Line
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

// LooprailDesignLooprail is one looprail as design.ts holds it.
interface LooprailDesignLooprail {
  id: string;
  name: string;
  summary: string;
  steps: LooprailDesignStep[];
  byId?: Map<string, LooprailDesignStep>;
}

// LooprailLine is how page.ts shows the line of a looprail, or hides it in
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

// LooprailHash is the address as page.ts reads it: id~mode~target.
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
