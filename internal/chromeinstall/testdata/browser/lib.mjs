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
import { check, CSP, diffPage, FILES } from './github.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
export const EXT = path.join(here, '..', '..', 'ext');
const NAME = 'io.github.amasok.yugao';
const ID = 'kenmfoaljighnhompkombfdpdehhbcfl';

export const sleep = ms => new Promise(r => setTimeout(r, ms));

// until waits for f to give something true (its last value when it does not).
export async function until(f, ms = 15000) {
  for (const end = Date.now() + ms; ;) {
    const v = await f();
    if (v || Date.now() > end) return v;
    await sleep(50);
  }
}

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

// launch starts the browser with the extension in the folder ext.
// files is the diff GitHub's page shows.
export async function launch({ dir = tempDir(), ext = EXT, dark = false, lang = 'ja', native, files } = {}) {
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
  // The extension's own files, in the frames, are not of the network.
  await context.route(u => u.protocol !== 'chrome-extension:', r => r.request().url().startsWith('https://github.com/')
    ? r.fulfill({ headers: { 'content-type': 'text/html; charset=utf-8', 'content-security-policy': CSP }, body: page(r.request().url(), files) }) : r.abort());
  const worker = context.serviceWorkers()[0] ?? await context.waitForEvent('serviceworker');
  const said = []; // what the extension and the pages wrote in their consoles
  worker.on('console', m => said.push(m.text()));
  const cdp = await context.browser().newBrowserCDPSession();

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
    const t = await until(async () => (await targets()).find(t => /\/panel\.html$/.test(t.url) && !old.has(t.targetId)));
    if (!t) throw new Error('the panel did not open');
    const panel = new Panel(cdp, t.targetId, said);
    await panel.start(dark, lang);
    return panel;
  };
  // frames are the frames under the lines of p; frame waits for the one with words in it.
  const frames = p => p.frames().filter(f => /\/frame\.html/.test(f.url()));
  const texts = p => Promise.all(frames(p).map(f => f.evaluate(() => document.body.innerText).catch(() => '')));
  const frame = async (p, words, ms) => {
    const f = await until(async () => frames(p)[(await texts(p)).findIndex(t => t.includes(words))], ms);
    if (!f) throw new Error(`no frame with ${words}: ${JSON.stringify(await texts(p))}`);
    return new Frame(f);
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
    }, 3000);
  };
  const flower = async (p, sel) => {
    const at = await point(p, sel);
    if (!at) throw new Error(`no flower on ${sel}`);
    await p.mouse.click(at.x, at.y);
  };
  const close = async () => {
    await context.close();
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  };
  return { context, worker, cdp, said, go, openPage, openPanel, badge, frames, texts, frame, point, flower, close, dir };
}

// Frame is a frame under a line, read and used as the panel is.
class Frame {
  constructor(f) { this.f = f; }
  eval(expression) { return this.f.evaluate(expression); }
  text(sel = 'body') { return this.eval(`document.querySelector(${JSON.stringify(sel)})?.innerText ?? ''`); }
  has(words, sel) { return until(async () => (await this.text(sel).catch(() => '')).includes(words)); }
  click(sel, words = '') { return this.f.locator(`${sel}:visible`, { hasText: words }).first().click({ timeout: 5000 }); }
  type(text) { return this.f.locator('textarea').pressSequentially(text, { timeout: 5000 }); }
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
      await until(() => this.eval(`document.documentElement.lang === '${lang}'`).catch(() => false));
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
  has(words, sel) { return until(async () => (await this.text(sel)).includes(words)); }
  // click presses the first of sel with words in it.
  async click(sel, words = '') {
    const f = `[...document.querySelectorAll(${JSON.stringify(sel)})].find(e => e.innerText.includes(${JSON.stringify(words)}) && !e.hidden)`;
    if (!await until(() => this.eval(`!!${f}`), 5000)) throw new Error(`no ${sel} with ${words}`);
    await this.eval(`${f}.click()`);
  }
  async type(text) {
    await this.eval(`document.querySelector('textarea').focus()`);
    await this.send('Input.insertText', { text });
  }
  value() { return this.eval(`document.querySelector('textarea')?.value`); }
  setValue(text) {
    return this.eval(`{ const t = document.querySelector('textarea'); t.value = ${JSON.stringify(text)}; t.dispatchEvent(new Event('input')); }`);
  }
  async shot(file, { width, height } = {}) {
    if (width) await this.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 2, mobile: false });
    await sleep(150);
    const { data } = await this.send('Page.captureScreenshot', { format: 'png' });
    fs.writeFileSync(file, Buffer.from(data, 'base64'));
  }
}

// ---- A host played by the test -------------------------------------------------------------

// FakeHost answers the extension in the place of yugao: Chrome starts host.mjs, which passes
// every message through to here. prs are the pull requests it knows, by owner/name#number.
export class FakeHost {
  constructor() {
    this.prs = {};
    this.heard = []; // every request, in order
    this.starts = 0;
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
      if (!this.up) return c.destroy();
      this.conn = c;
      c.on('error', () => {});
      let rest = '';
      c.setEncoding('utf8').on('data', d => {
        const lines = (rest + d).split('\n');
        rest = lines.pop();
        for (const l of lines) this.take(c, JSON.parse(l));
      });
    });
    await new Promise(r => this.server.listen(this.sock, r));
    return this;
  }

  async take(c, q) {
    this.heard.push(q);
    const a = await this.answer(q);
    if (a && !c.destroyed) c.write(`${JSON.stringify({ id: q.id, ...a })}\n`);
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
    if (q.cmd === 'check') return { result: { places: q.places.map(p => check(this.files, p)) } };
    const sent = Object.entries(pr.items).find(([, items]) => items.some(x => x.mark && x.mark === q.mark));
    if (q.cmd === 'ask') {
      const at = check(this.files, q.place);
      if (at.refused) return { error: at.refused };
      if (at.head_oid !== q.head_oid) return { error: 'moved' };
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
  return { theirs: !!pr.theirs, read_only: !!pr.read_only, watch: pr.watch ?? { state: 'watching', names: ['agent:mcp:claude-code'] },
    talks: all.filter(([t]) => t).map(([t, items]) => talk(t, items)), ...(whole && { whole: talk('', whole[1]) }) };
}
