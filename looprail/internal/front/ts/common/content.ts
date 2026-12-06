// content names what the server's content route reads: a step's whole
// output.log, a note, a turn's lines, a brief or the run's state. Both
// pages read it, the Expert page through looprail.live and the Simple
// page's Steps panel on Show log, so they ask for each the same way.
namespace looprail.content {
  // url is the address that reads content of the kind of, with params; a
  // param that is undefined or null is left out.
  export function url(of: string, params: Record<string, unknown>): string {
    const q = new URLSearchParams({ of });
    Object.keys(params).forEach((k) => {
      const v = params[k];
      if (v !== undefined && v !== null) q.set(k, String(v));
    });
    return 'content?' + q.toString();
  }

  // output is the address of the whole output.log of the step named step,
  // in the events, or of its item when item is given.
  export function output(step: string, item?: number | string | null): string {
    return url('output', { step, item: item === '' ? undefined : item });
  }
}
