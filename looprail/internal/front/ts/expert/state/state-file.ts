// state-file.js stands in for the run, as window.looprailStateFile, on a
// page looprail render wrote whose looprails keep state, so the scripts
// that draw a run's [state] on the live page, live-state.js,
// live-state-line.js and live-state-view.js, draw a file's the same way. A
// file has no run: it answers what the live page holds for a run that
// changed none of its state yet.
//
//   design()         The state part of the design event of the looprail
//                    the page shows, which each view carries in its
//                    statedata as render built it from the file, or no
//                    step while it shows none, as a folder's list.
//   states()         A state view for the looprail and for each looprail
//                    step whose looprail keeps state, in the design's
//                    order, keyed by its page path, as ticket/checks/ ('' for
//                    the looprail): each entry at its default, no change
//                    and no step seen writing it.
//   state(key)       The state view of key, or null.
//   content(of)      Resolves a records search to no record, the history
//                    of an entry that never changed, and anything else to
//                    an error: a file has no run to read.
//   step, all, elapsed, onState, onPaint
//                    What a run would say of its steps and changes: none.
//
// It answers looprail.state.Source, as looprail.live does on the live page.
namespace looprail.stateFile {
  const NONE: looprail.state.Design = { looprail: '', path: '', steps: [] };
  let designs: Map<string, looprail.state.Design | null> | null = null;

  function read(): Map<string, looprail.state.Design | null> {
    if (designs) return designs;
    const got = new Map<string, looprail.state.Design | null>();
    designs = got;
    document.querySelectorAll('.view[data-view] > script.statedata').forEach((el) => {
      const v = el.parentNode as HTMLElement;
      try {
        got.set(v.dataset.view || '', JSON.parse(el.textContent || '') as looprail.state.Design | null);
      } catch (e) {
        setTimeout(() => {
          throw e;
        });
      }
    });
    return got;
  }

  export function design(): looprail.state.Design {
    return read().get(document.body.dataset.lr || '') || NONE;
  }

  // fresh is the state view of a run that changed none of decls. It runs
  // once the page started, when live-state.js, carried after this script,
  // is there.
  function fresh(key: string, decls: LooprailDesignState[]): LooprailStateView {
    const values: Record<string, unknown> = {};
    decls.forEach((e) => {
      values[e.name] = looprail.state.initial(e);
    });
    return { key: key, prefix: key, values: values, changes: 0, entries: {}, units: [] };
  }

  export function states(): LooprailStateView[] {
    const d = design();
    const out: LooprailStateView[] = [];
    if (d.state && d.state.length) out.push(fresh('', d.state));
    d.steps.forEach((s) => {
      if (s.runs && s.runs.state && s.runs.state.length) out.push(fresh(s.step + '/', s.runs.state));
    });
    return out;
  }

  export function state(key: string): LooprailStateView | null {
    return states().filter((v) => v.key === key)[0] || null;
  }

  export function content(of: string): Promise<LooprailReply> {
    if (of === 'search') return Promise.resolve({ status: 200, body: { records: [] } });
    return Promise.resolve({ status: 404, body: { error: 'A file looprail render drew has no run to read' } });
  }

  export function step(): LooprailStepView | null {
    return null;
  }
  export function all(): LooprailStepView[] {
    return [];
  }
  export function elapsed(): string {
    return '';
  }
  export function onState(): void {}
  export function onPaint(): void {}
}

// The scripts still in JavaScript call it as window.looprailStateFile.
window.looprailStateFile = looprail.stateFile;
