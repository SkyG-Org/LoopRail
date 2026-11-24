// Runs in the head, before the page paints, so a saved theme never flashes
// the device's first.
try {
  var savedTheme = localStorage.getItem('looprail-theme');
  if (savedTheme === 'light' || savedTheme === 'dark') document.documentElement.dataset.theme = savedTheme;
} catch (e) { /* no storage: the page follows the device */ }
