'use strict';
// A talk with the agent: what was said, and the field to go on. Everything that came from the
// host is put in as text (textContent), never as HTML, and no link is made of it
// (design-bridge.md 5.1).

// el makes an element of the class names cls; a string among the children is text.
function el(tag, cls, ...children) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  e.append(...children.filter(c => c !== null && c !== undefined && c !== ''));
  return e;
}

const ICONS = {
  lock: 'M6 11h12v9H6zM8 11V8a4 4 0 018 0v3',
  warn: 'M12 3l10 18H2zM12 10v5M12 18v.5',
  book: 'M5 4h14v16H7a2 2 0 01-2-2zM5 18a2 2 0 012-2h12M9 4v12',
  eye: 'M2 12s4-6 10-6 10 6 10 6-4 6-10 6-10-6-10-6M12 9.500a2.500 2.500 0 100 5 2.500 2.500 0 000-5',
  talk: 'M4 5h16v11H11l-5 4v-4H4z',
};

function icon(name, size) {
  const ns = 'http://www.w3.org/2000/svg', s = document.createElementNS(ns, 'svg'), p = document.createElementNS(ns, 'path');
  for (const [k, v] of Object.entries({ width: size, height: size, viewBox: '0 0 24 24', 'aria-hidden': 'true' })) s.setAttribute(k, v);
  p.setAttribute('d', ICONS[name]);
  s.append(p);
  return s;
}

function button(cls, text, press) {
  const b = el('button', cls, text);
  b.type = 'button';
  b.addEventListener('click', press);
  return b;
}

// copyButton copies text, and says so for a moment.
function copyButton(cls, label, text) {
  const b = button(cls, label, async () => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      return;
    }
    b.textContent = say('copied');
    setTimeout(() => { b.textContent = label; }, 1500);
  });
  return b;
}

// span is how long ago at was, null for less than a minute.
function span(at) {
  const min = Math.floor((Date.now() - Date.parse(at)) / 60000);
  if (!(min >= 1)) return null;
  if (min < 60) return say('mins', min);
  return min < 60 * 24 ? say('hours', Math.floor(min / 60)) : say('days', Math.floor(min / 60 / 24));
}

function ago(at) {
  const s = span(at);
  return s ? say('ago', s) : say('now');
}

// ask is a request to the worker (null: it could not answer).
const ask = m => chrome.runtime.sendMessage(m).catch(() => null);

const MAC = /^Mac/.test(navigator.platform);

// watchLine says who watches the change ("" on a closed one).
function watchLine(talks) {
  if (!talks || talks.read_only) return '';
  const { state, names } = talks.watch, who = names.map(n => n.replace(/^agent:(mcp:)?/, '')).join(', ');
  return { watching: say('watching', who), replying: say('replying', who), other: say('watchOther') }[state] ?? say('watchNone');
}

// troubleOf is the word of WORDS for why the talks of a pull request cannot be read at all.
const troubleOf = kind => ({ not_registered: 'notRegistered', no_change: 'noChange', many_changes: 'manyChanges', store_old: 'storeOld', store_new: 'storeNew' }[kind] ?? 'unavailable');

// whyNot says why a text was not sent, by the kind of refusal.
function whyNot(d) {
  if (d.error === 'rate') return d.retry ? say('rateFor', d.retry) : say('rate');
  const key = { not_sent: 'notSent', unsure: 'unsure', body: 'tooLong', closed: 'closed', drafts: 'drafts', not_shown: 'notShown', full: 'full', no_thread: 'noThread' }[d.error];
  return say(key ?? 'sayFailed');
}

const MAX_BODY = 16 << 10;
const ME = crypto.randomUUID(); // this page, among those that write the same draft

// Talk is one talk of the pull request pr ({repo, pr}), thread "" for the whole change: list
// and field are its two parts, to be put in the page.
class Talk {
  constructor(pr, thread) {
    this.at = { repo: pr.repo, pr: pr.pr, thread };
    this.key = `${pr.repo.toLowerCase()}#${pr.pr} ${thread}`; // the worker's talkKey
    this.items = [];
    this.view = {};
    this.draft = { text: '', state: '', error: '', retry: 0 };

    this.list = el('section', 'talk');
    this.list.setAttribute('role', 'log');
    this.list.hidden = true;

    this.text = el('textarea');
    this.text.rows = 3;
    this.text.placeholder = say('goOn');
    this.text.setAttribute('aria-label', say('goOn'));
    this.text.addEventListener('input', () => this.typed());
    this.text.addEventListener('keydown', e => {
      // Enter that ends a conversion (Japanese) is not one to send.
      if (e.key !== 'Enter' || !(MAC ? e.metaKey : e.ctrlKey) || e.isComposing || e.keyCode === 229) return;
      e.preventDefault();
      this.send();
    });
    this.status = el('span', 'status s mu grow');
    this.status.setAttribute('role', 'status');
    this.extra = el('span');
    this.go = button('p', say('ask'), () => this.send());
    this.go.append(el('kbd', '', MAC ? '⌘⏎' : 'ctrl+⏎'));
    this.field = el('div', 'field', this.text, el('div', 'f', this.status, this.extra, this.go));
    this.start();
  }

  async start() {
    const d = await ask({ type: 'draft', ...this.at });
    if (d && !this.text.value) this.take(d, true);
  }

  close() { this.closed = true; }

  // see is what the worker knows of the pull request now: view, and this talk in its list.
  see(view, talk) {
    const news = talk && (talk.last !== this.talk?.last || talk.items !== this.talk?.items) || view.link === 'ok' && this.failed;
    this.view = view;
    this.talk = talk ?? this.talk;
    this.drawField();
    if (news) this.read();
  }

  // read reads what is new, one reading at a time.
  async read() {
    if (this.reading) {
      this.more = true;
      return;
    }
    this.reading = true;
    do {
      this.more = false;
      const whole = !this.items.length;
      this.failed = !await this.readOn(this.items);
      // One put between those read before (or taken away): read it all again.
      if (!this.failed && !whole && this.items.length < (this.talk?.items ?? 0)) this.failed = !await this.readOn([]);
    } while (this.more && !this.closed);
    this.reading = false;
    if (this.closed) return;
    this.drawItems();
    this.drawField();
  }

  async readOn(items) {
    items = [...items];
    for (;;) {
      const r = await ask({ type: 'read', ...this.at, after: items.at(-1)?.id });
      if (r?.error === 'no_item' && items.length) {
        items = [];
        continue;
      }
      if (!Array.isArray(r?.ok?.items)) return false;
      items.push(...r.ok.items);
      if (!r.ok.more || !r.ok.items.length) break;
    }
    this.items = items;
    return true;
  }

  drawItems() {
    const shown = [...this.list.children].filter(e => e.dataset.id);
    // Those there already stay: what the user selected in them is not lost.
    if (shown.some((e, i) => e.dataset.id !== this.items[i]?.id)) shown.splice(0).forEach(e => e.remove());
    const scroller = this.list.parentElement, end = scroller && scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 40;
    const add = this.items.slice(shown.length).map(it => this.item(it));
    this.list.append(...add);
    this.list.hidden = !this.items.length;
    if (add.length && (end || !shown.length)) add.at(-1).scrollIntoView({ block: 'nearest' });
    this.shown();
  }

  // item is one word. Who wrote it is the record's, not of the text.
  item(it) {
    const time = el('span', 'mu', ago(it.at));
    time.dataset.at = it.at;
    const who = el('div', 'f s', el('b', '', it.author_kind === 'user' ? say('you') : it.author), time);
    if (it.path && it.line) who.append(el('span', 'mu m', say('lineThen', it.path, it.line)));
    const e = el('article', 'item', who, el('div', 'body', it.body));
    e.dataset.id = it.id;
    return e;
  }

  // shown tells the worker up to which answer the user has this talk in sight.
  shown() {
    const answer = this.items.findLast(it => it.author_kind === 'agent')?.id;
    if (answer && !this.closed && document.visibilityState === 'visible') ask({ type: 'shown', ...this.at, answer });
  }

  // tick puts the times right.
  tick() {
    for (const e of this.list.querySelectorAll('[data-at]')) e.textContent = ago(e.dataset.at);
    this.drawField();
  }

  // ---- The field

  typed() {
    this.draft = { ...this.draft, text: this.text.value, error: '' };
    ask({ type: 'write', ...this.at, text: this.text.value, by: ME });
    this.drawField();
  }

  // hear is a message of the worker's to every page.
  hear(m) {
    if (m.key !== this.key) return;
    if (m.type === 'draft') this.take(m.draft, m.by !== ME);
    if (m.type === 'sent') {
      const mine = this.text.value === m.text;
      this.draft = { text: '', state: '', error: '', retry: 0 };
      if (mine) this.text.value = '';
      this.drawField();
    }
  }

  // take is the draft as the worker has it. A field someone types in is not written over.
  take(d, others) {
    const typing = document.activeElement === this.text && document.hasFocus() && this.text.value !== '';
    if (others && d.text !== this.text.value && (!typing || d.state)) this.text.value = d.text;
    this.draft = d;
    this.drawField();
  }

  // shut is why nothing can be said here ("": it can).
  shut() {
    const t = this.view.talks;
    if (t?.read_only) return say('closed');
    if (this.talk?.refuse) return whyNot({ error: this.talk.refuse });
    return '';
  }

  // state is the one line under the field: [words, trouble, a button].
  state() {
    const d = this.draft, again = () => button('', say('again'), () => ask({ type: 'again', ...this.at }));
    if (d.state === 'sending') return [say('sending')];
    const off = { retry: 'lost', down: 'lost', version: 'version' }[this.view.link];
    if (off) return [say(`${off}Foot`), true, again()];
    if (d.state === 'checking') return [say('checking')];
    if (this.view.error) return [say(troubleOf(this.view.error)), true, again()];
    if (this.shut()) return [this.shut()];
    if (d.error) return [whyNot(d), true];
    if (new TextEncoder().encode(this.text.value).length > MAX_BODY) return [say('tooLong'), true];
    if (this.failed) return [say('readFailed'), true, again()];
    const t = this.view.talks, w = t?.watch;
    if (this.talk?.waiting && w?.state === 'none') return [say('leftWaiting'), false, copyButton('', say('copyAsk'), say('askToWatch'))];
    const line = watchLine(t);
    if (!this.talk?.waiting) return [line];
    const s = this.talk.waiting_since && span(this.talk.waiting_since);
    return [line + say('sep') + (s ? say('waitingFor', s) : say('waiting'))];
  }

  drawField() {
    const [words, bad, extra] = this.state(), shut = !!this.shut(), text = this.text.value;
    if (this.status.textContent !== words) this.status.textContent = words;
    this.status.classList.toggle('bad', !!bad);
    // The same button stays, not to lose the focus.
    if (this.extra.textContent !== (extra?.textContent ?? '') && this.extra.textContent !== say('copied')) this.extra.replaceChildren(...(extra ? [extra] : []));
    this.text.readOnly = shut || !!this.draft.state;
    this.text.hidden = shut && !text;
    this.go.hidden = shut;
    this.go.disabled = !this.canSend();
  }

  canSend() {
    const text = this.text.value;
    return !!text.trim() && !this.draft.state && !this.shut() && this.view.link === 'ok' && !!this.view.talks && new TextEncoder().encode(text).length <= MAX_BODY;
  }

  async send() {
    if (!this.canSend()) return;
    this.draft = { ...this.draft, state: 'sending', error: '' };
    this.drawField();
    if (await ask({ type: 'say', ...this.at, text: this.text.value })) return;
    // The worker was stopped on the way: asking wakes it, and it finds out what became of it.
    const d = await ask({ type: 'draft', ...this.at });
    if (d) this.take(d, false);
  }
}
