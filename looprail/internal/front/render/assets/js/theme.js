// The theme button flips between light and dark, starting from what the
// device uses, and remembers the choice; theme-head.js applies it on the
// next load before the page paints.
document.addEventListener('DOMContentLoaded', function () {
  'use strict';
  var button = document.getElementById('theme-toggle'), root = document.documentElement, device = window.matchMedia('(prefers-color-scheme: dark)');
  if (!button) return;
  function dark() { return root.dataset.theme ? root.dataset.theme === 'dark' : device.matches; }
  function label() { button.setAttribute('aria-label', dark() ? 'Switch to the light theme' : 'Switch to the dark theme'); }
  button.addEventListener('click', function () {
    root.dataset.theme = dark() ? 'light' : 'dark';
    try { localStorage.setItem('looprail-theme', root.dataset.theme); } catch (e) { /* the choice lasts until the page reloads */ }
    label();
  });
  device.addEventListener('change', label);
  label();
});
