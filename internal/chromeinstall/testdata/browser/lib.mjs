// Runs the extension in Chrome for Testing, in a profile of its own made in a temporary
// folder: the user's Chrome, home and yugao are not touched. GitHub's pages are made up here
// (page) and nothing goes out to the network.
//
// The browser is the one `npx playwright-core install chromium` gets, or YUGAO_CHROME_PATH.
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { check, CSP, diffPage, FILES, hashOf } from './github.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
export const EXT = path.join(here, '..', '..', 'ext');
const NAME = 'io.github.amasok.yugao';
const ID = 'kenmfoaljighnhompkombfdpdehhbcfl';

// No case waits for a fixed time (TestBrowserWaits): it waits for what tells that something is
// over; it moves the clock on where the time itself is the rule (clock.js); and that nothing
// happens it sees by sending something after it on the same way, which comes.

// within gives up on p after ms (undefined). It is the limit of a wait, not a wait.
export function within(ms, p) {
  let t;
  return Promise.race([p, new Promise(r => { t = setTimeout(r, ms); })]).finally(() => clearTimeout(t));
}

// until waits for f to give something true (its last value when it does not). on(again) has
// again called when f may have another value, and gives what takes that back. Without on nothing
// tells (the icon's mark, Chrome's own state): f is looked at again and again.
export async function until(f, ms = 15000, on) {
  for (const end = Date.now() + ms; ;) {
    let off;
    const again = new Promise(r => { off = on?.(r); }); // before the look, not to miss one
    try {
      const v = await f(), left = end - Date.now();
      if (v || left <= 0) return v;
      await within(on ? left : Math.min(50, left), again);
    } finally {
      off?.();
    }
  }
}

// seen is, for the page or the worker it is evaluated in, a promise of whether expr comes true
// there in ms. It is looked at when the page (or its size) or what the worker keeps changes; and
// a few times a second, for what tells of no change (the text in a field, the focus).
const seen = (expr, ms) => `new Promise((ok, no) => {
  const real = globalThis.clock?.real ?? globalThis, end = performance.now() + ${ms};
  let off = () => {}, timer = 0;
  const look = () => {
    let v = false, wrong;
    try { v = !!(${expr}); } catch (e) { wrong = e; }
    if (!v && performance.now() < end) return;
    off();
    real.clearInterval(timer);
    if (wrong) no(wrong);
    else ok(v);
  };
  if (globalThis.document) {
    const o = new MutationObserver(look);
    o.observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
    addEventListener('resize', look);
    off = () => { o.disconnect(); removeEventListener('resize', look); };
  } else {
    chrome.storage.session.onChanged.addListener(look);
    off = () => chrome.storage.session.onChanged.removeListener(look);
  }
  timer = real.setInterval(look, 100);
  look();
})`;

// when is seen in a page that may be loaded again meanwhile (run evaluates in it).
const when = (run, expr, ms = 15000) => {
  const end = Date.now() + ms;
  return until(() => within(end - Date.now() + 1000, run(seen(expr, Math.max(0, end - Date.now())))).catch(e => {
    if (/context|collected|navigat|closed|detached/i.test(e.message)) return false;
    throw e;
  }), ms);
};
const says = (sel, words) => `(document.querySelector(${JSON.stringify(sel)})?.innerText ?? '').includes(${JSON.stringify(words)})`;
const valued = text => `document.querySelector('textarea')?.value === ${JSON.stringify(text)}`;
// looked is when a page of the extension's has drawn what the worker knows now.
const LOOKED = '(async () => { let n; do { const done = look(); n = looking; await done; } while (n !== looking); })()';
// STILL: the frame is as high as what is in it, the words of the talk too. Until the worker and github.js have passed its
// height on, its lower part is cut off, and the lines under it are still to move.
const STILL = `!talk?.reading && innerHeight === Math.min(1600, Math.max(40, Math.ceil(document.getElementById('main').getBoundingClientRect().height)))`;
// PAINTED: the browser drew what is in the page now.
const PAINTED = 'document.fonts.ready.then(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r()))))';
// heard: what the page asked the worker before this has come to it.
const HEARD = `ask({ type: 'draft', repo: 'acme/tasknote', pr: 42, thread: '' }).then(() => {})`;

const page = (url, files) => /\/pull\/\d+\/(files|changes)$/.test(new URL(url).pathname) ? diffPage(url, files) : `<!doctype html><html lang="ja"><head><meta charset="utf-8"><title>${path.basename(new URL(url).pathname)}</title></head>
<body style="font:14px sans-serif;margin:24px"><h1>GitHub のページ (略図)</h1><p>${new URL(url).pathname}</p></body></html>`;

export function tempDir() {
  return fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), 'ygc-'));
}

// putNative has Chrome start script for the extension, in the profile dir only.
export function putNative(dir, script) {
  const at = path.join(dir, 'NativeMessagingHosts');
  fs.mkdirSync(at, { recursive: true, mode: 0o700 });
  fs.writeFileSync(path.join(at, `${NAME}.json`), JSON.stringify({ name: NAME, description: 'yugao chrome host', path: script,
    type: 'stdio', allowed_origins: [`chrome-extension://${ID}/`] }), { mode: 0o600 });
}

const CLOCK = fs.readFileSync(path.join(here, 'clock.js'), 'utf8');

// withClock is a copy of the extension with clock.js before its own scripts, and nothing else
// of it changed.
function withClock(ext) {
  const to = tempDir(), at = path.join(to, 'manifest.json');
  fs.cpSync(ext, to, { recursive: true });
  const m = JSON.parse(fs.readFileSync(at, 'utf8'));
  m.content_scripts[0].js.unshift('clock.js');
  fs.writeFileSync(path.join(to, 'clocked.js'), `importScripts('clock.js', '${m.background.service_worker}');\n`);
  m.background.service_worker = 'clocked.js';
  fs.writeFileSync(path.join(to, 'clock.js'), CLOCK);
  fs.writeFileSync(at, JSON.stringify(m));
  return to;
}

// launch starts the browser with the extension in the folder ext.
// files is the diff GitHub's page shows. clock: the worker, github.js and the frames go by a
// clock the test moves on (clock in each).
export async function launch({ dir = tempDir(), ext = EXT, dark = false, lang = 'ja', native, files, clock = false } = {}) {
  if (clock && !fs.existsSync(path.join(ext, 'clock.js'))) ext = withClock(ext); // or the ext of a browser before
  if (native) putNative(dir, native);
  const home = path.join(dir, 'home');
  fs.mkdirSync(home, { recursive: true });
  const env = { HOME: home, TMPDIR: os.tmpdir(), PATH: '/usr/bin:/bin', LANG: 'en_US.UTF-8', LANGUAGE: lang };
  const context = await chromium.launchPersistentContext(path.join(dir), {
    executablePath: process.env.YUGAO_CHROME_PATH || undefined, channel: process.env.YUGAO_CHROME_PATH ? undefined : 'chromium',
    headless: true, env, viewport: null, colorScheme: dark ? 'dark' : 'light',
    ignoreDefaultArgs: ['--disable-extensions'],
    args: [`--disable-extensions-except=${ext}`, `--load-extension=${ext}`, '--enable-unsafe-extension-debugging', `--lang=${lang}`,
      '--window-size=1440,900', ...(dark ? ['--force-dark-mode'] : [])],
  });
  // macOS: Chrome takes the system's language, in the frames as in the panel (Panel.start).
  await context.addInitScript(lang => { if (globalThis.chrome?.i18n) chrome.i18n.getUILanguage = () => lang; }, lang);
  if (clock) await context.addInitScript(`if (location.protocol === 'chrome-extension:') { ${CLOCK} }`);
  // The extension's own files, in the frames, are not of the network.
  await context.route(u => u.protocol !== 'chrome-extension:', r => r.request().url().startsWith('https://github.com/')
    ? r.fulfill({ headers: { 'content-type': 'text/html; charset=utf-8', 'content-security-policy': CSP }, body: page(r.request().url(), files) }) : r.abort());
  const worker = context.serviceWorkers()[0] ?? await context.waitForEvent('serviceworker');
  const said = []; // what the extension and the pages wrote in their consoles
  worker.on('console', m => said.push(m.text()));
  const cdp = await context.browser().newBrowserCDPSession();
  await cdp.send('Target.setDiscoverTargets', { discover: true });

  const go = async (p, url) => { await p.goto(url, { waitUntil: 'load' }); return p; };
  const openPage = async url => go(await context.newPage(), url);
  const badge = async p => worker.evaluate(async url => {
    // The tabs' URLs are not the extension's to see: ask each page where it is.
    for (const t of await chrome.tabs.query({})) {
      const w = await chrome.tabs.sendMessage(t.id, { type: 'where?' }).catch(() => null);
      if (w?.repo && url.startsWith(`https://github.com/${w.repo}/pull/${w.pr}`)) return [await chrome.action.getBadgeText({ tabId: t.id }), await chrome.action.getTitle({ tabId: t.id })];
    }
    return null;
  }, p.url());

  // openPanel presses the icon in the tab of p and gives the side panel.
  const openPanel = async p => {
    // The worker has just started: the icon opens the panel from when it has said so.
    await until(() => worker.evaluate(async () => (await chrome.sidePanel.getPanelBehavior()).openPanelOnActionClick));
    await p.bringToFront();
    const targets = async filter => (await cdp.send('Target.getTargets', filter && { filter })).targetInfos;
    const old = new Set((await targets()).map(t => t.targetId));
    const tab = (await targets([{ type: 'tab' }])).find(t => t.url === p.url());
    await cdp.send('Extensions.triggerAction', { id: ID, targetId: tab.targetId });
    const t = await until(async () => (await targets()).find(t => /\/panel\.html$/.test(t.url) && !old.has(t.targetId)), 15000, again => {
      for (const e of ['Target.targetCreated', 'Target.targetInfoChanged']) cdp.on(e, again);
      return () => { for (const e of ['Target.targetCreated', 'Target.targetInfoChanged']) cdp.off(e, again); };
    });
    if (!t) throw new Error('the panel did not open');
    const panel = new Panel(cdp, t.targetId, said);
    await panel.start(dark, lang);
    return panel;
  };
  // frames are the frames under the lines of p; frame waits for the one with words in it.
  const frames = p => p.frames().filter(f => /\/frame\.html/.test(f.url()));
  const texts = p => Promise.all(frames(p).map(f => f.evaluate(() => document.body.innerText).catch(() => '')));
  const frame = async (p, words, ms = 15000) => {
    const f = await until(async () => {
      const got = frames(p)[(await texts(p)).findIndex(t => t.includes(words))];
      return got ?? null;
    }, ms, again => {
      const off = onFrames(p, again);
      for (const f of frames(p)) f.evaluate(seen(says('body', words), ms)).then(ok => { if (ok) again(); }, () => {});
      return off;
    });
    if (!f) throw new Error(`no frame with ${words}: ${JSON.stringify(await texts(p))}`);
    return new Frame(f, e => reach(p, e));
  };
  // onFrames calls f when a frame comes to p, goes, or is at another address.
  const onFrames = (p, f) => {
    for (const e of ['frameattached', 'framenavigated', 'framedetached']) p.on(e, f);
    return () => { for (const e of ['frameattached', 'framenavigated', 'framedetached']) p.off(e, f); };
  };
  // changing is until for what is in the page p: looked at again when a frame comes or goes, or
  // the page's own elements change.
  const changing = (p, f, ms) => until(f, ms, again => {
    p.evaluate(() => new Promise(r => {
      const o = new MutationObserver(() => { o.disconnect(); r(); });
      o.observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
    })).then(again, () => {});
    return onFrames(p, again);
  });
  // inPage evaluates in p's world of the extension's own, where github.js runs.
  const inPage = async (p, expression) => {
    const session = await context.newCDPSession(p), worlds = [];
    try {
      session.on('Runtime.executionContextCreated', e => worlds.push(e.context));
      await session.send('Runtime.enable');
      for (const { id, auxData } of worlds) {
        if (auxData?.type !== 'isolated') continue;
        // The world of a frame may be gone already: it is not p's own.
        const has = await session.send('Runtime.evaluate', { contextId: id, expression: '!!globalThis.yugaoHere', returnByValue: true }).catch(() => null);
        if (!has?.result.value) continue;
        const r = await session.send('Runtime.evaluate', { contextId: id, expression, awaitPromise: true, returnByValue: true });
        if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
        return r.result.value;
      }
      throw new Error('the extension is not in the page');
    } finally {
      await session.detach().catch(() => {});
    }
  };
  // settle is when everything github.js in p, the worker and the host began is over, and what it
  // would begin in the next ms too (with clock). Questions go after it on each way it takes, page
  // to worker, worker to host, and back, and are answered in their order.
  const settle = async (p, ms = 0, step = 500) => {
    // Its scripts come together, a moment after the page is loaded.
    if (!await inPage(p, seen(`typeof say === 'function'`, 15000))) throw new Error('github.js did not come');
    const asked = () => inPage(p, `chrome.runtime.sendMessage({ ...yugaoHere(), type: 'ticket', id: '' }).then(() => {})`);
    const turn = async () => {
      await asked();
      await worker.evaluate(async () => {
        await syncing;
        await checking;
        await call('hello', {}).catch(() => {}); // no host: nothing is on its way
      });
      await asked();
    };
    await turn();
    for (let left = ms; left > 0; left -= step) {
      await inPage(p, `clock.ahead(${Math.min(left, step)})`);
      await turn();
    }
    await turn();
  };
  // working waits for expr to be true in the worker.
  const working = (expr, ms) => when(e => worker.evaluate(e), expr, ms);
  // stopWorker stops the worker as Chrome does one that is not used. Chrome tells of it by ending
  // the host the worker had (the target stays).
  const stopWorker = async host => {
    const { conn } = host, { targetInfos } = await cdp.send('Target.getTargets');
    await cdp.send('Target.closeTarget', { targetId: targetInfos.find(t => t.type === 'service_worker').targetId });
    if (!await host.until(() => conn.destroyed)) throw new Error('the worker did not stop');
  };
  // tabOf is the id of p's tab, which github.js in it tells by asking.
  const tabOf = async p => {
    await worker.evaluate(() => {
      globalThis.tabAsked ??= chrome.runtime.onMessage.addListener((m, s, reply) => { if (m?.type === 'the test: tab?') reply(s.tab.id); }) ?? true;
    });
    return inPage(p, `chrome.runtime.sendMessage({ type: 'the test: tab?' })`);
  };
  // inSight: a part of the frame is in the window. Chrome does not lay out the others, and they
  // tell of no height before they are scrolled to.
  const inSight = async (p, f) => {
    const b = await (await f.frameElement()).boundingBox();
    return !!b && b.y < await p.evaluate(() => innerHeight) && b.y + b.height > 0;
  };
  // placed is when the talks on the lines of p have their frames (but those found not to be of
  // the line), those in sight as high as they are to be: the lines do not move any more by
  // themselves.
  const placed = async p => {
    if (!await inPage(p, seen(`typeof say === 'function'`, 15000))) throw new Error('github.js did not come');
    const tab = await tabOf(p);
    // Told in three places (the worker, the page, the frames): looked at again and again.
    let left;
    const ok = await until(async () => {
      left = await worker.evaluate(id => {
        const t = kept.tabs[id], pr = t?.diff && prs.get(prKey(t.repo, t.pr));
        if (t && !t.diff || !visible || pr?.view?.error) return [];
        if (!pr?.view?.talks) return null;
        const there = new Set(Object.values(kept.frames).filter(f => f.tab === id).map(f => f.id));
        return lineTalks(pr).filter(x => !there.has(x.thread) && !t.unfit?.includes(x.thread)).map(x => `diff-${x.hash}${x.side}${x.line}`);
      }, tab);
      left &&= await p.evaluate(marks => marks.filter(m => document.getElementById(m) || document.querySelector(`[data-line-anchor="${m}"]`)), left);
      return left && !left.length && (await Promise.all(frames(p).map(async f => await f.evaluate(STILL) || !await inSight(p, f)).map(x => x.catch(() => false)))).every(Boolean);
    });
    if (!ok) throw new Error(`the frames are not there yet: ${JSON.stringify([left, await Promise.all(frames(p).map(f => f.evaluate('[innerHeight, document.getElementById("main").getBoundingClientRect().height, document.body.innerText]').catch(String)))])}`);
  };
  // drawn is when p shows what the worker knows now, words and all, and the browser drew it.
  const drawn = async p => {
    await settle(p);
    await Promise.all(frames(p).map(f => new Frame(f).drawn()));
    await placed(p);
    await p.evaluate(PAINTED);
  };
  // reach has e, of p or of a frame in it, in sight and at the place where it stays.
  const reach = async (p, e) => {
    for (let y = NaN, now; ; y = now) {
      await e.scrollIntoViewIfNeeded({ timeout: 5000 });
      now = await p.evaluate(() => scrollY);
      if (now === y) return;
      await placed(p); // frames that came in sight get their height now
      now = await p.evaluate(() => scrollY);
    }
  };
  // point has the pointer on the line's code (a selector of its cell), and gives where the
  // flower is; flower presses it.
  const point = async (p, sel) => {
    const cell = p.locator(sel).first();
    await cell.scrollIntoViewIfNeeded();
    return until(async () => {
      const b = await cell.boundingBox();
      await p.mouse.move(5, 5);
      await p.mouse.move(b.x + b.width / 2, b.y + 5);
      return p.evaluate(() => {
        const r = document.getElementById('yugao-ask')?.getBoundingClientRect();
        return r && { x: r.x + r.width / 2, y: r.y + r.height / 2 };
      });
    });
  };
  // bare is whether the pointer on the line's code brings no flower: looked at once github.js,
  // which listened first, has heard of the pointer there.
  const bare = async (p, sel) => {
    if (!await inPage(p, seen(`typeof say === 'function'`, 15000))) throw new Error('github.js did not come');
    const cell = p.locator(sel).first();
    await cell.scrollIntoViewIfNeeded();
    const b = await cell.boundingBox();
    await p.mouse.move(5, 5);
    await cell.evaluate(e => document.addEventListener('mouseover', o => { e.overSeen ||= e.contains(o.target); }, { capture: true }));
    await p.mouse.move(b.x + b.width / 2, b.y + 5);
    if (!await cell.evaluate(e => e.overSeen)) throw new Error(`the pointer is not on ${sel}`);
    return p.evaluate(() => !document.getElementById('yugao-ask'));
  };
  const flower = async (p, sel) => {
    await reach(p, p.locator(sel).first()); // a line that moves away from under the pointer loses it
    const at = await point(p, sel);
    if (!at) throw new Error(`no flower on ${sel}`);
    await p.mouse.click(at.x, at.y);
  };
  const close = async () => {
    await context.close();
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
    if (clock) fs.rmSync(ext, { recursive: true, force: true });
  };
  return { context, worker, cdp, said, go, openPage, openPanel, badge, frames, texts, frame, changing, inPage, settle, placed, drawn, working, stopWorker, point, bare, flower, close, dir, ext };
}

// Frame is a frame under a line, read and used as the panel is.
class Frame {
  // reach waits for an element to be in sight, at the place where it stays.
  constructor(f, reach) { Object.assign(this, { f, reach }); }
  eval(expression) { return this.f.evaluate(expression); }
  text(sel = 'body') { return this.eval(`document.querySelector(${JSON.stringify(sel)})?.innerText ?? ''`); }
  when(expr, ms) { return when(e => this.eval(e), expr, ms); }
  has(words, sel = 'body') { return this.when(says(sel, words)); }
  valued(text) { return this.when(valued(text)); }
  looked() { return this.eval(LOOKED); }
  heard() { return this.eval(HEARD); }
  // drawn is looked, with the words of the talk read.
  async drawn() {
    await this.looked();
    if (!await this.when('!talk?.reading')) throw new Error('the talk is not read');
  }
  // click presses the first of sel with words in it, once it is not cut off by the frame's edge, and
  // no frame above moves it any more.
  async click(sel, words = '') {
    const e = this.f.locator(`${sel}:visible`, { hasText: words }).first();
    await e.waitFor({ timeout: 5000 });
    await this.reach(e);
    return e.click({ timeout: 5000 });
  }
  // type writes in the field, once it is there: keys for one that is hidden are lost.
  async type(text) {
    if (!await this.when(`!!document.querySelector('textarea')?.offsetParent`)) throw new Error(`no field: ${await this.text()}`);
    return this.f.locator('textarea').pressSequentially(text, { timeout: 5000 });
  }
  press(key) { return this.f.locator('textarea').press(key, { timeout: 5000 }); }
  value() { return this.f.locator('textarea').inputValue({ timeout: 5000 }); }
}

// Panel is the side panel, which Playwright does not give as a page.
class Panel {
  constructor(cdp, target, said) { Object.assign(this, { cdp, target, said, id: 0, waiting: new Map() }); }

  async start(dark, lang) {
    this.session = (await this.cdp.send('Target.attachToTarget', { targetId: this.target, flatten: false })).sessionId;
    this.cdp.on('Target.receivedMessageFromTarget', e => {
      if (e.sessionId !== this.session) return;
      const m = JSON.parse(e.message);
      if (m.method === 'Runtime.consoleAPICalled') this.said.push(JSON.stringify(m.params.args));
      if (m.method === 'Runtime.exceptionThrown') this.said.push(`exception: ${JSON.stringify(m.params.exceptionDetails)}`);
      this.waiting.get(m.id)?.(m);
      this.waiting.delete(m.id);
    });
    await this.send('Runtime.enable');
    await this.send('Page.enable');
    await this.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' }] });
    if (!(await this.eval('chrome.i18n.getUILanguage()')).startsWith(lang)) { // macOS: Chrome takes the system's language
      await this.send('Page.addScriptToEvaluateOnNewDocument', { source: `chrome.i18n.getUILanguage = () => '${lang}';` });
      await this.send('Page.reload');
      await this.when(`document.documentElement.lang === '${lang}'`);
    }
  }

  send(method, params = {}) {
    const id = ++this.id;
    return new Promise((ok, no) => {
      this.waiting.set(id, m => m.error ? no(new Error(`${method}: ${m.error.message}`)) : ok(m.result));
      this.cdp.send('Target.sendMessageToTarget', { sessionId: this.session, message: JSON.stringify({ id, method, params }) }).catch(no);
    });
  }

  async eval(expression) {
    const r = await this.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
    return r.result.value;
  }

  text(sel = 'body') { return this.eval(`document.querySelector(${JSON.stringify(sel)})?.innerText ?? ''`); }
  when(expr, ms) { return when(e => this.eval(e), expr, ms); }
  has(words, sel = 'body') { return this.when(says(sel, words)); }
  valued(text) { return this.when(valued(text)); }
  looked() { return this.eval(LOOKED); }
  heard() { return this.eval(HEARD); }
  // drawn is looked, with the words of the talk that is open read.
  async drawn() {
    await this.looked();
    if (!await this.when('!open?.reading')) throw new Error('the talk is not read');
  }
  // click presses the first of sel with words in it.
  async click(sel, words = '') {
    // Pressed as it is found: the list may be drawn again right after.
    const f = `[...document.querySelectorAll(${JSON.stringify(sel)})].find(e => e.innerText.includes(${JSON.stringify(words)}) && !e.hidden)`;
    if (!await this.when(`(e => e && (e.click(), true))(${f})`)) throw new Error(`no ${sel} with ${words}`);
  }
  async type(text) {
    await this.eval(`document.querySelector('textarea').focus()`);
    await this.send('Input.insertText', { text });
  }
  value() { return this.eval(`document.querySelector('textarea')?.value`); }
  // press is a key of the keyboard, to what has the focus.
  async press(key) {
    const code = { ArrowDown: 40, ArrowUp: 38, Enter: 13, Escape: 27, Tab: 9 }[key];
    for (const type of ['rawKeyDown', 'keyUp']) await this.send('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: code });
  }
  setValue(text) {
    return this.eval(`{ const t = document.querySelector('textarea'); t.value = ${JSON.stringify(text)}; t.dispatchEvent(new Event('input')); }`);
  }
  // size is that of the pictures, which have a dot of one pixel in the last corner (DOT).
  async size(width, height) {
    await this.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 2, mobile: false });
    await this.eval(`{ const dot = document.createElement('i'); dot.style.cssText = 'position:fixed;right:0;bottom:0;width:1px;height:1px;background:rgb(${DOT})'; document.body.append(dot); }`);
  }
  // shot is right when the dot is there: Chrome tells no one when the surface it draws on has the
  // new size, and until then a picture is of the old one, side by side.
  async shot(file) {
    await this.eval(PAINTED);
    const data = await until(async () => {
      const { data } = await this.send('Page.captureScreenshot', { format: 'png' });
      return await this.eval(`(async () => {
        const b = await createImageBitmap(new Blob([Uint8Array.from(atob('${data}'), c => c.charCodeAt(0))])), c = new OffscreenCanvas(1, 1).getContext('2d');
        c.drawImage(b, 1 - b.width, 1 - b.height);
        return String([...c.getImageData(0, 0, 1, 1).data].slice(0, 3)) === '${DOT}';
      })()`) && data;
    });
    if (!data) throw new Error('no picture of the whole panel');
    fs.writeFileSync(file, Buffer.from(data, 'base64'));
  }
}
const DOT = '254,0,253';

// ---- A host played by the test -------------------------------------------------------------

// FakeHost answers the extension in the place of yugao: Chrome starts host.mjs, which passes
// every message through to here. prs are the pull requests it knows, by owner/name#number.
export class FakeHost {
  constructor() {
    this.prs = {};
    this.heard = []; // every request, in order
    this.starts = 0;
    this.taking = new Set(); // the requests being answered
    this.ears = new Set();
    this.match = true;
    this.up = true;
    this.files = FILES; // the diff here
    this.dir = tempDir();
    this.sock = path.join(this.dir, 's');
    this.script = path.join(this.dir, 'host');
    fs.writeFileSync(this.script, `#!/bin/sh\nexec '${process.execPath}' '${path.join(here, 'host.mjs')}' '${this.sock}'\n`, { mode: 0o700 });
  }

  async start() {
    this.server = net.createServer(c => {
      this.starts++;
      this.told();
      if (!this.up) return c.destroy();
      this.conn = c;
      c.on('error', () => {}).on('close', () => this.told());
      let rest = '';
      c.setEncoding('utf8').on('data', d => {
        const lines = (rest + d).split('\n');
        rest = lines.pop();
        for (const l of lines) {
          const t = this.take(c, JSON.parse(l)).finally(() => this.taking.delete(t));
          this.taking.add(t);
        }
      });
    });
    await new Promise(r => this.server.listen(this.sock, r));
    return this;
  }

  async take(c, q) {
    this.heard.push(q);
    this.told();
    if (this.held && q.cmd === this.held.cmd) await this.held.go;
    const a = await this.answer(q);
    if (a && !c.destroyed) c.write(`${JSON.stringify({ id: q.id, ...a })}\n`);
  }

  told() { for (const ear of [...this.ears]) ear(); }
  // until waits for f, of what the host heard, or how often it was started and whether it is still
  // connected.
  until(f, ms) {
    return until(f, ms, again => {
      this.ears.add(again);
      return () => this.ears.delete(again);
    });
  }
  // hold keeps the requests cmd waiting, until what it gives is called: that is over when they
  // are answered.
  hold(cmd) {
    let go;
    this.held = { cmd, go: new Promise(r => { go = r; }) };
    return async () => {
      this.held = null;
      go();
      await Promise.all(this.taking);
    };
  }

  // answer may be replaced by a test (hook): undefined falls through, null answers nothing.
  async answer(q) {
    const own = await this.hook?.(q);
    if (own !== undefined) return own;
    if (q.cmd === 'hello') return { result: { version: 'x', match: this.match } };
    if (q.cmd === 'watch') return { result: { watching: q.prs.length } };
    const pr = this.prs[`${q.repo}#${q.pr}`];
    if (!pr) return { error: 'no_change' };
    if (typeof pr === 'string') return { error: pr };
    if (q.cmd === 'talks') return { result: talksOf(pr) };
    const v = versionOf(pr);
    if (q.cmd === 'check') return { result: { places: q.places.map(p => check(this.files, p)).map(c => c.refused ? c : { ...c, head_oid: v.head_oid }) } };
    if (q.cmd === 'files') return { result: { ...v, files: this.files.map(([path, rows, more]) => listed(path, rows, more)), ...pr.listed } };
    if (q.cmd === 'lines') {
      if (q.base_oid !== v.base_oid || q.head_oid !== v.head_oid) return { error: 'moved' };
      const file = this.files.find(([path]) => hashOf(path) === q.hash);
      if (!file) return { error: 'path' };
      const all = file[1].filter(([k]) => '@ -+'.includes(k)), to = q.from + (this.page ?? 2000);
      return { result: { ...v, hash: q.hash, from: q.from, ...(to < all.length && { next: to }), lines: all.slice(q.from, to).map(lineOf) } };
    }
    const sent = Object.entries(pr.items).find(([, items]) => items.some(x => x.mark && x.mark === q.mark));
    if (q.cmd === 'ask') {
      // The panel's form: no lines of a page, and the version of the diff the line was chosen in.
      const at = q.base_oid === undefined ? check(this.files, q.place) : chosen(this.files, q, v);
      if (at.refused) return { error: at.refused };
      if (v.head_oid !== q.head_oid) return { error: 'moved' };
      const thread = sent?.[0] ?? `th_new${++words}`;
      pr.places[thread] ??= { path: at.path, line: q.place.line, side: q.place.side, hash: q.place.hash, local: true };
      return { result: { thread, message: this.say(q.repo, q.pr, thread, 'user:chrome', q.body, q.mark) } };
    }
    const items = pr.items[q.thread ?? ''] ?? [];
    if (q.cmd === 'read') {
      const i = q.after ? items.findIndex(x => x.id === q.after) : -1;
      return q.after && i < 0 ? { error: 'no_item' } : { result: { items: items.slice(i + 1) } };
    }
    if (q.cmd === 'say') {
      const id = this.say(q.repo, q.pr, q.thread, 'user:chrome', q.body, q.mark);
      return { result: { thread: q.thread, message: id } };
    }
    if (q.cmd === 'sent') return { result: sent ? { sent: true, thread: sent[0], message: sent[1].find(x => x.mark === q.mark).id } : { sent: false } };
    return { error: 'bad_request' };
  }

  // say writes a word in the records; changed tells the extension.
  say(repo, pr, thread, author, body, mark) {
    const items = this.prs[`${repo}#${pr}`].items[thread] ??= [];
    const was = mark && items.find(x => x.mark === mark);
    if (was) return was.id;
    items.push(word(author, body, 0, { mark }));
    return items.at(-1).id;
  }
  changed(repo, pr) { this.conn.write(`${JSON.stringify({ event: 'changed', repo, pr })}\n`); }
  cut() { this.conn?.destroy(); }
  of(cmd) { return this.heard.filter(q => q.cmd === cmd); }
  close() {
    this.cut();
    this.server.close();
    fs.rmSync(this.dir, { recursive: true, force: true });
  }
}

let words = 0;
export function word(author, body, minutesAgo = 0, more = {}) {
  return { id: `msg_${++words}`, kind: 'say', author, author_kind: author.split(':')[0], body, at: new Date(Date.now() - minutesAgo * 60000).toISOString(), ...more };
}

// versionOf is the version of pr's diff here (base, head: set by a test that moves it on).
const versionOf = pr => ({ base_oid: pr.base ?? 'b'.repeat(40), head_oid: pr.head ?? 'c'.repeat(40) });

// listed is a file of the diff as the host's files gives it (more: what a test says of it).
const listed = (path, rows, more) => ({ hash: hashOf(path), path, status: 'modified', additions: rows.filter(([k]) => k === '+').length,
  deletions: rows.filter(([k]) => k === '-').length, lines: rows.some(([k]) => k === '@'), ...more });

// lineOf is a row of the diff as the host's lines gives it. A text over 4 KiB is cut.
const lineOf = ([k, old, now, text]) => k === '@' ? { hunk: text }
  : { ...(k !== '+' && { old }), ...(k !== '-' && { new: now }), text: text.slice(0, 4096), ...(text.length > 4096 && { cut: true }) };

// chosen is the host's comparison of a line chosen in the panel: by the version, not by lines.
function chosen(files, q, v) {
  if (q.place.rows !== undefined) return { refused: 'bad_request' };
  if (q.base_oid !== v.base_oid || q.head_oid !== v.head_oid) return { refused: 'moved' };
  const file = files.find(([path]) => hashOf(path) === q.place.hash), left = q.place.side === 'L';
  if (!file) return { refused: 'path' };
  return file[1].some(([k, old, now]) => (k === ' ' || k === (left ? '-' : '+')) && (left ? old : now) === q.place.line) ? { path: file[0] } : { refused: 'outside' };
}

// talksOf is the list of pr ({theirs, read_only, watch, places: {thread: where it is}, items}),
// as the host makes it.
function talksOf(pr) {
  const talk = (thread, items) => {
    const last = items.at(-1), waiting = last.author_kind === 'user', answer = items.findLast(x => x.author_kind === 'agent');
    return { ...(thread && { thread }), state: waiting ? 'awaiting_agent' : 'open', ...(waiting && { waiting, waiting_since: last.at }), items: items.length,
      last: last.id, ...(answer && { last_answer: answer.id }), first: items[0].body.replaceAll('\n', ' ').slice(0, 120), ...pr.places[thread] };
  };
  const all = Object.entries(pr.items).filter(([, items]) => items.length);
  const whole = all.find(([t]) => t === '');
  return { theirs: !!pr.theirs, read_only: !!pr.read_only, ...versionOf(pr), watch: pr.watch ?? { state: 'watching', names: ['agent:mcp:claude-code'] },
    talks: all.filter(([t]) => t).map(([t, items]) => talk(t, items)), ...(whole && { whole: talk('', whole[1]) }) };
}
