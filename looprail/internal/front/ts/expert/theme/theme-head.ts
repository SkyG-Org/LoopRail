// Runs in the head, before the page paints, so a saved theme never flashes
// the device's first. It runs before every other script, so it uses none.
try {
  const saved = localStorage.getItem('looprail-theme');
  if (saved === 'light' || saved === 'dark') document.documentElement.dataset.theme = saved;
} catch {
  // No storage: the page follows the device.
}
