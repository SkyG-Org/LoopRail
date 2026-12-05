// What only the page's browser tests put on window: the feed they drive the
// live page with, and the fixtures they hand it. The tests read it beside
// every globals*.d.ts; the page's own scripts never see it. The fixtures are
// each test's own data, of any shape, so they stay any.

interface Window {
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
