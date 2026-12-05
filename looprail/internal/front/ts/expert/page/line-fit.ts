// line-fit is the decision line.js makes each time it fits the Line to its
// width, with no page under it, so Node tests it (line-fit.test.js).
namespace looprail.lineFit {
  export const THRESHOLD = 40;

  // redraws says whether the rows are drawn anew: the Line has a width, and
  // it differs by more than THRESHOLD px from fitted, the width the Line was
  // last fitted to, or from rendered, the width of its last full render.
  // The first makes a toggle's redraw depend on that one change, not on the
  // fits before it; the second keeps a slow drag, whose every step is
  // small, from leaving the rows drawn for a width the Line has long left.
  // A smaller change only draws the track.
  export function redraws(width: number, fitted: number, rendered: number): boolean {
    return !!width && (Math.abs(width - fitted) > THRESHOLD || Math.abs(width - rendered) > THRESHOLD);
  }
}

// line.js still calls it as window.looprailLineFit.
if (typeof window !== 'undefined') window.looprailLineFit = looprail.lineFit;
