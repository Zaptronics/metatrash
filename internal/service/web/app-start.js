// Runs before Slate Viewer's UI starts on the site (/app/).
//
// The saved theme, before anything paints; the Viewer keeps it up to date
// after. The same as the Viewer's index.html.
try {
  let pref = localStorage.getItem('slate-viewer.theme');
  // Your own theme (0.99.0) starts from Light, Dark or Paper: that one paints first.
  if (pref === 'custom') pref = (JSON.parse(localStorage.getItem('slate-viewer.custom-theme') || '{}') || {}).base;
  const dark = pref === 'dark' || (pref !== 'light' && pref !== 'paper' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = pref === 'paper' ? 'paper' : dark ? 'dark' : 'light';
} catch {}

// The editor (CodeMirror, inside Slate) adds its styles in <style> elements,
// which the page's CSP allows only with this page's nonce. Every <style>
// made from here on carries it.
(() => {
  const nonce = document.currentScript && document.currentScript.nonce;
  if (!nonce) return;
  const create = Document.prototype.createElement;
  Document.prototype.createElement = function (name, options) {
    const element = create.call(this, name, options);
    if (String(name).toLowerCase() === 'style') element.nonce = nonce;
    return element;
  };
})();

// The site's service worker (Core 0.123.0), so the browser offers to install
// the site as an app. It stores nothing; see sw.js. It sits at the top of the
// site, next to /assets/ where this script is.
(() => {
  const script = document.currentScript && document.currentScript.src;
  if (!script || !('serviceWorker' in navigator)) return;
  const base = new URL(script).pathname.replace(/\/assets\/app-start\.js$/, '');
  addEventListener('load', () => {
    navigator.serviceWorker.register(base + '/sw.js', { scope: base + '/' }).catch(() => {});
  });
})();
