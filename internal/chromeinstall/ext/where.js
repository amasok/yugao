'use strict';
// Tells the worker which pull request the page is of. It reads the URL only, nothing of the
// page's HTML, so it goes on when GitHub changes its screens (design-page.md 1 章).

(() => {
  const PR = /^\/([A-Za-z0-9][\w-]{0,99}\/[\w.-]{1,100})\/pull\/([1-9]\d{0,9})(?:\/|$)/;
  const DIFF = /^\/[^/]+\/[^/]+\/pull\/\d+\/(?:files|changes)\/?$/;

  const here = () => {
    const path = location.pathname, m = PR.exec(path);
    return m ? { type: 'where', repo: m[1], pr: Number(m[2]), diff: DIFF.test(path) } : { type: 'where' };
  };

  let told = '';
  const tell = () => {
    const w = here(), s = JSON.stringify(w);
    if (s === told) return;
    told = s;
    try {
      chrome.runtime.sendMessage(w).catch(() => {});
    } catch {
      // The extension was reloaded: the page has the new one when it is loaded again.
    }
  };
  const again = () => {
    told = '';
    tell();
  };

  tell();
  // GitHub moves between its screens without loading a page.
  globalThis.navigation?.addEventListener('currententrychange', tell);
  addEventListener('popstate', tell);
  addEventListener('pageshow', e => { if (e.persisted) again(); });
  addEventListener('visibilitychange', again); // a page made ready before it was opened, too
  chrome.runtime.onMessage.addListener((m, _, reply) => {
    if (m?.type === 'where?') reply(here());
  });
})();
