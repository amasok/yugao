'use strict';
// The one file that reads and writes GitHub's HTML (design-page.md 2・3 章): it reads the lines
// of a pull request's diff, puts the flower button on the one under the pointer, and keeps the
// frames of the talks under theirs. It presses none of GitHub's buttons, and changes, moves or
// takes away none of its elements: it only adds the button and a table row for each frame.
//
// What is said in a talk never comes here. The frames are pages of the extension's own, in a
// closed shadow root, opened with a ticket the worker gives for one use.

(() => {
  // ---- Reading a line (2.1) ------------------------------------------------------------------

  // The new screens have a line's mark on the cell of its code, the classic ones on the cells
  // of the numbers to its left. Names made by GitHub's build are not looked at.
  const MARK = /^diff-([0-9a-f]{64})([LR])([1-9]\d{0,8})$/;
  const CODE = 'td[data-line-anchor], td.blob-code';
  const ROW_BYTES = 4096, FAR = 5000;

  const markOf = s => {
    const m = MARK.exec(s ?? '');
    return m && { hash: m[1], side: m[2], line: Number(m[3]) };
  };
  const same = (a, b) => a.hash === b.hash && a.side === b.side && a.line === b.line;
  const markText = at => `diff-${at.hash}${at.side}${at.line}`;
  const spotOf = at => `${at.side}${at.line}:${at.hash}`; // the worker's name for the line

  const isNew = cell => cell.hasAttribute('data-line-anchor');
  const codeCells = row => [...row.cells ?? []].filter(c => c.matches(CODE));

  // marksOf are the marks of a cell of code, the one a comment on it would be on first.
  function marksOf(cell) {
    if (isNew(cell)) return [markOf(cell.getAttribute('data-line-anchor'))].filter(Boolean);
    const out = [];
    for (let c = cell.previousElementSibling; c?.matches('td.blob-num'); c = c.previousElementSibling) {
      const m = markOf(c.id);
      if (m) out.push(m);
    }
    return out;
  }

  // textOf is the code in the cell, without the + or - before it (null: there is none).
  function textOf(cell) {
    const e = isNew(cell) ? cell.querySelector('code')?.lastElementChild : cell.querySelector('.blob-code-inner');
    return e ? e.textContent : null;
  }

  const isSide = (cell, side) => cell.getAttribute('data-diff-side') === (side === 'L' ? 'left' : 'right');
  const number = s => /^\s*[1-9]\d{0,8}\s*$/.test(s ?? '') ? Number(s) : 0;

  // lineOn is the line of the file hash a row has on a side: [its number, its cell].
  function lineOn(row, hash, side) {
    const cells = codeCells(row).filter(c => marksOf(c)[0]?.hash === hash);
    for (const c of cells) {
      if (!isNew(c)) {
        const m = marksOf(c).find(m => m.side === side);
        if (m) return [m.line, c];
      } else if (cells.length > 1) {
        // Two columns: the mark of an unchanged line's left cell is the right side's, with
        // another number. The cell's own side and number are what they are.
        const n = isSide(c, side) && number(c.getAttribute('data-line-number'));
        if (n) return [n, c];
      } else {
        const m = marksOf(c)[0];
        if (m.side === side) return [m.line, c];
        // One column: the numbers of both sides are in the two cells before.
        const before = [...row.cells].slice(0, [...row.cells].indexOf(c));
        const cell = before.length === 2 && before[side === 'L' ? 0 : 1];
        const n = cell && number(cell.getAttribute('data-line-number') ?? cell.textContent);
        if (n) return [n, c];
      }
    }
    return null;
  }

  const encoder = new TextEncoder(), room = new Uint8Array(ROW_BYTES);
  function rowText(line, text) {
    const { read } = encoder.encodeInto(text, room);
    return read < text.length ? { line, text: text.slice(0, read), cut: true } : { line, text };
  }

  // readRows are the lines on the page the host compares: the one at, in the row, and those next
  // to it on the same side (null: it cannot be read).
  function readRows(row, at) {
    const mine = codeCells(row).filter(c => marksOf(c).some(m => same(m, at)));
    const cell = mine.find(c => isSide(c, at.side)) ?? mine[0], text = cell ? textOf(cell) : null;
    if (text === null) return null;
    const out = [rowText(at.line, text)];
    for (const [next, want] of [['previousElementSibling', at.line - 1], ['nextElementSibling', at.line + 1]]) {
      // Comments, frames, and the lines of the other side only are passed over.
      for (let r = row[next], n = 0; r && n < FAR; r = r[next], n++) {
        const [line, c] = lineOn(r, at.hash, at.side) ?? [];
        if (!line) continue;
        const t = line === want ? textOf(c) : null;
        if (t !== null) out.push(rowText(line, t));
        break;
      }
    }
    return out;
  }

  // lineAt is the line el is in: its mark, and the cell of its code.
  function lineAt(el) {
    let cell = el?.closest?.('td');
    while (cell && !cell.matches(CODE)) cell = cell.nextElementSibling; // from a line's number
    const at = cell && !frames.has(cell.parentElement) && marksOf(cell)[0];
    return at && textOf(cell) !== null ? { at, cell } : null;
  }

  // findRows are the rows of the lines ats, by markText, in one look at the page.
  function findRows(ats) {
    const out = new Map(), left = new Set(ats.map(markText));
    for (const m of left) {
      const cell = document.getElementById(m);
      if (!cell?.matches('td.blob-num')) continue;
      out.set(m, cell.parentElement);
      left.delete(m);
    }
    if (!left.size) return out;
    for (const cell of document.querySelectorAll('td[data-line-anchor]')) {
      const m = cell.getAttribute('data-line-anchor');
      if (!left.delete(m)) continue;
      out.set(m, cell.parentElement);
      if (!left.size) break;
    }
    return out;
  }
  const findRow = at => findRows([at]).get(markText(at)) ?? null;

  function anyLine() {
    let n = 0;
    for (const cell of document.querySelectorAll(CODE)) {
      if (lineAt(cell)) return true;
      if (++n >= 500) return false;
    }
    return false;
  }

  // ---- What is known -------------------------------------------------------------------------

  // at: the pull request on the screen, {key, repo, pr} (key "": no diff of one).
  // slots: by id, where a frame is to be: {id, at, mine, focus, host, row, frame, height, sig,
  //   fit, times, stopped, placing, open}. mine: a question the user writes here; fit: the line
  //   is the one the talk is on (sig: the lines it was found with); times: when it went away.
  let at = { key: '' }, on = false, asked = 0, fresh = true;
  let read = false, unread = false, since = 0;
  let known = 0; // which reading of the talks the slots are of (0: they could not be read)
  let fitting = false, fitAt = 0, fitWait = 0, userAt = 0;
  let stopped = false;
  const slots = new Map(), frames = new WeakMap(); // by row, its slot

  const LONG = 10000, TIMES = 5; // a frame gone this often in this time is left alone

  // guard has nothing of ours break GitHub's page: after an error all is taken away, and the
  // worker told.
  const guard = f => (...a) => {
    if (stopped) return undefined;
    try {
      const r = f(...a);
      return r instanceof Promise ? r.catch(fail) : r;
    } catch {
      return fail();
    }
  };

  function stop() {
    stopped = true;
    clearTimeout(timer);
    observer.disconnect();
    clear();
  }

  function fail() {
    stop();
    try {
      chrome.runtime.sendMessage({ type: 'rows', repo: at.repo, pr: at.pr, read: false, broken: true }).catch(() => {});
    } catch {
      // The extension is gone.
    }
  }

  // send asks the worker, of the pull request on the screen (null: no answer).
  async function send(m) {
    if (!chrome.runtime?.id) { // the extension was reloaded or taken away
      stop();
      return null;
    }
    try {
      return await chrome.runtime.sendMessage({ repo: at.repo, pr: at.pr, ...m });
    } catch {
      return null;
    }
  }

  // ---- When to look --------------------------------------------------------------------------

  let timer = 0, due = Infinity, pace = 100;
  function wake(ms) {
    const time = Date.now() + ms;
    if (stopped || time >= due) return;
    clearTimeout(timer);
    due = time;
    timer = setTimeout(() => {
      due = Infinity;
      pass();
    }, ms);
  }
  const observer = new MutationObserver(() => wake(pace));

  // pass looks at the page once and puts right what is not. It changes nothing when all is.
  const pass = guard(() => {
    const start = performance.now(), here = globalThis.yugaoHere();
    const key = here.diff ? `${here.repo}#${here.pr}` : '';
    if (key !== at.key) {
      clear();
      at = { key, repo: here.repo, pr: here.pr };
      on = read = unread = false;
      since = asked = fitAt = fitWait = known = 0;
      observer.disconnect();
      if (key) observer.observe(document.documentElement, { childList: true, characterData: true, attributes: true, attributeFilter: ['id', 'data-line-anchor'], subtree: true });
    }
    if (!key) return;
    if (!asked) askPage();
    if (!on) return;
    look();
    place();
    // A page that is slow to look at is looked at less often.
    pace = Math.min(2000, Math.max(100, 20 * (performance.now() - start)));
  });

  const askPage = guard(async () => {
    const n = asked = Date.now(), was = at, m = await send({ type: 'page', fresh });
    if (at !== was) return;
    if (m) {
      fresh = false;
      apply(m);
    } else if (asked === n) { // the worker does not have this page yet
      asked = 0;
      wake(1000);
    }
  });

  // look tells the worker whether the lines can be read, ten seconds after the page is there.
  function look() {
    if (read) return;
    if (anyLine()) {
      read = true;
      unread = false;
      send({ type: 'rows', read: true });
      return;
    }
    if (document.readyState !== 'complete' || unread) return;
    since ||= Date.now();
    const rest = since + 10000 - Date.now();
    if (rest > 0) return wake(rest + 10);
    unread = true;
    send({ type: 'rows', read: false });
  }

  // ---- The frames ----------------------------------------------------------------------------

  // apply takes what the worker says is to be shown.
  function apply(m) {
    if (m.repo !== at.repo || m.pr !== at.pr) return;
    if (m.visible !== on) {
      on = m.visible;
      since = 0;
      unread = false;
      for (const s of slots.values()) reset(s);
      if (!on) hide();
    }
    const now = new Map();
    for (const x of m.slots) {
      const s = slots.get(x.id) ?? { id: x.id, at: { hash: x.hash, side: x.side, line: x.line }, times: [], mine: x.id === spotOf(x) };
      if (!same(s.at, x)) { // the talk moved to another line
        takeAway(s);
        Object.assign(s, { at: { hash: x.hash, side: x.side, line: x.line }, sig: '' });
      }
      now.set(x.id, s);
    }
    for (const [id, s] of slots) {
      if (now.has(id)) continue;
      // One the user has open goes when the frame says so. While the talks cannot be read, those
      // there stay, and their frames say why.
      if (s.mine || !m.known) now.set(id, s);
      else takeAway(s);
    }
    slots.clear();
    for (const [id, s] of now) slots.set(id, s);
    // The records here changed, and the diff may have: what did not match may now.
    if (m.known && m.known !== known) for (const s of slots.values()) if (s.fit === false) s.fit = undefined;
    known = m.known;
    if (on) wake(0);
  }

  const reset = s => Object.assign(s, { times: [], stopped: false });

  function takeAway(s) {
    s.row?.remove();
    s.row = s.host = s.frame = null;
  }

  function hide() {
    for (const s of slots.values()) takeAway(s);
    flower.remove();
    hovered = null;
  }

  function clear() {
    hide();
    slots.clear();
  }

  // place puts the frames under their lines, those that are gone again.
  function place() {
    const rows = findRows([...slots.values()].map(s => s.at)), ask = [], order = [...slots.values()];
    for (const s of order) {
      if (s.row && !s.row.isConnected) wentAway(s);
      if (s.stopped) continue;
      const row = rows.get(markText(s.at)), lines = row && readRows(row, s.at);
      if (!lines) {
        takeAway(s);
        continue;
      }
      if (!s.mine) {
        const sig = JSON.stringify(lines);
        if (s.sig !== sig) {
          if (s.text !== lines[0].text) takeAway(s); // another line: not under it until it is found to be the one
          Object.assign(s, { sig, text: lines[0].text, fit: undefined });
        }
        if (s.fit === undefined) ask.push({ id: s.id, rows: lines });
        if (s.fit === false) takeAway(s);
        if (!s.fit) continue;
      }
      if (s.row && !isUnder(s, row)) wentAway(s);
      if (!s.row && !s.stopped) put(s);
      else if (s.host) s.focused = document.activeElement === s.host;
    }
    if (ask.length) askFit(ask);
  }

  // isUnder: only frames are between the line's row and the one of s.
  function isUnder(s, row) {
    let r = s.row.previousElementSibling;
    while (r && frames.has(r)) r = r.previousElementSibling;
    return r === row;
  }

  // wentAway: GitHub drew the lines anew, or something takes the frame away. When that goes on
  // without the user doing anything, it is left to the side panel (3 章).
  function wentAway(s) {
    const now = Date.now();
    s.times = [...s.times.filter(t => t > userAt && now - t < LONG), now];
    s.focus ||= s.focused && document.activeElement === document.body; // the keys would be GitHub's
    s.focused = false;
    takeAway(s);
    if (s.times.length >= TIMES) s.stopped = true;
  }

  // askFit has the lines of the talks compared with the diff here, some at a time.
  async function askFit(ask) {
    const wait = fitAt - Date.now();
    if (fitting) return;
    if (wait > 0) return wake(wait);
    fitting = true;
    const some = ask.slice(0, 20), was = at, r = await send({ type: 'fit', slots: some });
    fitting = false;
    if (at !== was) return;
    for (const x of some) {
      const s = slots.get(x.id), fit = r?.fits?.[x.id];
      if (s && fit !== undefined && s.sig === JSON.stringify(x.rows)) s.fit = fit;
    }
    // The host takes 60 a minute, of all the tabs; one that refuses is asked less and less.
    fitWait = r && !r.error ? 0 : Math.min(r?.error === 'lost' ? 10000 : 60000, Math.max(2000, fitWait * 2));
    fitAt = Date.now() + (fitWait || 2000);
    wake(0);
    if (ask.length > some.length || fitWait) wake(fitWait || 2000);
  }

  // isDark goes by the page's own background, not by the names of its settings.
  function isDark() {
    for (const e of [document.body, document.documentElement]) {
      const c = getComputedStyle(e).backgroundColor.match(/[\d.]+/g)?.map(Number);
      if (c?.length >= 3 && c[3] !== 0) return c[0] * 0.3 + c[1] * 0.59 + c[2] * 0.11 < 128;
    }
    return matchMedia('(prefers-color-scheme: dark)').matches;
  }

  const put = guard(async s => {
    if (s.placing) return;
    s.placing = true;
    const was = at, focus = !!s.focus, ticket = await send({ type: 'ticket', id: s.id, focus });
    s.placing = false;
    const row = findRow(s.at);
    if (at !== was || !on || slots.get(s.id) !== s || !row || s.row) return;
    if (!ticket) return wake(2000);
    s.focus = false;
    build(s, row, ticket);
  });

  const source = (ticket, dark) => `${chrome.runtime.getURL('frame.html')}#${ticket}${dark ? '.dark' : ''}`;

  function build(s, line, ticket) {
    const row = document.createElement('tr'), cell = document.createElement('td'), host = document.createElement('div'), frame = document.createElement('iframe');
    const dark = isDark(), first = codeCells(line)[0], wide = line.getBoundingClientRect();
    const indent = wide.width > 700 ? Math.min(160, Math.max(12, first.getBoundingClientRect().left - wide.left)) : 12;
    row.className = 'yugao-row';
    cell.colSpan = Math.min(1000, Math.max(1, [...line.cells].reduce((n, c) => n + c.colSpan, 0)));
    cell.style.cssText = `padding:10px 12px 12px ${indent}px;white-space:normal;border-block:1px solid var(--borderColor-default, #d1d9e0);background:var(--bgColor-default, transparent)`;
    frame.title = 'yugao';
    frame.allow = 'clipboard-write';
    frame.style.cssText = `display:block;width:100%;max-width:820px;height:${s.height || 44}px;border:0;color-scheme:${dark ? 'dark' : 'light'}`;
    frame.src = source(ticket, dark);
    // When its row is taken out and put back, the frame is loaded again with a ticket already
    // used: it gets another.
    const again = guard(async () => {
      if (s.row !== row) return;
      wentAway(s);
      if (s.tries > 3) s.stopped = true;
      if (!s.stopped) await put(s);
    });
    let loads = 0;
    frame.addEventListener('load', guard(() => { if (++loads > 1) return again(); }));
    // One that did not open (its ticket ran out) is tried again, a few times, and then left to
    // the side panel.
    s.open = false;
    s.tries = (s.tries ?? 0) + 1;
    setTimeout(guard(() => { if (!s.open) return again(); }), 5000);
    host.attachShadow({ mode: 'closed' }).append(frame);
    cell.append(host);
    row.append(cell);
    Object.assign(s, { row, host, frame });
    frames.set(row, s);
    // After the frames of the same line that come before it.
    const order = [...slots.values()];
    let after = line;
    for (let r = line.nextElementSibling; frames.has(r) && order.indexOf(frames.get(r)) < order.indexOf(s); r = r.nextElementSibling) after = r;
    after.after(row);
  }

  // ---- The flower ----------------------------------------------------------------------------

  let hovered = null; // {at, cell}
  const flower = document.createElement('div');
  flower.id = 'yugao-ask';

  function drawFlower() {
    const ns = 'http://www.w3.org/2000/svg', svg = document.createElementNS(ns, 'svg'), button = document.createElement('button');
    svg.setAttribute('viewBox', '0 0 26 26');
    svg.setAttribute('aria-hidden', 'true');
    for (const [x, y, r, fill] of [[13, 6.5, 5, '#fff'], [19.5, 11, 5, '#fff'], [17, 18.5, 5, '#fff'], [9, 18.5, 5, '#fff'], [6.5, 11, 5, '#fff'], [13, 13, 3, '#b9a7ff']]) {
      const c = document.createElementNS(ns, 'circle');
      for (const [k, v] of Object.entries({ cx: x, cy: y, r, fill })) c.setAttribute(k, v);
      svg.append(c);
    }
    button.type = 'button';
    button.title = say('flowerTip');
    button.setAttribute('aria-label', say('flower'));
    button.append(svg);
    // Only a click of the user's own: one made by a script of the page does nothing.
    button.addEventListener('click', guard(e => { if (e.isTrusted && hovered) return press(hovered.at); }));
    const css = new CSSStyleSheet(), root = flower.attachShadow({ mode: 'closed' });
    css.replaceSync(`button { all: unset; box-sizing: border-box; display: flex; align-items: center; justify-content: center; width: 22px; height: 22px; border-radius: 6px; background: #2b2450; cursor: pointer; }
      button:hover { background: #5a47c4; } button:focus-visible { outline: 2px solid #b9a7ff; outline-offset: 1px; } svg { width: 17px; height: 17px; }`);
    root.adoptedStyleSheets = [css];
    root.append(button);
  }

  function point(hit) {
    hovered = hit;
    if (!hit) return flower.remove();
    const r = hit.cell.getBoundingClientRect();
    // To the right of GitHub's own button for a comment, which is at the cell's left edge.
    flower.style.cssText = `all:initial;position:absolute;z-index:30;left:${r.left + scrollX + 16}px;top:${r.top + scrollY + Math.min(r.height, 24) / 2 - 11}px`;
    if (!flower.isConnected) document.body.append(flower);
    return undefined;
  }

  // press opens the talk on the line, or the field for a new one.
  async function press(line) {
    const was = at, spot = spotOf(line), r = await send({ type: 'flower', id: spot });
    if (!r || at !== was || !on) return;
    let s = slots.get(r.id);
    if (s && !s.mine && !s.fit) s = null; // the line is not found to be its own yet
    if (!s) {
      s = slots.get(spot) ?? { id: spot, at: line, mine: true };
      slots.set(spot, s);
    }
    reset(s);
    s.tries = 0;
    if (s.row?.isConnected) return s.frame.focus();
    s.focus = true;
    wake(0);
  }

  // ---- What the worker says -------------------------------------------------------------------

  const heard = {
    page: apply,
    // became: the question was asked, and its frame is the new talk's from now on, when the
    // line is still as it was compared (rows): not in a tab with another there.
    became(m) {
      const s = slots.get(m.id), there = slots.get(m.thread);
      if (!s || m.repo !== at.repo || m.pr !== at.pr) return;
      slots.delete(m.id);
      if (there?.row) return takeAway(s);
      const lines = rowsNow(s), words = rows => JSON.stringify(rows?.map(r => [r.line, r.text]));
      const fit = lines && words(lines) === words(m.rows) || undefined;
      if (!fit) takeAway(s);
      Object.assign(s, { id: m.thread, mine: false, sig: JSON.stringify(lines), text: lines?.[0].text, fit });
      slots.set(m.thread, s);
      wake(0);
    },
    close(m) {
      const s = slots.get(m.id);
      if (!s?.mine || m.repo !== at.repo || m.pr !== at.pr) return;
      takeAway(s);
      slots.delete(m.id);
    },
    opened(m) {
      const s = slots.get(m.id);
      if (s?.frame) Object.assign(s, { open: true, tries: 0 });
    },
    height(m) {
      const s = slots.get(m.id);
      if (!s?.frame) return;
      s.height = Math.min(1600, Math.max(40, m.height));
      s.frame.style.height = `${s.height}px`;
    },
  };
  const rowsNow = s => {
    const row = findRow(s.at);
    return row && readRows(row, s.at);
  };

  chrome.runtime.onMessage.addListener((m, sender, reply) => {
    if (sender.id !== chrome.runtime.id || stopped) return;
    // line? is the worker's look at a line, as it is on the screen now.
    if (m?.type === 'line?') {
      guard(() => {
        const s = m.repo === at.repo && m.pr === at.pr && slots.get(m.spot);
        reply({ rows: s ? rowsNow(s) : null });
      })();
    } else if (Object.hasOwn(heard, m?.type)) {
      guard(heard[m.type])(m);
    }
  });

  // ---- The page ------------------------------------------------------------------------------

  const start = guard(() => {
    drawFlower();
    document.addEventListener('mouseover', guard(e => {
      if (e.target === flower) return;
      const hit = on && at.key ? lineAt(e.target) : null;
      if (hit || hovered) point(hit);
    }), { capture: true, passive: true });
    // Something scrolled that is not the page itself: the button would stay behind.
    document.addEventListener('scroll', guard(e => { if (hovered && e.target !== document) point(null); }), { capture: true, passive: true });
    for (const type of ['pointerdown', 'keydown', 'wheel', 'touchmove']) {
      addEventListener(type, e => { if (e.isTrusted) userAt = Date.now(); }, { capture: true, passive: true });
    }
    addEventListener('blur', guard(() => {
      for (const s of slots.values()) if (s.host) s.focused = document.activeElement === s.host;
      wake(50); // the element with the focus may be told only after this
    }));
    globalThis.navigation?.addEventListener('currententrychange', () => wake(0));
    addEventListener('popstate', () => wake(0));
    const again = () => {
      asked = 0;
      wake(0);
    };
    addEventListener('load', () => wake(0));
    document.addEventListener('visibilitychange', guard(() => { // what was missed meanwhile
      for (const s of slots.values()) if (s.tries > 3) Object.assign(reset(s), { tries: 0 });
      again();
    }));
    addEventListener('pageshow', guard(e => {
      if (!e.persisted) return;
      clear(); // the frames of before are no one's
      fresh = true;
      again();
    }));
    pass();
  });
  start();
})();
