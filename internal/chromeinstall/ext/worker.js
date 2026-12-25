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
const LIMITS = { call: 60000, linger: 10000, steady: 60000, watched: 8, draft: 256 << 10, message: 120 << 10, ticket: 10000 };

// ---- What is kept -----------------------------------------------------------------------

// tabs: by tab id, {at, repo, pr, diff, part, unread, broken, unfit} (no repo: a page of
//   GitHub's that is no pull request). unread: github.js reads no line of the diff's screen;
//   broken: the document it failed in; unfit: the talks whose line on the screen is another.
// seen: by pull request, the last answer shown of each talk.
// drafts: by talk, {repo, pr, thread or spot, text, by, mark, markText, rows, state, error,
//   retry}. rows: the lines a question was asked with. state is sending or checking (whether it
//   was sent is not known), else empty.
// folded: by talk, whether the user folded or unfolded its frame.
// frames: by document id, the talk a frame is of: {tab, id, repo, pr, thread or spot, at, head}.
// link: how the connection is: idle, connecting, ok, retry, down or version; and the failures.
const kept = { tabs: {}, seen: {}, drafts: {}, folded: {}, frames: {}, link: { state: 'idle', fails: 0 } };
const save = name => chrome.storage.session.set({ [name]: kept[name] });

// visible: whether anything is put in GitHub's pages. The one setting kept over a restart.
let visible = true;

const prs = new Map(); // by pull request: {key, repo, pr, view, busy, again}

const prKey = (repo, pr) => `${repo.toLowerCase()}#${pr}`;

// A spot is a line of the diff, where a talk not begun yet is to be: "R42:<the path's hash>".
const SPOT = /^([LR])([1-9]\d{0,8}):([0-9a-f]{64})$/;
const spotOf = t => `${t.side}${t.line}:${t.hash}`;
function placeOf(spot) {
  const m = SPOT.exec(spot);
  return { hash: m[3], side: m[1], line: Number(m[2]) };
}

const talkKey = m => `${prKey(m.repo, m.pr)} ${m.thread ?? m.spot}`;

const ready = (async () => {
  chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
  visible = (await chrome.storage.local.get('visible')).visible !== false;
  Object.assign(kept, await chrome.storage.session.get(Object.keys(kept)));
  // The worker was stopped meanwhile: no connection is left, and no one waits for an answer.
  if (kept.link.state !== 'down' && kept.link.state !== 'version') kept.link = { state: 'idle', fails: 0 };
  for (const d of Object.values(kept.drafts)) if (d.state) d.state = 'checking';
  await Promise.all(Object.keys(kept.tabs).map(id => askTab(Number(id))));
  sync();
})();

// tell speaks to the extension's own pages, the panel and the frames. A page of GitHub's, and
// github.js in it, do not hear it.
const tell = m => { chrome.runtime.sendMessage({ to: 'pages', ...m }).catch(() => {}); };
const changed = () => tell({ type: 'changed' });

// ---- Which pull requests are open --------------------------------------------------------

const REPO = /^[A-Za-z0-9][\w-]{0,99}\/[\w.-]{1,100}$/;
const isPR = m => typeof m?.repo === 'string' && REPO.test(m.repo) && Number.isInteger(m.pr) && m.pr >= 1 && m.pr <= 1e9; // the host's bounds: it refuses a whole list for one past them

const isTalk = m => isPR(m) && typeof m.thread === 'string'; // "": the whole change
const isField = m => isTalk(m) || isPR(m) && m.thread === undefined && SPOT.test(m.spot);

// The version of a diff is its base and head, as the host names them.
const OID = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/, HASH = /^[0-9a-f]{64}$/;
const isVersion = m => typeof m?.base === 'string' && OID.test(m.base) && typeof m.head === 'string' && OID.test(m.head);
// versionOf is the version of the diff the talks of p were last read with (null: not read).
const versionOf = p => p?.view?.talks ? { base: p.view.talks.base_oid, head: p.view.talks.head_oid } : null;
const sameVersion = (a, b) => !!a && !!b && a.base === b.base && a.head === b.head;

const told = new Map(); // by tab, how many times its page spoke

function setTab(id, w) {
  const was = kept.tabs[id];
  const now = w ? { at: was?.at ?? Date.now(), ...(isPR(w) && { repo: w.repo, pr: w.pr, diff: w.diff === true, part: w.part === true }) } : undefined;
  if (['repo', 'pr', 'diff', 'part'].every(k => was?.[k] === now?.[k]) && !was === !now) return;
  if (now && was?.broken) now.broken = was.broken;
  if (now) kept.tabs[id] = now;
  else delete kept.tabs[id];
  if (!now?.repo || was?.repo !== now.repo || was.pr !== now.pr) dropFrames(id);
  lastPage.delete(id);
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
  if (!t.repo) return;
  const p = prs.get(prKey(t.repo, t.pr));
  if (p) readAgain(p);
  else sync();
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
    if (wireSize(fields) > LIMITS.message) return no({ kind: 'too_big' }); // the host would end
    const id = ++lastID;
    waiting.set(id, { ok, no, timer: setTimeout(drop, LIMITS.call) });
    try {
      port.postMessage({ id, cmd, ...fields });
    } catch {
      drop();
    }
  });
}

const bytes = s => new TextEncoder().encode(s).length;
// wireSize is how large x is in a message to the host: Chrome writes these three as \uXXXX.
const wireSize = x => bytes(JSON.stringify(x).replace(/[<\u2028\u2029]/g, '\\u003C'));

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
        p.last = p.view.talks;
        p.at = Date.now();
        note(p);
      } catch (e) {
        if (e === LOST) {
          p.stale = true;
          break;
        }
        p.view = { error: e.kind };
        p.at = Date.now();
      }
    } while (p.again);
    p.busy = false;
    if (prs.get(p.key) !== p) return;
    markAll();
    tellPages();
    changed();
  })();
}

// readAgain tries p once more, whose talks could not be read, when the user is back at its page:
// nothing else tells when what was wrong is put right.
function readAgain(p) {
  if (p?.view?.error && kept.link.state === 'ok' && Date.now() - p.at > 3000) fetchTalks(p);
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

// isNew: the talk x got an answer since it was last shown.
const isNew = (p, x) => !!x.last_answer && (kept.seen[p.key] ?? {})[x.thread ?? ''] !== x.last_answer;

// unreadable: the lines of the diff in the tab cannot be read, and there is something to put
// under them.
const unreadable = (t, p) => visible && !!(t.diff && (t.unread || t.broken) && p?.view?.talks);

// mark puts, on the icon in a tab, that its lines cannot be read; else how many talks of its
// pull request got an answer since they were last shown; else that nothing is put in the pages.
function mark(id) {
  const t = kept.tabs[id], p = t?.repo && prs.get(prKey(t.repo, t.pr));
  if (!t || p && !p.view && (visible || kept.seen[p.key])) return; // not read yet
  const n = talksOf(p).filter(x => isNew(p, x)).length, bad = unreadable(t, p);
  const gone = () => {}; // the tab was closed
  chrome.action.setBadgeText({ tabId: id, text: bad ? '!' : n > 9 ? '9+' : n ? String(n) : visible ? '' : 'off' }).catch(gone);
  const titles = [bad && say('titleUnread'), n && say('titleNew', n), !visible && say('titleOff')].filter(Boolean);
  chrome.action.setTitle({ tabId: id, title: titles.join('\n') || say('title') }).catch(gone);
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
  else if (m.text !== d?.text) kept.drafts[key] = { ...whereOf(m), text: m.text, mark: d?.mark, markText: d?.markText };
  else return;
  drafted(key, m.by);
  if (m.spot) tellPages();
}

const whereOf = m => ({ repo: m.repo, pr: m.pr, ...(m.thread === undefined ? { spot: m.spot } : { thread: m.thread }) });

const newMark = () => [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');

// send says the text in the talk: one at a time for each talk, from whichever page. The mark is
// kept before it goes out, and is the same when the same text is sent again: the host writes a
// text of one mark once (design.md 2.5). chosen: a question on a line chosen in the panel, with
// the version of the diff it was chosen in ({base, head}); else the page's lines are read.
async function send(m, chosen) {
  const key = talkKey(m), was = kept.drafts[key];
  if (was?.state || typeof m.text !== 'string') return;
  const d = kept.drafts[key] = { ...whereOf(m), text: m.text,
    mark: was?.mark && was.markText === m.text ? was.mark : newMark(), markText: m.text, state: 'sending', ...(chosen && { at: chosen }) };
  if (kept.link.state !== 'ok') {
    d.state = '';
    d.error = 'lost';
    return drafted(key);
  }
  await drafted(key);
  try {
    const r = await (!d.spot ? call('say', { repo: d.repo, pr: d.pr, thread: d.thread, body: d.text, mark: d.mark })
      : chosen ? beginChosen(chosen, d) : begin(m, d));
    sent(key, r?.thread);
  } catch (e) {
    if (e === LOST) d.state = 'checking';
    else refused(d, e);
    drafted(key);
    if (e === LOST && kept.link.state === 'ok') confirm(); // connected again already
  }
}

// begin asks on a line. The lines are read off the page once more: the host checks what the
// user has before the eyes now, with the diff that was checked when the field was opened.
async function begin(m, d) {
  if (!m.head) throw { kind: 'moved' };
  const place = await readPlace(m.tab, d);
  if (!place) throw { kind: 'text' };
  d.rows = place.rows;
  d.at = { head: m.head };
  return call('ask', { repo: d.repo, pr: d.pr, place, head_oid: m.head, body: d.text, mark: d.mark });
}

// beginChosen asks on a line chosen in the panel: no line of the page is read, and the host
// compares the version v the panel showed with the diff here. First v is compared with the
// version of the talks read last: only of the same diff is a talk on the line of the same number
// one on the same line, to go on with instead (design-ext.md).
async function beginChosen(v, d) {
  const p = prs.get(prKey(d.repo, d.pr));
  const now = versionOf(p);
  if (!now) throw { kind: 'failed' }; // the talks are not read: nothing is known of the diff
  if (!sameVersion(v, now)) throw { kind: 'moved' };
  const there = openTalkAt(d, d.spot);
  if (there) {
    await call('say', { repo: d.repo, pr: d.pr, thread: there, body: d.text, mark: d.mark });
    return { thread: there };
  }
  return call('ask', { repo: d.repo, pr: d.pr, place: placeOf(d.spot), base_oid: v.base, head_oid: v.head, body: d.text, mark: d.mark });
}

function refused(d, e) {
  d.state = '';
  d.error = e.kind;
  d.retry = e.retry;
  if (e.kind === 'mark_used') d.mark = '';
}

function sent(key, thread) {
  const d = kept.drafts[key], p = prs.get(prKey(d.repo, d.pr));
  delete kept.drafts[key];
  save('drafts');
  // Of a question on a line: the thread it began, and the version of the diff it was asked in.
  // It is the version it was sent with (d.at), not that of the talks now, which may be read
  // again already.
  const v = d.spot && thread ? { thread, ...versionOf(p), ...d.at } : {};
  tell({ type: 'sent', key, text: d.text, ...v });
  if (d.spot && thread) became(d, thread, d.rows, d.at);
  if (p) fetchTalks(p);
}

// became has the frames of a spot go on as those of the thread begun (or found) there. rows are
// the lines it was compared with: a page with others there has it compared again. The panel is
// told too, with the version of the diff the spot was of (of: what is known of it from the
// asking, else it is that of the talks read last): one that shows the spot of another version
// does not take the thread for its.
function became({ repo, pr, spot }, thread, rows, of) {
  const at = prKey(repo, pr), key = talkKey({ repo, pr, spot }), v = { ...versionOf(prs.get(at)), ...of };
  tell({ type: 'became', key, thread, base: v.base, head: v.head });
  for (const f of Object.values(kept.frames)) {
    if (f.spot !== spot || prKey(f.repo, f.pr) !== at) continue;
    f.id = f.thread = thread;
    delete f.spot;
  }
  save('frames');
  if (key in kept.folded) setFold(talkKey({ repo, pr, thread }), kept.folded[key]);
  setFold(key);
  for (const [id, t] of Object.entries(kept.tabs)) {
    if (!t.repo || prKey(t.repo, t.pr) !== at) continue;
    slotsIn.get(Number(id))?.add(thread);
    toPage(Number(id), { type: 'became', repo, pr, id: spot, thread, rows });
  }
  changed();
}

// setFold keeps whether the frame of a talk is folded (undefined: as it is by itself).
function setFold(key, on) {
  if (on === undefined) delete kept.folded[key];
  else kept.folded[key] = on;
  save('folded');
}

// confirm asks whether the texts cut off while they were sent are in the store. Those that are
// not are given back to the field; nothing is sent again by itself.
function confirm() {
  for (const [key, d] of Object.entries(kept.drafts)) {
    if (d.state !== 'checking' || asking.has(key)) continue;
    asking.add(key);
    call('sent', { repo: d.repo, pr: d.pr, mark: d.mark }).then(r => {
      if (r?.sent === true) return sent(key, r.thread);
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

// ---- What is put in GitHub's pages -----------------------------------------------------------

// A slot is a place github.js puts a frame at: {id, hash, side, line}. Its id is the talk's
// thread, or the spot of a question being written. Nothing said is told to github.js, only
// where (design-bridge.md 5.1).

const toPage = (tab, m) => chrome.tabs.sendMessage(tab, m, { frameId: 0 }).catch(() => null);

const lastPage = new Map(); // by tab, what its page was last told
const slotsIn = new Map(); // by tab, the ids of the slots in it
const tickets = new Map(); // {tab, repo, pr, id, focus, until}, each for one frame, once

// lineTalks are the talks of p on a line of the diff now, the oldest first. When they cannot be
// read any more they are those read last: their frames stay, and say why.
const lineTalks = p => p?.last ? p.last.talks.filter(t => t.thread && t.hash && !t.outdated && SPOT.test(spotOf(t))) : [];

// pageOf is what the page of a tab is to show (null: it is not the diff of a pull request).
// known is when the talks were read (0: they cannot be, now).
function pageOf(id) {
  const t = kept.tabs[id];
  if (!t?.diff) return null;
  const key = prKey(t.repo, t.pr), p = prs.get(key), had = slotsIn.get(id), slots = [];
  for (const x of lineTalks(p)) {
    // Of a question on its way the frame is there already: the new talk may be the one.
    if (kept.drafts[`${key} ${spotOf(x)}`]?.state && !had?.has(x.thread)) continue;
    slots.push({ id: x.thread, hash: x.hash, side: x.side, line: x.line });
  }
  for (const d of Object.values(kept.drafts)) {
    if (d.spot && prKey(d.repo, d.pr) === key) slots.push({ id: d.spot, ...placeOf(d.spot) });
  }
  slotsIn.set(id, new Set(slots.map(s => s.id)));
  return { type: 'page', repo: t.repo, pr: t.pr, visible, known: p?.view?.talks ? p.at : 0, slots };
}

function tellPages() {
  for (const id of Object.keys(kept.tabs).map(Number)) {
    const m = pageOf(id), s = JSON.stringify(m);
    if (!m || lastPage.get(id) === s) continue;
    lastPage.set(id, s);
    toPage(id, m);
  }
}

function setVisible(on) {
  visible = on;
  chrome.storage.local.set({ visible });
  tellPages();
  markAll();
  changed();
}

chrome.commands.onCommand.addListener(async name => {
  await ready;
  if (name === 'toggle-visible') setVisible(!visible);
});

function dropFrames(tab, id) {
  for (const [doc, f] of Object.entries(kept.frames)) if (f.tab === tab && (id === undefined || f.id === id)) delete kept.frames[doc];
  save('frames');
}

// rowsOf are the lines a page read next to place, when they are of the form the host takes
// (null: not). The side is the place's, whatever the page says.
function rowsOf(rows, place) {
  if (!Array.isArray(rows) || rows.length < 1 || rows.length > 3) return null;
  const out = [];
  for (const r of rows) {
    if (!Number.isInteger(r?.line) || r.line < 1 || Math.abs(r.line - place.line) > 1 || out.some(o => o.line === r.line)) return null;
    if (typeof r.text !== 'string' || r.text.length > 4096) return null;
    const n = bytes(r.text), cut = r.cut === true;
    if (n > 4096 || cut && n < 4093) return null;
    out.push({ side: place.side, line: r.line, text: r.text.toWellFormed(), ...(cut && { cut }) });
  }
  return out;
}

// readPlace has the page of a tab read the line of a spot now (null: it cannot).
async function readPlace(tab, { repo, pr, spot }) {
  const r = await toPage(tab, { type: 'line?', repo, pr, spot }), place = placeOf(spot), rows = rowsOf(r?.rows, place);
  return rows && { ...place, rows };
}

let checking = Promise.resolve();

// check compares lines with the diff here: one question after another, as the host takes them.
function check({ repo, pr }, places) {
  const got = checking.then(async () => {
    for (let i = 0; ; i++) {
      try {
        const r = await call('check', { repo, pr, places });
        if (r?.places?.length !== places.length) throw { kind: 'failed' };
        return r.places;
      } catch (e) {
        if (e?.kind !== 'busy' || i >= 5) throw e;
        await new Promise(next => setTimeout(next, 300));
      }
    }
  });
  checking = got.catch(() => {});
  return got;
}

// ---- What the pages ask --------------------------------------------------------------------

const answer = promise => promise.then(ok => ({ ok }), e => ({ error: e === LOST ? 'lost' : e.kind ?? 'failed', retry: e.retry }));

// here is the tab s speaks from, when it is at the pull request m names: where.js told so.
function here(m, s) {
  const t = kept.tabs[s.tab.id];
  return t?.diff && isPR(m) && prKey(m.repo, m.pr) === prKey(t.repo, t.pr) ? t : null;
}

const fromPage = {
  where(m, s) {
    told.set(s.tab.id, (told.get(s.tab.id) ?? 0) + 1);
    const was = kept.tabs[s.tab.id];
    if (was?.broken && was.broken !== s.documentId) delete was.broken;
    setTab(s.tab.id, m);
    mark(s.tab.id);
  },
  // page is what is to be shown. fresh: the document is a new one, with no frame yet.
  page(m, s) {
    const id = s.tab.id;
    if (!here(m, s)) return null;
    if (m.fresh) dropFrames(id);
    readAgain(prs.get(prKey(m.repo, m.pr)));
    const p = pageOf(id);
    lastPage.set(id, JSON.stringify(p));
    return p;
  },
  // rows: whether the lines can be read.
  rows(m, s) {
    const t = here(m, s);
    if (!t) return;
    t.unread = m.read !== true;
    if (m.broken) t.broken = s.documentId;
    save('tabs');
    mark(s.tab.id);
    changed();
  },
  // fit tells which of the talks are on the line they were said on: what the page reads there
  // is the same as here.
  async fit(m, s) {
    const t = here(m, s), talks = lineTalks(prs.get(prKey(m.repo, m.pr)));
    if (!t || !visible || !Array.isArray(m.slots)) return null;
    const fits = {}, ask = [];
    for (const x of m.slots.slice(0, 20)) {
      const at = talks.find(k => k.thread === x?.id), place = at && placeOf(spotOf(at)), rows = at && rowsOf(x.rows, place);
      if (rows) ask.push({ id: at.thread, place: { ...place, rows } });
      else if (at) fits[at.thread] = false;
    }
    let failed;
    while (ask.length && !failed) {
      let n = 1;
      while (n < ask.length && wireSize(ask.slice(0, n + 1).map(a => a.place)) < LIMITS.message - 4096) n++;
      const part = ask.splice(0, n), r = await answer(check(t, part.map(a => a.place)));
      if (r.ok) part.forEach((a, i) => { fits[a.id] = !r.ok[i].refused; });
      else failed = r;
    }
    const unfit = new Set(t.unfit);
    for (const [id, ok] of Object.entries(fits)) unfit[ok ? 'delete' : 'add'](id);
    if (kept.tabs[s.tab.id] === t && String([...unfit]) !== String(t.unfit ?? [])) {
      t.unfit = [...unfit];
      save('tabs');
      changed();
    }
    return { fits, error: failed?.error, retry: failed?.retry };
  },
  // flower is the user's click on a line: which slot to open there. The newest talk on the
  // line that is not resolved, when there is one, is gone on with.
  flower(m, s) {
    const t = here(m, s);
    if (!t || !visible || !SPOT.test(m.id)) return null;
    const id = openTalkAt(t, m.id) ?? m.id;
    const key = `${prKey(t.repo, t.pr)} ${id}`;
    fold(t, id, false);
    tell({ type: 'open', key });
    changed();
    return { id };
  },
  // ticket is what a frame is opened with: without one it shows nothing (design-bridge.md 5.2).
  ticket(m, s) {
    const t = here(m, s), now = Date.now();
    if (!t || !visible || typeof m.id !== 'string' || !SPOT.test(m.id) && !lineTalks(prs.get(prKey(t.repo, t.pr))).some(x => x.thread === m.id)) return null;
    for (const [k, x] of tickets) if (x.until < now) tickets.delete(k);
    const k = newMark();
    tickets.set(k, { tab: s.tab.id, repo: t.repo, pr: t.pr, id: m.id, focus: m.focus === true, until: now + LIMITS.ticket });
    return k;
  },
};

const openTalkAt = (t, spot) => lineTalks(prs.get(prKey(t.repo, t.pr))).findLast(x => x.local && x.state !== 'resolved' && spotOf(x) === spot)?.thread;

// foldsItself: a talk is folded when it is resolved, or when two on its line come before it
// (undefined: it is not known now). The field of a new question is not.
function foldsItself({ repo, pr }, id) {
  const on = lineTalks(prs.get(prKey(repo, pr))), talk = on.find(t => t.thread === id);
  if (!talk) return SPOT.test(id) ? false : undefined;
  return (talk.state === 'resolved' || on.filter(t => spotOf(t) === spotOf(talk)).indexOf(talk) >= 2);
}

// fold is the user's. Only what is not so by itself is kept: a talk opened by hand is folded
// when it is resolved later.
const fold = (t, id, on) => setFold(`${prKey(t.repo, t.pr)} ${id}`, on === foldsItself(t, id) ? undefined : on);

// linkState is the connection as the pages show it: connecting for the first time is no
// trouble yet.
const linkState = () => kept.link.state === 'connecting' && kept.link.fails ? 'retry' : kept.link.state;

const fromPanel = {
  // view is what the panel shows for a tab, as it is known now: changed tells when it is not so.
  async view({ tab }) {
    if (!Number.isInteger(tab)) return { github: false, visible };
    use(tab);
    await askTab(tab);
    const t = kept.tabs[tab];
    if (!t?.repo) return { github: !!t, visible };
    const p = prs.get(prKey(t.repo, t.pr));
    return { github: true, repo: t.repo, pr: t.pr, link: linkState(), ...p?.view,
      visible, part: t.part, unread: unreadable(t, p), unfit: visible && t.diff ? t.unfit : undefined,
      fresh: talksOf(p).filter(x => isNew(p, x)).map(x => x.thread ?? '') };
  },
  show: m => setVisible(m.on === true),
  read: m => isTalk(m) && answer(call('read', { repo: m.repo, pr: m.pr, thread: m.thread, ...(m.after && { after: m.after }) })),
  draft: m => isField(m) && draftOf(talkKey(m)),
  write: m => isField(m) && setDraft(m),
  // say answers true when it is over. No answer: the worker was stopped on the way. A question
  // on a line (spot) is one chosen in the panel's list of the diff, of the version it gives.
  async say(m) {
    if (isTalk(m)) await send(m);
    else if (isField(m)) await send(m, isVersion(m) ? { base: m.base, head: m.head } : { base: '', head: '' });
    return true;
  },
  // shown: the talk is in sight, up to this answer.
  shown(m) {
    const seen = isTalk(m) && typeof m.answer === 'string' && kept.seen[prKey(m.repo, m.pr)];
    if (!seen || seen[m.thread] === m.answer) return;
    seen[m.thread] = m.answer;
    save('seen');
    markAll();
    changed();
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
  // files and lines are the diff here, to choose a line in: of a pull request open in a tab,
  // passed on as the host gives it and kept nowhere (design-ext.md). The version is the panel's:
  // the host refuses one that is not the diff's now.
  files: m => isPR(m) && prs.has(prKey(m.repo, m.pr)) ? answer(call('files', { repo: m.repo, pr: m.pr })) : null,
  lines(m) {
    if (!isPR(m) || !prs.has(prKey(m.repo, m.pr)) || !isVersion(m) || typeof m.hash !== 'string' || !HASH.test(m.hash)) return null;
    if (!Number.isInteger(m.from) || m.from < 0 || m.from > MAX_FROM) return null;
    return answer(call('lines', { repo: m.repo, pr: m.pr, hash: m.hash, base_oid: m.base, head_oid: m.head, from: m.from }));
  },
  // check: whether a line chosen in the version m gives can be asked about now. The host is not
  // asked: it compares again when the question is sent.
  check(m) {
    if (!isField(m) || !m.spot) return null;
    const p = prs.get(prKey(m.repo, m.pr)), now = versionOf(p);
    if (!now) return { error: p?.view?.error ?? 'lost' };
    if (!isVersion(m) || !sameVersion(m, now)) return { error: 'moved' };
    // A talk begun on the line meanwhile is gone on with, and what was being written goes along.
    const there = openTalkAt(m, m.spot), key = talkKey(m), d = kept.drafts[key];
    const to = there && talkKey({ repo: m.repo, pr: m.pr, thread: there });
    if (there && !d?.state && !(d && kept.drafts[to])) {
      if (d) {
        kept.drafts[to] = { repo: m.repo, pr: m.pr, thread: there, text: d.text };
        delete kept.drafts[key];
        save('drafts');
      }
      became(m, there);
    }
    return { ok: true };
  },
};

const MAX_FROM = 1 << 20; // the host's bound

// A frame asks of the talk its ticket was for, and of no other: what it says itself of the
// talk is not looked at.
const inFrame = ask => (m, s) => {
  const f = kept.frames[s.documentId];
  return f ? ask({ ...m, repo: f.repo, pr: f.pr, thread: f.thread, spot: f.spot, tab: f.tab, head: f.head }, f) : null;
};

const fromFrame = {
  redeem({ ticket }, s) {
    const t = tickets.get(ticket);
    tickets.delete(ticket);
    if (!t || t.until < Date.now() || t.tab !== s.tab.id) return null;
    dropFrames(t.tab, t.id); // the one before it, in the same slot
    const spot = SPOT.test(t.id);
    kept.frames[s.documentId] = { tab: t.tab, id: t.id, repo: t.repo, pr: t.pr, ...(spot ? { spot: t.id, at: placeOf(t.id) } : { thread: t.id }) };
    save('frames');
    // Not by its height: a tab that is not in sight draws nothing, and tells none.
    toPage(t.tab, { type: 'opened', id: t.id });
    return { focus: t.focus };
  },
  view: inFrame((m, f) => {
    const p = prs.get(prKey(f.repo, f.pr)), talks = p?.view?.talks, talk = f.thread && lineTalks(p).find(t => t.thread === f.thread);
    const { path, side, line } = talk || f.at || {};
    return { repo: f.repo, pr: f.pr, thread: f.thread, spot: f.spot, at: { path, side, line }, link: linkState(), error: p?.view?.error,
      talks: talks && { theirs: talks.theirs, read_only: talks.read_only, watch: talks.watch }, talk: talk || undefined,
      folded: kept.folded[talkKey(f)] ?? foldsItself(f, f.id), fresh: !!talk && isNew(p, talk) };
  }),
  // check compares the line a question is to be on, before anything is written and again.
  check: inFrame(async (m, f) => {
    const spot = f.spot;
    if (!spot) return null;
    const place = await readPlace(f.tab, f);
    if (!place) return { error: 'text' };
    const r = await answer(check(f, [place]));
    if (r.error || r.ok[0].refused) return { error: r.error ?? r.ok[0].refused, retry: r.retry };
    if (f.spot !== spot) return null; // begun meanwhile
    f.head = r.ok[0].head_oid;
    f.at.path = r.ok[0].path;
    save('frames');
    // A talk on the line the flower did not find (not read yet, or begun since): it is gone on
    // with, and what was being written goes along.
    const there = openTalkAt(f, spot), key = talkKey(f), d = kept.drafts[key];
    const to = there && talkKey({ ...f, thread: there });
    if (there && !d?.state && !(d && kept.drafts[to])) {
      if (d) {
        kept.drafts[to] = { repo: f.repo, pr: f.pr, thread: there, text: d.text };
        delete kept.drafts[key];
        save('drafts');
      }
      became({ repo: f.repo, pr: f.pr, spot }, there, place.rows, { head: f.head });
    }
    return { ok: true };
  }),
  fold: inFrame((m, f) => {
    fold(f, f.id, m.on === true);
    changed();
  }),
  // close takes away the field of a question nothing was written of.
  close: inFrame((m, f) => {
    if (!f.spot || kept.drafts[talkKey(f)]) return;
    toPage(f.tab, { type: 'close', repo: f.repo, pr: f.pr, id: f.id });
    dropFrames(f.tab, f.id);
  }),
  height: inFrame((m, f) => {
    if (Number.isFinite(m.height)) toPage(f.tab, { type: 'height', id: f.id, height: Math.round(m.height) });
  }),
  read: inFrame(fromPanel.read),
  draft: inFrame(fromPanel.draft),
  write: inFrame(fromPanel.write),
  // A frame's question on a line goes with the lines its page shows, never with a version.
  say: inFrame(async m => {
    if (isField(m)) await send(m);
    return true;
  }),
  shown: inFrame(fromPanel.shown),
  again: inFrame(fromPanel.again),
};

const OWN = `chrome-extension://${chrome.runtime.id}`;

// askable are the requests a sender may make, by what Chrome says of it and not by what it
// says itself: where.js and github.js in a page of github.com, the panel, and the frames.
function askable(s) {
  if (s.id !== chrome.runtime.id) return null;
  if (s.origin === 'https://github.com') return s.tab && s.frameId === 0 && (s.documentLifecycle ?? 'active') === 'active' ? fromPage : null;
  const page = s.url?.split(/[?#]/)[0];
  if (page === `${OWN}/panel.html`) return fromPanel;
  return page === `${OWN}/frame.html` && s.origin === OWN && s.tab && s.documentId ? fromFrame : null;
}

chrome.runtime.onMessage.addListener((m, s, reply) => {
  const table = askable(s);
  if (!table || !m || m.to || !Object.hasOwn(table, m.type)) return;
  const got = ready.then(() => table[m.type](m, s));
  got.then(r => reply(r ?? null), () => reply(null));
  return true;
});
