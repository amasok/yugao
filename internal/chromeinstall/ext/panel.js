'use strict';
// The side panel: the talks of the pull request in the tab in sight, by file and line, and one
// of them when it is chosen (design.md 2.3). It knows of the page only what the worker tells
// (where.js reads the URL), so it goes on whatever GitHub's screens are.

const $ = id => document.getElementById(id);
document.documentElement.lang = LANG ? 'en' : 'ja';

let view = { github: true, link: 'connecting' }; // what the worker last said
let open = null; // the talk open, a Talk
let last = ''; // the pull request drawn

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

function openTalk(t) {
  open?.close();
  open = new Talk(view, t.thread ?? '');
  const [path, line] = placeOf(t);
  const name = el('span', 'm grow', path && el('span', 'path', path), el('span', '', line));
  const local = el('span', 'chip ac', icon('lock', 13), say('local'));
  $('main').replaceChildren(el('div', 'head f', button('q', say('back'), () => back(t.thread ?? '')), name, local),
    ...(t.outdated ? [el('p', 'note s mu', say('outdated'))] : []), open.list,
    ...(t.proposal ? [el('p', 'note s mu', say('proposal'))] : []));
  $('foot').replaceChildren(open.field);
  $('foot').hidden = false;
  open.see(view, t);
  if (!open.text.hidden && !open.text.readOnly) open.text.focus();
}

function back(thread) {
  open?.close();
  open = null;
  draw();
  if (thread !== undefined) focusRow(thread);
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

function draw() {
  const on = view.visible !== false;
  knob.setAttribute('aria-checked', String(on));
  under.textContent = say(on ? 'showOn' : 'showOff');
  const pr = view.repo ? `${view.repo} #${view.pr}` : '';
  if (pr !== last) { // another pull request: its list, not the talk of the one before
    last = pr;
    open?.close();
    open = null;
  }
  $('where').textContent = [pr, off() ? '' : watchLine(view.talks)].filter(Boolean).join(say('sep'));
  $('where').hidden = !pr;
  if (open) return open.see(view, talkIn(view.talks, open.at.thread));

  const focused = document.activeElement?.dataset?.thread;
  $('main').replaceChildren(...body());
  if (focused !== undefined) focusRow(focused);
  $('foot').hidden = !view.talks;
  if (view.talks) $('foot').replaceChildren(foot());
}

function body() {
  if (!view.repo) return [card('talk', '', say('noPR'), view.github ? '' : say('reload'))];
  if (view.talks) return [...notices(), ...list(view.talks)];
  if (off()) return [trouble(off())];
  if (view.error) return [trouble(troubleOf(view.error))];
  return [el('p', 'note mu', say(view.link === 'ok' ? 'reading' : 'connecting'))];
}

// foot is the one line under the list: the trouble with the connection, or what can be asked
// here.
function foot() {
  if (off()) {
    return el('div', 'f', el('span', 'status s bad grow', say(`${off()}Foot`)), button('', say('again'), () => ask({ type: 'again' })));
  }
  return el('span', 's mu', say(view.talks.read_only ? 'closed' : !view.visible ? 'footHidden' : view.unread ? 'footUnread' : 'foot'));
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
  if (m.type === 'changed') look();
  else open?.hear(m);
});
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState !== 'visible') return;
  look();
  readKeys();
  open?.shown();
});
setInterval(() => open ? open.tick() : draw(), 30000);
draw();
readKeys();
look();
