// Runs in the head, before the page paints, so a saved look never flashes
// the default first. It runs before every other script, so it uses none.
// A page the server serves comes with the look on <html>, from the config
// file, and takes nothing from the browser: the old button's choice stays
// behind. Any other page takes the three choices the Theme dialog keeps in
// localStorage (looprail.theme.stores), the mode under looprail-theme as
// the sun and moon button kept it.
(() => {
  const root = document.documentElement;
  if (root.dataset.themeStore === 'config' && /^https?:$/.test(location.protocol)) return;
  try {
    const mode = localStorage.getItem('looprail-theme');
    const style = localStorage.getItem('looprail-theme-style');
    const vision = localStorage.getItem('looprail-color-vision');
    if (mode === 'light' || mode === 'dark') root.dataset.theme = mode;
    if (style && /^[a-z-]+$/.test(style) && style !== 'autumn') root.dataset.palette = style;
    if (vision === 'protanopia' || vision === 'deuteranopia' || vision === 'tritanopia') root.dataset.vision = vision;
  } catch {
    // No storage: the page shows the default look, after the device.
  }
})();
