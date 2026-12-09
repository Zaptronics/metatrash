// A guided tour's page exists only in the browser tab that played it (Slate Viewer 0.83.0 keeps
// their addresses in sessionStorage). Reloading one, or coming back to it, asks the server, which
// has no such page: go to the space's home page instead, where a tour still running opens its step
// again and an ended one leaves the space as it is.
(function () {
  try {
    var home = document.querySelector('[data-tour-home]');
    if (!home) return;
    var pages = JSON.parse(sessionStorage.getItem('slate-viewer.tour-pages') || '[]');
    var decode = function (p) { try { return decodeURIComponent(p); } catch (e) { return p; } };
    var here = decode(location.pathname);
    for (var i = 0; i < pages.length; i++) {
      if (decode(String(pages[i])) === here) { location.replace(home.getAttribute('href')); return; }
    }
  } catch (e) { /* storage blocked: the page's own links still work */ }
})();
