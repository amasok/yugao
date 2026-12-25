'use strict';
// The side panel: the talks of the pull request in the tab in sight, by file and line, and one
// of them when it is chosen (design.md 2.3). It knows of the page only what the worker tells
// (where.js reads the URL), so it goes on whatever GitHub's screens are.
//
// A new question on a line is begun here too, in the diff as yugao has it on this computer
// (chrome-ask-panel-lines): its files, the lines of one, and the line chosen. The paths and the
// lines are another person's on their pull request: they are put in as text, are held in memory
// while they are shown, and go to no page, frame or storage.

const $ = id => document.getElementById(id);
document.documentElement.lang = LANG ? 'en' : 'ja';

let view = { github: true, link: 'connecting' }; // what the worker last said
let open = null; // the talk open, a Talk
let last = ''; // the pull request drawn
// pick is the diff here while a line is chosen in it (null: the list of the talks): {base, head}
// its version, which goes with all that is asked of it; files, unnamed, more; file, the one
// whose lines are shown, with lines, next (0: these are all) and at (the line chosen); busy,
// error and retry of what was asked last; moved: the host said the diff is another now.
let pick = null;
let picking = 0; // what was asked of the diff: an answer to an earlier one is not drawn

// ---- What is shown -------------------------------------------------------------------------

// trouble is the card for why there is no list to show: words and what to do about it (the
// same with Do).
function trouble(words) {
  const [pic, tone] = { notRegistered: ['book', ''], noChange: ['eye', 'bl'] }[words] ?? ['warn', 'am'];
  const b = words === 'notRegistered' ? copyButton('', say('copy'), `yugao repos add ${view.repo}`)
    : button('', say('again'), () => ask({ type: 'again', repo: view.repo, pr: view.pr }));
  return card(pic, tone, say(words), say(`${words}Do`, view.repo), b);
}

// off is the word for why the host does not answer (undefined: it does).
const off = () => ({ down: 'lost', retry: 'lost', version: 'version' }[view.link]);

function card(pic, tone, title, words, b) {
  return el('section', 'card state', el('span', `chip ${tone}`, icon(pic, 18)), el('b', '', title), words && el('p', 'mu', words), b);
}

// placeOf is where a talk is: [its path, the words for the line].
function placeOf(t) {
  if (t.path && t.line) return [t.path, placeWords(t)];
  return ['', say({ title: 'aboutTitle', body: 'aboutBody' }[t.about] ?? (t.outdated ? 'outdated' : 'whole'))];
}

function chipOf(t) {
  if (t.state === 'resolved') return el('span', 'chip', say('resolved'));
  if (t.waiting) {
    const s = t.waiting_since && span(t.waiting_since);
    return el('span', 'chip am', s ? say('waitingFor', s) : say('waiting'));
  }
  if (view.fresh?.includes(t.thread ?? '')) return el('span', 'chip ac', say('newAnswer'));
  return t.last_answer ? el('span', 'chip gn', say('answered')) : null;
}

function row(t, label) {
  const b = button('row', '', () => openTalk(t));
  b.dataset.thread = t.thread ?? '';
  b.append(el('span', 'grow', el('span', 's mu', label), el('span', 'el', t.first)), chipOf(t) ?? '');
  return b;
}

function rows(title, all) {
  const c = el('section', 'card', title && el('h2', 'm path', title), ...all);
  return c;
}

// list are the cards of the talks: a file each, then those on no line of the diff now.
function list(talks) {
  const files = new Map(), rest = [];
  for (const t of talks.talks) {
    if (t.path && t.line && !t.outdated) files.set(t.path, [...(files.get(t.path) ?? []), t]);
    else rest.push(row(t, t.outdated ? say('outdated') : placeOf(t)[1]));
  }
  if (talks.whole) rest.push(row(talks.whole, say('whole')));
  const out = [...files.keys()].sort().map(path =>
    rows(path, files.get(path).sort((a, b) => a.line - b.line).map(t => row(t, [placeOf(t)[1], view.unfit?.includes(t.thread) && say('unfit')].filter(Boolean).join(say('sep'))))));
  if (rest.length) out.push(rows('', rest));
  if (!out.length) out.push(card('talk', '', say('empty')));
  if (talks.more) out.push(el('p', 'note s mu', say('more')));
  return out;
}

const talkIn = (talks, thread) => thread ? talks?.talks.find(t => t.thread === thread) : talks?.whole;

// openTalk shows the talk t; from the lines of the diff, it goes back to them.
function openTalk(t, fromLines) {
  const [path, line] = placeOf(t);
  put(new Talk(view, t.thread ?? ''), t, path, line, fromLines ? [say('backLines'), toLines] : [say('back'), () => back(t.thread ?? '')],
    t.outdated ? [el('p', 'note s mu', say('outdated'))] : [], t.proposal ? [el('p', 'note s mu', say('proposal'))] : []);
}

// put has talk as the one open: its head, what is over and under what was said, and the field.
function put(talk, t, path, line, [words, press], over, under = []) {
  open?.close();
  open = talk;
  const name = el('span', 'm grow', path && el('span', 'path', path), el('span', '', line));
  const local = el('span', 'chip ac', icon('lock', 13), say('local'));
  $('main').replaceChildren(el('div', 'head f', button('q', words, press), name, local), ...over, open.list, ...under);
  $('foot').replaceChildren(open.field);
  $('foot').hidden = false;
  drawWhere();
  // The field has the focus once it is there: that of a question on a line comes when the line
  // was checked.
  let want = true;
  talk.drawn = () => {
    if (!want || talk !== open || talk.text.hidden || talk.text.readOnly) return;
    want = false;
    talk.text.focus();
  };
  seeOpen(t);
}

function back(thread) {
  open?.close();
  open = null;
  draw();
  if (thread !== undefined) focusRow(thread);
}

// ---- The diff here, to choose a line in ---------------------------------------------------------

const prNow = () => ({ repo: view.repo, pr: view.pr });

// onLine are the talks begun here on a line of the diff now that are not resolved: one of them
// is gone on with, when its line is chosen (as the flower does).
const onLine = () => (view.talks?.talks ?? []).filter(t => t.local && t.state !== 'resolved' && !t.outdated && t.hash && t.line);
const talkAt = ({ hash, side, line }) => onLine().findLast(t => t.hash === hash && t.side === side && t.line === line);

// stale: the diff shown is not the one the talks are of now. Nothing of it is chosen any more.
const stale = () => !!pick?.base && (pick.moved || !!view.talks && (view.talks.base_oid !== pick.base || view.talks.head_oid !== pick.head));

// whyNoDiff says why the diff here cannot be shown.
function whyNoDiff({ error, retry }) {
  if (error === 'rate') return retry ? say('checkRateFor', retry) : say('checkRate');
  const words = { closed: 'closed', diff_too_large: 'diffTooLargeHere', moved: 'diffMoved' }[error];
  if (words) return say(words);
  return troubleOf(error) === 'unavailable' ? say('diffFailed') : whyNoTalks(error, view.repo);
}

// again is the button to try what failed once more: while the host does not answer, it is
// connected again first.
const again = f => button('', say('again'), () => off() ? ask({ type: 'again' }) : f());

// choose is the button under the list, and the one to read the diff again: its files. Only the
// user's press here has the host read the diff.
async function choose() {
  open?.close();
  open = null;
  const n = ++picking;
  pick = { busy: true };
  drawPick(true);
  const r = await ask({ type: 'files', ...prNow() });
  if (n !== picking) return; // another pull request, or left, meanwhile
  const ok = r?.ok;
  pick = ok && Array.isArray(ok.files) && typeof ok.base_oid === 'string' && typeof ok.head_oid === 'string'
    ? { base: ok.base_oid, head: ok.head_oid, files: ok.files, unnamed: Number(ok.unnamed) || 0, more: ok.more === true }
    : { error: r?.error ?? 'lost', retry: r?.retry };
  drawPick(true);
}

// leave goes back to the list of the talks, and what was read of the diff is let go.
function leave() {
  pick = null;
  picking++;
  back();
  $('foot').querySelector('button')?.focus();
}

// toFiles goes back to the files, and the lines read are let go.
function toFiles() {
  const hash = pick.file?.hash;
  picking++;
  Object.assign(pick, { file: null, lines: null, box: null, tail: null, note: null, next: 0, at: -1, busy: false, error: '' });
  drawPick();
  [...$('main').querySelectorAll('.row')].find(b => b.dataset.hash === hash)?.focus();
}

// toLines goes back from a talk to the lines it was chosen in.
function toLines() {
  if (!pick) return back(open?.at.thread); // the diff was let go meanwhile: the list of the talks
  open?.close();
  open = null;
  drawPick(true);
}

function openFile(f) {
  if (stale() || !f.lines) return;
  picking++;
  Object.assign(pick, { file: f, lines: [], next: 0, at: -1, error: '' });
  drawPick(true);
  readOn();
}

// readOn reads the next lines of the file. An answer is drawn when the same lines of the same
// file and version are still the ones shown.
async function readOn() {
  const p = pick, n = picking, from = p.next;
  p.busy = true;
  p.error = '';
  drawTail();
  const r = await ask({ type: 'lines', ...prNow(), hash: p.file.hash, base: p.base, head: p.head, from });
  if (n !== picking || p !== pick) return;
  p.busy = false;
  const ok = r?.ok;
  if (ok && Array.isArray(ok.lines) && ok.hash === p.file.hash && ok.from === from && ok.base_oid === p.base && ok.head_oid === p.head) {
    const had = p.lines.length;
    p.lines.push(...ok.lines.filter(l => l && typeof l === 'object'));
    p.next = Number.isInteger(ok.next) && ok.next > from ? ok.next : 0;
    p.box.append(...p.lines.slice(had).map((l, i) => lineRow(l, had + i)));
    marks();
  } else if (r?.error === 'moved') {
    p.moved = true;
    draw();
  } else {
    p.error = r?.error ?? (ok ? 'failed' : 'lost');
    p.retry = r?.retry;
  }
  drawTail();
}

// spotOf is where the line l of the file shown is: a removed line on the left, as before the
// change, any other on the right (null: it is no line to choose).
function spotOf(l) {
  const line = l?.new || l?.old;
  return l && l.hunk === undefined && Number.isInteger(line) && line >= 1 ? { hash: pick.file.hash, side: l.new ? 'R' : 'L', line } : null;
}

// lineRow is the line i of those read: the numbers before and after, the sign, and its text as
// it is (never HTML, and no link).
function lineRow(l, i, plain) {
  if (l.hunk !== undefined) return el('div', 'hunk m', String(l.hunk));
  const kind = !l.old ? 'add' : !l.new ? 'del' : '';
  const r = el('div', `line m ${kind}`, el('span', 'no', l.old ? String(l.old) : ''), el('span', 'no', l.new ? String(l.new) : ''),
    el('span', 'sign', { add: '+', del: '-' }[kind] ?? ''), el('span', 'code', String(l.text ?? '') + (l.cut ? '…' : '')));
  if (plain || !spotOf(l)) return r;
  r.setAttribute('role', 'option');
  r.id = `line${i}`;
  r.dataset.i = i;
  return r;
}

// marks puts the flower on the lines with a talk to go on with.
function marks() {
  for (const r of pick?.box?.querySelectorAll('.line[data-i]') ?? []) {
    const has = !!talkAt(spotOf(pick.lines[r.dataset.i])), m = r.querySelector('.mark');
    if (has === !!m) continue;
    if (m) m.remove();
    else {
      const f = el('span', 'mark', flower());
      f.title = say('talkHere');
      r.append(f);
    }
  }
}

// select has the line i as the one chosen among those shown.
function select(i) {
  const p = pick;
  const was = p.box.querySelector('.sel');
  was?.classList.remove('sel');
  was?.removeAttribute('aria-selected');
  p.at = i;
  const r = p.box.querySelector(`#line${i}`);
  if (!r) return p.box.removeAttribute('aria-activedescendant');
  r.classList.add('sel');
  r.setAttribute('aria-selected', 'true');
  p.box.setAttribute('aria-activedescendant', r.id);
  r.scrollIntoView({ block: 'nearest' });
}

// step moves to the next line to choose, down or up.
function step(by) {
  const p = pick;
  for (let i = p.at + by; i >= 0 && i < p.lines.length; i += by) if (spotOf(p.lines[i])) return select(i);
  if (p.at < 0 && by < 0) step(1);
}

// take is the line i chosen: the newest talk on it that is not resolved is gone on with, else
// a question is begun there.
function take(i) {
  const p = pick, l = p.lines[i], at = l && spotOf(l);
  if (!at || stale()) return;
  select(i);
  const t = talkAt(at);
  if (t) return openTalk(t, true);
  const talk = new Talk(view, undefined, { spot: `${at.side}${at.line}:${at.hash}`, chosen: { base: p.base, head: p.head }, moved: choose });
  // The line and the one before and after it, to read.
  const near = el('div', 'lines near', ...[i - 1, i, i + 1].filter(k => p.lines[k] && p.lines[k].hunk === undefined).map(k => {
    const r = lineRow(p.lines[k], k, true);
    if (k === i) r.classList.add('sel');
    return r;
  }));
  put(talk, undefined, String(p.file.path), placeWords(at), [say('backLines'), toLines], [near]);
}

function fileRow(f) {
  const n = onLine().filter(t => t.hash === f.hash).length;
  const b = button('row', '', () => openFile(f));
  b.dataset.hash = f.hash;
  b.disabled = !f.lines || stale();
  const count = el('span', 'chip ac', flower(), String(n));
  count.title = say('talksHere', n);
  b.append(el('span', 'grow m', el('span', 'path', String(f.path)), f.old_path && el('span', 'path s mu', say('renamedFrom', String(f.old_path)))),
    f.lines ? el('span', 's mu m', `+${Number(f.additions) || 0} −${Number(f.deletions) || 0}`) : el('span', 's mu', say(f.binary ? 'binary' : 'noLines')),
    n ? count : '');
  return b;
}

const movedNote = () => el('section', 'notice moved', icon('warn', 18), el('b', 'grow', say('diffMoved')), button('', say('readAgain'), choose));

// drawPick draws the files of the diff, or the lines of the one chosen. focus: where the keys
// go is put in it.
function drawPick(focus) {
  const p = pick;
  $('foot').hidden = true;
  drawWhere();
  if (p.file) return drawLines(focus);
  const head = el('div', 'head f', button('q', say('backBack'), leave), el('b', 'grow', say('pick')));
  const at = document.activeElement?.dataset?.hash;
  if (p.busy) $('main').replaceChildren(head, el('p', 'note mu', say('readingDiff')));
  else if (p.error) $('main').replaceChildren(head, card('warn', 'am', whyNoDiff(p), '', again(choose)));
  else {
    $('main').replaceChildren(head, ...(stale() ? [movedNote()] : []),
      p.files.length ? el('section', 'card', ...p.files.filter(f => f && typeof f.hash === 'string').map(fileRow)) : card('talk', '', say('noFiles')),
      ...(p.unnamed ? [el('p', 'note s mu', say('unnamedFiles', p.unnamed))] : []), ...(p.more ? [el('p', 'note s mu', say('moreFiles'))] : []));
  }
  const to = at !== undefined && [...$('main').querySelectorAll('.row')].find(b => b.dataset.hash === at);
  if (to) to.focus();
  else if (focus) ($('main').querySelector('.row:enabled') ?? head.querySelector('button')).focus();
}

function drawLines(focus) {
  const p = pick;
  p.box = el('div', 'lines', ...p.lines.map((l, i) => lineRow(l, i)));
  p.box.setAttribute('role', 'listbox');
  p.box.setAttribute('aria-label', say('linesKeys'));
  p.box.tabIndex = 0; // one stop for the keys: the lines are moved through with the arrows
  p.box.addEventListener('click', e => {
    const r = e.target.closest?.('.line[data-i]');
    if (r) take(Number(r.dataset.i));
  });
  p.box.addEventListener('keydown', e => {
    const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!by && e.key !== 'Enter' || e.isComposing || stale()) return;
    e.preventDefault();
    if (by) step(by);
    else take(p.at);
  });
  p.tail = el('div', 'tail f');
  p.note = movedNote();
  $('main').replaceChildren(el('div', 'head f', button('q', say('backFiles'), toFiles), el('span', 'm grow', el('span', 'path', String(p.file.path)))), p.note, p.box, p.tail);
  fresh();
  drawTail();
  if (p.at >= 0) select(p.at);
  if (focus) p.box.focus();
}

// drawTail is what is under the lines: that more are read, why they could not be, or the button
// for the next ones.
function drawTail() {
  const p = pick;
  if (!p?.tail) return;
  if (p.busy) p.tail.replaceChildren(el('span', 'note mu', say('readingDiff')));
  else if (p.error) p.tail.replaceChildren(el('span', 'status s bad grow', whyNoDiff(p)), again(readOn));
  else p.tail.replaceChildren(...(p.next && !stale() ? [button('', say('readOn'), readOn)] : []));
}

// fresh puts right, in the lines shown, what follows from the talks read last: whether the diff
// is still the one here, and which lines have a talk.
function fresh() {
  const p = pick, off = stale();
  p.note.hidden = !off;
  p.box.classList.toggle('off', off);
  p.box.setAttribute('aria-disabled', String(off));
  marks();
}

// seeOpen gives the talk open what is known now. A question on a line chosen here is not asked
// of a diff that is no more; and when a talk was begun on its line meanwhile (in a frame under
// the line, or in another window), the worker is asked to go on with that one.
function seeOpen(t) {
  if (open.at.spot) {
    const there = talkAt(spotIn(open.at.spot))?.thread;
    if (stale()) open.stale();
    else if (open.checked?.error === 'moved' || there && open.checked?.ok && open.went !== there) {
      open.went = there;
      open.check();
    }
    return open.see(view);
  }
  open.see(view, t ?? talkIn(view.talks, open.at.thread));
}

function spotIn(spot) {
  const [at, hash] = spot.split(':');
  return { hash, side: at[0], line: Number(at.slice(1)) };
}

// became: the worker says the question on a line is a talk now. The one open goes on as that
// talk when the line was chosen in the diff the talk is of: a line of the same number in
// another version may be another line (design-ext.md).
function became(m) {
  if (!open?.at.spot || m.key !== open.key || typeof m.thread !== 'string' || !m.thread) return;
  if (!pick?.base || pick.moved || m.base !== pick.base || m.head !== pick.head) return open.stale();
  open.begun(m.thread);
  look();
}

function focusRow(thread) {
  [...$('main').querySelectorAll('.row')].find(b => b.dataset.thread === thread)?.focus();
}

// The switch of what is put in GitHub's pages, all of them.
const knob = button('switch', '', () => ask({ type: 'show', on: view.visible === false })); // as it is drawn, before the first look too
knob.setAttribute('role', 'switch');
knob.setAttribute('aria-labelledby', 'show');
const under = el('p', 's mu'), kbd = el('kbd');
$('top').append(el('div', 'grow', Object.assign(el('b', '', say('show')), { id: 'show' }), under), kbd, knob);

// readKeys shows the shortcut, which the user may choose, or Chrome not give.
async function readKeys() {
  const keys = (await chrome.commands.getAll()).find(c => c.name === 'toggle-visible')?.shortcut ?? '';
  kbd.textContent = keys;
  kbd.hidden = !keys;
}

// notices are what the page of the tab cannot do now.
function notices() {
  if (view.unread) {
    return [el('section', 'notice', icon('warn', 18), el('div', 'grow', el('b', '', say('unread')), el('p', '', say('unreadDo')),
      el('p', 's', say('unreadAlso'))))];
  }
  return view.part && view.visible ? [el('p', 'note s mu', say('part'))] : [];
}

// drawWhere is the line under the switch: the pull request, and who watches it or, over the
// files and lines, that they are the diff here.
function drawWhere() {
  $('where').textContent = [last, pick && !open ? say('localDiff') : off() ? '' : watchLine(view.talks)].filter(Boolean).join(say('sep'));
  $('where').hidden = !last;
}

function draw() {
  const on = view.visible !== false;
  knob.setAttribute('aria-checked', String(on));
  under.textContent = say(on ? 'showOn' : 'showOff');
  const pr = view.repo ? `${view.repo} #${view.pr}` : '';
  if (pr !== last) { // another pull request: its list, not the talk or the diff of the one before
    last = pr;
    open?.close();
    open = null;
    pick = null;
    picking++;
  }
  // The diff is chosen in while its talks can be read and added to.
  if (pick && (view.error || view.talks?.read_only)) {
    pick = null;
    picking++;
    if (open?.at.spot) {
      open.close();
      open = null;
    }
  }
  drawWhere();
  if (open) return seeOpen();
  if (pick?.file) {
    fresh();
    return drawTail();
  }
  if (pick) return drawPick();

  const focused = document.activeElement?.dataset?.thread;
  $('main').replaceChildren(...body());
  if (focused !== undefined) focusRow(focused);
  $('foot').hidden = !view.talks;
  if (!view.talks) return;
  // The same button stays, not to lose the focus.
  const had = document.activeElement?.parentElement?.className === 'under';
  $('foot').replaceChildren(foot());
  if (had) $('foot').querySelector('.under button')?.focus();
}

function body() {
  if (!view.repo) return [card('talk', '', say('noPR'), view.github ? '' : say('reload'))];
  if (view.talks) return [...notices(), ...list(view.talks)];
  if (off()) return [trouble(off())];
  if (view.error) return [trouble(troubleOf(view.error))];
  return [el('p', 'note mu', say(view.link === 'ok' ? 'reading' : 'connecting'))];
}

// foot is what is under the list: the trouble with the connection, or the button to choose a
// line of the diff here and what can be asked.
function foot() {
  if (off()) {
    return el('div', 'f', el('span', 'status s bad grow', say(`${off()}Foot`)), button('', say('again'), () => ask({ type: 'again' })));
  }
  if (view.talks.read_only) return el('span', 's mu', say('closed'));
  return el('div', 'under', button('', say('pick'), choose), el('span', 's mu', say(!view.visible ? 'footHidden' : view.unread ? 'footUnread' : 'foot')));
}

// ---- When it is drawn again ------------------------------------------------------------------

const windowID = chrome.windows.getCurrent().then(w => w.id);
let looking = 0;

// look asks the worker about the tab in sight. An answer to an earlier look is not drawn.
async function look() {
  const n = ++looking;
  const [tab] = await chrome.tabs.query({ active: true, windowId: await windowID });
  const v = await ask({ type: 'view', tab: tab?.id });
  if (n !== looking || !v) return;
  view = v;
  draw();
}

chrome.tabs.onActivated.addListener(async t => { if (t.windowId === await windowID) look(); });
chrome.runtime.onMessage.addListener((m, s) => {
  if (s.id !== chrome.runtime.id || m?.to !== 'pages') return;
  if (m.type === 'changed') return look();
  open?.hear(m);
  if (m.type === 'sent' || m.type === 'became') became(m);
});
// esc goes back, from the lines to the files and from the files to the talks.
document.addEventListener('keydown', e => {
  if (e.key !== 'Escape' || e.isComposing || e.keyCode === 229 || open || !pick) return;
  e.preventDefault();
  if (pick.file) toFiles();
  else leave();
});
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState !== 'visible') return;
  look();
  readKeys();
  open?.shown();
});
setInterval(() => open ? open.tick() : pick ? undefined : draw(), 30000);
draw();
readKeys();
look();
