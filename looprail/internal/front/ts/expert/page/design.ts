// design.js holds the steps of each looprail the page shows, in the shape
// the Line view draws them: of(id) answers the looprail of the view id,
// { id, name, summary, steps, byId }. A step is { id, name, kind, parent,
// needs, note, forEach, layer, at, desc, path, onFail: { to, loops }, runs,
// view, brief: { path, text }, reads, writes, when, run, inputs }, its ids
// those of the page's cards, and what a looprail does not say left out.
//
// The live page puts the looprail it drew from the run's design event with
// put(id, looprail). A page looprail render wrote holds its looprails in
// its step data and cards, and of reads them from there: a step's path is
// there only in a looprail that keeps state, whose chips need it.
namespace looprail.design {
  const given = new Map<string, LooprailDesignLooprail>();
  const read = new Map<string, LooprailDesignLooprail | null>();
  const $ = (sel: string, el: ParentNode): HTMLElement | null => el.querySelector<HTMLElement>(sel);
  const $$ = (sel: string, el?: ParentNode | null): HTMLElement[] => Array.from((el || document).querySelectorAll<HTMLElement>(sel));

  function txt(el: Element | null | undefined): string {
    return el ? (el.textContent ?? '').replace(/\s+/g, ' ').trim() : '';
  }
  function words(s: string | undefined): string[] {
    return (s || '').split(' ').filter(Boolean);
  }
  function viewEl(id: string): HTMLElement | undefined {
    return $$('.view[data-view]').filter((v) => v.dataset.view === id)[0];
  }

  function readCard(card: HTMLElement, s: LooprailDesignStep): void {
    s.desc = txt($(':scope > .desc', card));
    $$('.sec', card).forEach((sec) => {
      const h = txt($('h3', sec));
      const codes = (): string[] => $$('ul.refs > li', sec).map((li) => txt($('code', li)));
      if (h === 'Reads') s.reads = codes();
      else if (h === 'Writes') s.writes = codes();
      else if (h === 'Flow' || h === 'Configuration')
        $$('dt', sec).forEach((dt) => {
          const k = txt(dt);
          const dd = dt.nextElementSibling;
          if (k === 'when') s.when = txt(dd);
          if (k === 'run' && dd) s.run = (dd.textContent ?? '').trim().slice(0, 400);
        });
    });
    const run = $('.runhead .inname', card);
    if (run) s.runs = txt(run);
    $$('.run .open a', card).forEach((a) => {
      const id = (a.getAttribute('href') ?? '').slice(1);
      if (viewEl(id)) s.view = id;
    });
    const brief = $('.brief .brieftext', card);
    if (brief) s.brief = { path: txt($('.brief .path', card)), text: brief.textContent ?? '' };
    if (s.kind === 'inputs') {
      const inputs: NonNullable<LooprailDesignStep['inputs']> = [];
      s.inputs = inputs;
      $$('.group', card).forEach((g) => {
        if (txt($('h3', g)) !== 'Inputs') return;
        $$('ul.list > li', g).forEach((li) => {
          inputs.push({ name: txt($('.inname', li)), type: txt($('.type', li)), required: !!$('.req', li), desc: txt($('.idesc', li)) });
        });
      });
    }
  }

  // fromPage reads one looprail of a rendered page from its step data and
  // cards, in the order its steps run: by column, then as the file lists
  // them.
  function fromPage(id: string): LooprailDesignLooprail | null {
    const v = viewEl(id);
    const steps: LooprailDesignStep[] = [];
    const byId = new Map<string, LooprailDesignStep>();
    if (!v) return null;
    $$('.stepdata li[data-id]', v).forEach((n, i) => {
      const up = n.parentElement?.closest<HTMLElement>('li[data-id]');
      const sid = n.dataset.id ?? '';
      const card = document.getElementById(sid);
      const s: LooprailDesignStep = {
        id: sid,
        name: n.dataset.name ?? '',
        kind: n.dataset.kind ?? '',
        parent: up ? (up.dataset.id ?? '') : null,
        needs: words(n.dataset.needs),
        note: n.dataset.note || '',
        forEach: n.hasAttribute('data-foreach'),
        layer: Number(n.dataset.layer),
        at: i,
        desc: '',
        path: n.dataset.path || '',
      };
      if (n.dataset.fail) {
        const loops = /x(\d+)$/.exec(n.dataset.failLabel || '');
        s.onFail = { to: n.dataset.fail, loops: loops ? +loops[1] : null };
      }
      if (card) readCard(card, s);
      steps.push(s);
      byId.set(s.id, s);
    });
    steps.sort((a, b) => a.layer - b.layer || a.at - b.at);
    const title = $$('.top .title').filter((t) => t.dataset.view === id)[0];
    return { id, name: v.dataset.name ?? '', summary: title ? txt($('.lead', title)) : '', steps, byId };
  }

  export function of(id: string): LooprailDesignLooprail | null {
    const put = given.get(id);
    if (put) return put;
    if (!read.has(id)) read.set(id, fromPage(id));
    return read.get(id) ?? null;
  }

  export function put(id: string, looprail: LooprailDesignLooprail): void {
    looprail.byId = new Map(looprail.steps.map((s) => [s.id, s]));
    given.set(id, looprail);
  }
}

// The scripts still in JavaScript call it as window.looprailDesign.
window.looprailDesign = looprail.design;
