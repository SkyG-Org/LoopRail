// line-fit.js is the decision line.js makes each time it fits the Line to its
// width, with no page under it, so Node tests it (nodetest/line-fit.test.js).
//
//   redraws(width, fitted, rendered)
//                            Whether the rows are drawn anew: the Line has a
//                            width, and it differs by more than 40 px from
//                            fitted, the width the Line was last fitted to,
//                            or from rendered, the width of its last full
//                            render. The first makes a toggle's redraw
//                            depend on that one change, not on the fits
//                            before it; the second keeps a slow drag, whose
//                            every step is small, from leaving the rows drawn
//                            for a width the Line has long left. A smaller
//                            change only draws the track.
//
// The page loads it as window.looprailLineFit, Node as a module.
(function (host) {
  'use strict';
  var THRESHOLD = 40;
  function redraws(width, fitted, rendered) {
    return !!width && (Math.abs(width - fitted) > THRESHOLD || Math.abs(width - rendered) > THRESHOLD);
  }
  var fit = { redraws: redraws, THRESHOLD: THRESHOLD };
  host.looprailLineFit = fit;
  if (typeof module !== 'undefined' && module.exports) module.exports = fit;
})(typeof window !== 'undefined' ? window : globalThis);
