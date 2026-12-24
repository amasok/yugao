'use strict';
// The frame under a line of GitHub's diff: one talk, or the question to begin one (design.md
// 2.1). It is opened with a ticket the worker gave github.js. Without a good one, as when the
// page makes a frame of its own, it shows and asks for nothing (design-bridge.md 5.2).

const main = document.getElementById('main');
document.documentElement.lang = LANG ? 'en' : 'ja';

const [ticket, theme] = location.hash.slice(1).split('.');
history.replaceState(null, '', location.pathname);
document.documentElement.dataset.theme = theme === 'dark' ? 'dark' : 'light';

let view = null; // what the worker last said
let talk = null; // the Talk
let want = false; // the field is to have the focus once it is there
let looking = 0;

const local = () => el('span', 'chip ac', icon('lock', 13), say('local'));

// ---- The parts, made once: what the user selected or writes is not lost ------------------------

const title = el('b', 'grow'), rounds = el('span', 's mu'), head = el('div', 'bar f');
const fold = button('q', say('fold'), () => put(true));
const note = el('p', 'note s mu', say('proposal'));
const quit = button('q', '', () => leave());
const what = el('b'), first = el('span', 'el mu grow'), row = button('bar f', '', () => {
  want = true;
  put(false);
});
row.title = say('unfold');
row.setAttribute('aria-expanded', 'false');
const box = el('section', 'box');

const put = on => ask({ type: 'fold', on });

// leave is esc: away with a question nothing was written of, and anything else is folded.
function leave() {
  if (talk.at.spot && !talk.text.value) ask({ type: 'close' });
  else put(true);
}

function build() {
  talk = new Talk(view, view.thread, { spot: view.spot, inFrame: true });
  talk.drawn = paint;
  talk.go.before(quit);
  head.append(flower(), title, rounds, local(), fold);
  row.append(flower(), what, first, local());
  box.append(head, talk.list, note, talk.field, row);
  main.append(box);
}

function drawQuit() {
  const words = say(talk.text.value ? 'fold' : 'quit');
  quit.hidden = !talk.at.spot;
  if (quit.dataset.words === words) return;
  quit.dataset.words = words;
  quit.replaceChildren(words, el('kbd', '', 'esc'));
}

// stateWords are what became of the talk, for its one line when folded.
function stateWords(t) {
  if (!t) return say('draft');
  if (t.state === 'resolved') return say('resolved');
  if (t.waiting) {
    const s = t.waiting_since && span(t.waiting_since);
    return s ? say('waitingFor', s) : say('waiting');
  }
  if (view.fresh) return say('newAnswer');
  return t.last_answer ? say('answered') : '';
}

function draw() {
  if (!talk) build();
  if (view.thread && talk.at.spot) talk.begun(view.thread);
  const was = talk.folded;
  // While the talks cannot be read, it is as it was.
  view.folded ??= !!was;
  if (!view.talk && talk.talk) view.at = talk.talk;
  talk.folded = view.folded;
  if (was && !talk.folded && talk.text.value) talk.wait(); // in sight from now
  talk.see(view, view.talk);
  if (was && !talk.folded) talk.shown();
}

// paint puts the parts right, after anything the talk or the worker says.
function paint() {
  const t = view.talk ?? talk.talk, place = view.at.line ? placeWords(view.at) : '';
  const names = view.talks?.watch.names ?? [];
  const who = names.length === 1 ? names[0].replace(/^agent:(mcp:)?/, '') : say('anAgent');
  title.textContent = talk.at.spot ? say('askAbout', place, who) : [view.at.path, place].filter(Boolean).join(' ');
  const n = talk.items.filter(it => it.author_kind === 'user').length;
  rounds.textContent = n ? say('rounds', n) : '';
  fold.hidden = !!talk.at.spot;
  note.hidden = view.folded || !t?.proposal;
  drawQuit();

  box.classList.toggle('new', !!talk.at.spot);
  head.hidden = view.folded;
  talk.field.hidden = view.folded;
  talk.list.hidden = view.folded || !talk.items.length;
  row.hidden = !view.folded;
  what.textContent = stateWords(t);
  const words = t?.first || talk.text.value.trim().split('\n')[0];
  first.textContent = [words && say('quoted', words), view.link === 'ok' && t?.waiting && watchLine(view.talks)].filter(Boolean).join(say('sep'));

  if (want && (view.folded || !talk.text.hidden)) {
    want = false;
    if (!view.folded) talk.text.focus({ preventScroll: true });
  }
}

// ---- When it is drawn again ------------------------------------------------------------------

async function look() {
  const n = ++looking, v = await ask({ type: 'view' });
  if (n !== looking) return;
  main.hidden = !v; // it was taken over by another frame
  if (!v) return;
  view = v;
  draw();
}

function hear(m, s) {
  if (s.id !== chrome.runtime.id || m?.to !== 'pages') return;
  if (m.type === 'changed') return look();
  if (m.type === 'open') {
    if (m.key !== talk?.key) return;
    want = true;
    look();
    return;
  }
  talk?.hear(m);
}

(async () => {
  const got = ticket && await ask({ type: 'redeem', ticket });
  if (!got) return;
  want = got.focus;
  chrome.runtime.onMessage.addListener(hear);
  document.addEventListener('keydown', e => {
    if (e.key !== 'Escape' || e.isComposing || e.keyCode === 229 || !talk || view.folded) return;
    e.preventDefault();
    leave();
  });
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState !== 'visible') return;
    look();
    talk?.shown();
  });
  setInterval(() => {
    if (!talk) return;
    talk.tick();
  }, 30000);
  await look();
  new ResizeObserver(() => ask({ type: 'height', height: Math.ceil(main.getBoundingClientRect().height) })).observe(main);
})();
