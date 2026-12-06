// The run's tab icons, and the frames of those that move, as data URLs,
// which runIconsJS in render/favicon.go puts on the root before live.js is
// read.
declare namespace looprail {
  const icons: Record<string, string> | undefined;
  const frames: Record<string, string[]> | undefined;
}
