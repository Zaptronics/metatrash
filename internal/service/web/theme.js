// The sign-in, app connection and provider return pages use the theme
// chosen in the site app (/app/), which keeps it in localStorage on this
// origin. Runs in <head>, before anything paints. No saved choice (or
// "system"): the system's light or dark setting. The same rule as
// app-start.js and the Viewer's index.html.
try {
  let pref = localStorage.getItem('slate-viewer.theme');
  // Your own theme (0.99.0) starts from Light, Dark or Paper: that one paints first.
  if (pref === 'custom') pref = (JSON.parse(localStorage.getItem('slate-viewer.custom-theme') || '{}') || {}).base;
  const dark = pref === 'dark' || (pref !== 'light' && pref !== 'paper' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = pref === 'paper' ? 'paper' : dark ? 'dark' : 'light';
} catch {}
