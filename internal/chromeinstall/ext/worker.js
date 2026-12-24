'use strict';
// The one that speaks to `yugao chrome host` (design-bridge.md): which pull requests are open,
// what the host says of their talks, what the user is writing, and the icon's mark. The talks
// themselves are the store's alone; kept here are what was read last (in memory) and, in
// storage.session (memory too, gone with the browser), the drafts and which answers were shown.
//
// Nothing that comes in is logged: a question, an answer and a URL stay out of the console.

importScripts('words.js');

const HOST = 'io.github.amasok.yugao';
const WAITS = [1000, 5000, 30000, 30000, 30000]; // before connecting again; then it stops
const LIMITS = { call: 60000, linger: 10000, steady: 60000, watched: 8, draft: 256 << 10 };

// ---- What is kept -----------------------------------------------------------------------

// tabs: by tab id, {at, repo, pr, diff} (no repo: a page of GitHub's that is no pull request).
// seen: by pull request, the last answer shown of each talk.
// drafts: by talk, {repo, pr, thread, text, by, mark, markText, state, error, retry}. state is
//   sending or checking (whether it was sent is not known), else empty.
// link: how the connection is: idle, connecting, ok, retry, down or version; and the failures.
const kept = { tabs: {}, seen: {}, drafts: {}, link: { state: 'idle', fails: 0 } };
const save = name => chrome.storage.session.set({ [name]: kept[name] });

const prs = new Map(); // by pull request: {key, repo, pr, view, busy, again}

const prKey = (repo, pr) => `${repo.toLowerCase()}#${pr}`;
const talkKey = m => `${prKey(m.repo, m.pr)} ${m.thread}`;

const ready = (async () => {
  Object.assign(kept, await chrome.storage.session.get(Object.keys(kept)));
  // The worker was stopped meanwhile: no connection is left, and no one waits for an answer.
  if (kept.link.state !== 'down' && kept.link.state !== 'version') kept.link = { state: 'idle', fails: 0 };
  for (const d of Object.values(kept.drafts)) if (d.state) d.state = 'checking';
  await Promise.all(Object.keys(kept.tabs).map(id => askTab(Number(id))));
  sync();
})();

const tell = m => { chrome.runtime.sendMessage({ to: 'panel', ...m }).catch(() => {}); };
const changed = () => tell({ type: 'changed' });

// ---- Which pull requests are open --------------------------------------------------------

const REPO = /^[A-Za-z0-9][\w-]{0,99}\/[\w.-]{1,100}$/;
const isPR = m => typeof m?.repo === 'string' && REPO.test(m.repo) && Number.isInteger(m.pr) && m.pr >= 1 && m.pr <= 1e9; // the host's bounds: it refuses a whole list for one past them

const isTalk = m => isPR(m) && typeof m.thread === 'string'; // "": the whole change

const told = new Map(); // by tab, how many times its page spoke

function setTab(id, w) {
  const was = kept.tabs[id];
  if (!w) delete kept.tabs[id];
  else kept.tabs[id] = { at: was?.at ?? Date.now(), ...(isPR(w) && { repo: w.repo, pr: w.pr, diff: w.diff === true }) };
  const now = kept.tabs[id];
  if (was?.repo === now?.repo && was?.pr === now?.pr && was?.diff === now?.diff && !was === !now) return;
  save('tabs');
  sync();
  changed();
}

// askTab asks the page of a tab where it is. No answer: it is none of GitHub's, or was open
// before the extension came.
async function askTab(id) {
  const n = told.get(id);
  const w = await chrome.tabs.sendMessage(id, { type: 'where?' }, { frameId: 0 }).catch(() => null);
  if (told.get(id) === n) setTab(id, w);
}

// use has the tab as the one used last. Its pull request may be out of the watched ones, when
// many are open: it is taken in again.
function use(id) {
  const t = kept.tabs[id];
  if (!t) return;
  t.at = Date.now();
  if (t.repo && !prs.has(prKey(t.repo, t.pr))) sync();
}

chrome.tabs.onActivated.addListener(async ({ tabId }) => {
  await ready;
  use(tabId);
  await askTab(tabId);
});
chrome.tabs.onUpdated.addListener(async (id, info) => {
  if (!info.status) return;
  await ready;
  if (!kept.tabs[id]) return;
  await askTab(id);
  mark(id); // Chrome takes the mark away when the tab loads another page
});
chrome.tabs.onRemoved.addListener(async id => {
  await ready;
  told.delete(id);
  setTab(id, null);
});

// openPRs are the pull requests open in the tabs, the ones used last first.
function openPRs() {
  const out = new Map();
  for (const t of Object.values(kept.tabs).filter(t => t.repo).sort((a, b) => b.at - a.at)) {
    const key = prKey(t.repo, t.pr);
    if (!out.has(key)) out.set(key, { key, repo: t.repo, pr: t.pr });
  }
  return [...out.values()].slice(0, LIMITS.watched);
}

// ---- The connection ----------------------------------------------------------------------

const LOST = Symbol('lost');
let port = null, since = 0, lastID = 0, retry = 0, awake = 0, linger = 0, watched = '';
const waiting = new Map(); // by request id: {ok, no, timer}

function link(state, fails = kept.link.fails) {
  kept.link = { state, fails };
  save('link');
  changed();
}

// call asks the host. It fails with LOST (whether the host did it is not known), or with
// {kind, retry} (refused).
function call(cmd, fields) {
  return new Promise((ok, no) => {
    if (!port) return no(LOST);
    const id = ++lastID;
    waiting.set(id, { ok, no, timer: setTimeout(drop, LIMITS.call) });
    try {
      port.postMessage({ id, cmd, ...fields });
    } catch {
      drop();
    }
  });
}

function connect() {
  clearTimeout(retry);
  clearInterval(awake);
  retry = awake = 0;
  if (port) return;
  const p = port = chrome.runtime.connectNative(HOST);
  since = Date.now();
  link('connecting');
  p.onMessage.addListener(m => { if (p === port) heard(m); });
  p.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // read, or Chrome logs it
    if (p === port) drop();
  });
  call('hello', { version: chrome.runtime.getManifest().version_name }).then(r => {
    if (r?.match !== true) return other();
    link('ok');
    confirm();
    sync();
  }, e => { if (e !== LOST) other(); });
}

// other stops: the host is another version's.
function other() {
  hangUp();
  link('version', 0);
}

function hangUp() {
  const p = port, all = [...waiting.values()];
  port = null;
  watched = '';
  waiting.clear();
  p?.disconnect();
  for (const w of all) {
    clearTimeout(w.timer);
    w.no(LOST);
  }
}

// drop is the connection gone: it is made again after a while, a few times.
function drop() {
  if (!port) return;
  const steady = kept.link.state === 'ok' && Date.now() - since >= LIMITS.steady;
  hangUp();
  if (!openPRs().length) return link('idle', 0);
  const fails = steady ? 0 : kept.link.fails;
  if (fails >= WAITS.length) return link('down', 0);
  retry = setTimeout(connect, WAITS[fails]);
  // Chrome stops a worker that does nothing for 30 seconds.
  awake = setInterval(() => chrome.storage.session.get('link'), 20000);
  link('retry', fails + 1);
}

function heard(m) {
  if (m?.event === 'changed') {
    const p = typeof m.repo === 'string' && prs.get(prKey(m.repo, m.pr));
    if (p) fetchTalks(p);
    return;
  }
  const w = waiting.get(m?.id);
  if (!w) return;
  waiting.delete(m.id);
  clearTimeout(w.timer);
  if (m.error) w.no({ kind: String(m.error), retry: Number(m.retry_after) || 0 });
  else w.ok(m.result);
}

// ---- The talks ---------------------------------------------------------------------------

let syncing = Promise.resolve();

// sync connects while a pull request is open, and has the open ones watched and read: watched
// first, so that nothing written between the two is missed.
function sync() {
  syncing = syncing.then(async () => {
    const open = openPRs();
    clearTimeout(linger);
    if (!open.length) {
      linger = setTimeout(leave, LIMITS.linger);
      return;
    }
    const keys = new Set(open.map(p => p.key));
    for (const key of prs.keys()) if (!keys.has(key)) prs.delete(key);
    for (const p of open) if (!prs.has(p.key)) prs.set(p.key, { ...p, view: null });
    if (kept.link.state === 'idle') connect();
    if (kept.link.state !== 'ok') return;
    const list = [...keys].sort().join(' ');
    if (list !== watched) {
      const again = !watched;
      await call('watch', { prs: open.map(({ repo, pr }) => ({ repo, pr })) });
      watched = list;
      if (again) for (const p of prs.values()) p.stale = true;
    }
    for (const p of prs.values()) if (!p.view || p.stale) fetchTalks(p);
  }).catch(() => {}); // lost, and connecting again syncs again
}

function leave() {
  if (openPRs().length) return;
  if (waiting.size) {
    linger = setTimeout(leave, LIMITS.linger);
    return;
  }
  clearTimeout(retry);
  clearInterval(awake);
  retry = awake = 0;
  hangUp();
  prs.clear();
  if (kept.link.state !== 'down' && kept.link.state !== 'version') link('idle', 0);
}

// fetchTalks reads the list of p's talks: one reading at a time, and once more when it
// changed meanwhile.
function fetchTalks(p) {
  if (p.busy) {
    p.again = true;
    return;
  }
  p.busy = true;
  (async () => {
    do {
      p.again = p.stale = false;
      try {
        p.view = { talks: await call('talks', { repo: p.repo, pr: p.pr }) };
        note(p);
      } catch (e) {
        if (e === LOST) {
          p.stale = true;
          break;
        }
        p.view = { error: e.kind };
      }
    } while (p.again);
    p.busy = false;
    if (prs.get(p.key) !== p) return;
    markAll();
    changed();
  })();
}

const talksOf = p => p?.view?.talks ? [...p.view.talks.talks, ...(p.view.talks.whole ? [p.view.talks.whole] : [])] : [];

// note keeps, the first time p is read, its answers as shown: only later ones are counted.
function note(p) {
  if (kept.seen[p.key]) return;
  kept.seen[p.key] = Object.fromEntries(talksOf(p).map(t => [t.thread ?? '', t.last_answer ?? '']));
  save('seen');
}

// ---- The icon ----------------------------------------------------------------------------

function markAll() {
  for (const id of Object.keys(kept.tabs)) mark(Number(id));
}

// mark puts, on the icon in a tab, how many talks of its pull request got an answer since they
// were last shown.
function mark(id) {
  const t = kept.tabs[id], p = t?.repo && prs.get(prKey(t.repo, t.pr));
  if (p && !p.view) return; // not read yet
  const seen = p && kept.seen[p.key] || {};
  const n = talksOf(p).filter(x => x.last_answer && seen[x.thread ?? ''] !== x.last_answer).length;
  const gone = () => {}; // the tab was closed
  chrome.action.setBadgeText({ tabId: id, text: n > 9 ? '9+' : n ? String(n) : '' }).catch(gone);
  chrome.action.setTitle({ tabId: id, title: n ? say('titleNew', n) : say('title') }).catch(gone);
}

chrome.action.setBadgeBackgroundColor({ color: '#5a47c4' });
chrome.action.setBadgeTextColor({ color: '#ffffff' });
chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true });

// ---- The drafts and sending ----------------------------------------------------------------

// draftOf is what the pages know of a draft.
function draftOf(key) {
  const d = kept.drafts[key];
  return { text: d?.text ?? '', state: d?.state ?? '', error: d?.error ?? '', retry: d?.retry ?? 0 };
}

function drafted(key, by) {
  tell({ type: 'draft', key, by, draft: draftOf(key) });
  return save('drafts');
}

function setDraft(m) {
  const key = talkKey(m), d = kept.drafts[key];
  if (d?.state || typeof m.text !== 'string' || m.text.length > LIMITS.draft) return;
  if (!m.text) delete kept.drafts[key];
  else if (m.text !== d?.text) kept.drafts[key] = { repo: m.repo, pr: m.pr, thread: m.thread, text: m.text, mark: d?.mark, markText: d?.markText };
  else return;
  drafted(key, m.by);
}

const newMark = () => [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');

// send says the text in the talk: one at a time for each talk, from whichever page. The mark is
// kept before it goes out, and is the same when the same text is sent again: the host writes a
// text of one mark once (design.md 2.5).
async function send(m) {
  const key = talkKey(m), was = kept.drafts[key];
  if (was?.state || typeof m.text !== 'string') return;
  const d = kept.drafts[key] = { repo: m.repo, pr: m.pr, thread: m.thread, text: m.text,
    mark: was?.mark && was.markText === m.text ? was.mark : newMark(), markText: m.text, state: 'sending' };
  if (kept.link.state !== 'ok') {
    d.state = '';
    d.error = 'lost';
    return drafted(key);
  }
  await drafted(key);
  try {
    await call('say', { repo: d.repo, pr: d.pr, thread: d.thread, body: d.text, mark: d.mark });
    sent(key);
  } catch (e) {
    if (e === LOST) d.state = 'checking';
    else refused(d, e);
    drafted(key);
    if (e === LOST && kept.link.state === 'ok') confirm(); // connected again already
  }
}

function refused(d, e) {
  d.state = '';
  d.error = e.kind;
  d.retry = e.retry;
  if (e.kind === 'mark_used') d.mark = '';
}

function sent(key) {
  const d = kept.drafts[key], p = prs.get(prKey(d.repo, d.pr));
  delete kept.drafts[key];
  save('drafts');
  tell({ type: 'sent', key, text: d.text });
  if (p) fetchTalks(p);
}

// confirm asks whether the texts cut off while they were sent are in the store. Those that are
// not are given back to the field; nothing is sent again by itself.
function confirm() {
  for (const [key, d] of Object.entries(kept.drafts)) {
    if (d.state !== 'checking' || asking.has(key)) continue;
    asking.add(key);
    call('sent', { repo: d.repo, pr: d.pr, mark: d.mark }).then(r => {
      if (r?.sent === true) return sent(key);
      refused(d, { kind: 'not_sent' });
      drafted(key);
    }, e => {
      if (e === LOST) return;
      refused(d, { kind: 'unsure' }); // it may be there: the mark stays, for the same text
      drafted(key);
    }).finally(() => asking.delete(key));
  }
}
const asking = new Set();

// ---- What the pages ask --------------------------------------------------------------------

const answer = promise => promise.then(ok => ({ ok }), e => ({ error: e === LOST ? 'lost' : e.kind }));

const fromPage = {
  where(m, s) {
    told.set(s.tab.id, (told.get(s.tab.id) ?? 0) + 1);
    setTab(s.tab.id, m);
    mark(s.tab.id);
  },
};

const fromPanel = {
  // view is what the panel shows for a tab, as it is known now: changed tells when it is not so.
  async view({ tab }) {
    if (!Number.isInteger(tab)) return { github: false };
    use(tab);
    await askTab(tab);
    const t = kept.tabs[tab];
    if (!t?.repo) return { github: !!t };
    const { state, fails } = kept.link; // connecting for the first time is no trouble yet
    return { github: true, repo: t.repo, pr: t.pr, link: state === 'connecting' && fails ? 'retry' : state, ...prs.get(prKey(t.repo, t.pr))?.view };
  },
  read: m => isTalk(m) && answer(call('read', { repo: m.repo, pr: m.pr, thread: m.thread, ...(m.after && { after: m.after }) })),
  draft: m => isTalk(m) && draftOf(talkKey(m)),
  write: m => isTalk(m) && setDraft(m),
  // say answers true when it is over. No answer: the worker was stopped on the way.
  async say(m) {
    if (isTalk(m)) await send(m);
    return true;
  },
  // shown: the talk is in sight, up to this answer.
  shown(m) {
    const seen = isTalk(m) && typeof m.answer === 'string' && kept.seen[prKey(m.repo, m.pr)];
    if (!seen || seen[m.thread] === m.answer) return;
    seen[m.thread] = m.answer;
    save('seen');
    markAll();
  },
  // again is the user's button.
  again(m) {
    if (kept.link.state !== 'ok') {
      if (port) return;
      kept.link.fails = 0;
      return connect();
    }
    const p = isPR(m) && prs.get(prKey(m.repo, m.pr));
    if (p) fetchTalks(p);
  },
};

// askable are the requests a sender may make, by what Chrome says of it and not by what it
// says itself: where.js in a page of github.com (which gets nothing back), and the panel.
function askable(s) {
  if (s.id !== chrome.runtime.id) return null;
  if (s.origin === 'https://github.com') return s.tab && s.frameId === 0 && (s.documentLifecycle ?? 'active') === 'active' ? fromPage : null;
  return s.url?.split(/[?#]/)[0] === chrome.runtime.getURL('panel.html') ? fromPanel : null;
}

chrome.runtime.onMessage.addListener((m, s, reply) => {
  const table = askable(s);
  if (!table || !m || m.to || !Object.hasOwn(table, m.type)) return;
  const got = ready.then(() => table[m.type](m, s));
  if (table === fromPage) return;
  got.then(r => reply(r ?? null), () => reply(null));
  return true;
});
