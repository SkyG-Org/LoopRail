// The theme button flips between light and dark, starting from what the
// device uses, and remembers the choice; theme-head.js applies it on the
// next load before the page paints.
document.addEventListener('DOMContentLoaded', () => {
  const button = document.getElementById('theme-toggle');
  const root = document.documentElement;
  const device = window.matchMedia('(prefers-color-scheme: dark)');
  if (!button) return;
  const dark = (): boolean => (root.dataset.theme ? root.dataset.theme === 'dark' : device.matches);
  const label = (): void => button.setAttribute('aria-label', dark() ? 'Switch to the light theme' : 'Switch to the dark theme');
  button.addEventListener('click', () => {
    const theme = dark() ? 'light' : 'dark';
    root.dataset.theme = theme;
    try {
      localStorage.setItem('looprail-theme', theme);
    } catch {
      // The choice lasts until the page reloads.
    }
    label();
  });
  device.addEventListener('change', label);
  label();
});
