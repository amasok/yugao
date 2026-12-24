// The browser's side of internal/wire's TestChromeGitHub, which .github/workflows/chrome-github.yml
// runs every day: the extension on GitHub's own page of one pull request, not signed in, with
// the real host (design-page.md 5.2). It only reads: two pages are opened, nothing is sent.
//
//   node github_live.mjs <the extension's folder> <the script Chrome starts>
//
// It ends with 0 (all is read), 1 (something is not), or 75 (GitHub's page could not be opened,
// so nothing is known). What it writes of the page is made harmless (show).
import { hashOf } from './github.mjs';
import { launch } from './lib.mjs';

const UNKNOWN = 75;
const REPO = 'amasok/yugao', PR = 322;
// Merged on 2026-12-24, and all of its files (TestChromeGitHub has its base and head).
const PATHS = ['internal/app/withdraw.go', 'internal/app/withdraw_test.go', 'internal/store/withdrawn.go', 'internal/store/withdrawn_test.go'];
// The lines looked at, of the first file, from the bottom up: a frame put under one does not
// move those still to come. left: the number an unchanged line has before the change. fromLeft: pressed in its left column, so
// only where there are two (a line of its own: the new screens have one mark for both columns).
const LINES = [
  { kind: 'unchanged', side: 'R', line: 218, left: 213, fromLeft: true, text: '\tfor _, w := range ws {' },
  { kind: 'unchanged', side: 'R', line: 217, left: 212, text: '\tvar out []string' },
  { kind: 'deleted', side: 'L', line: 208, text: '\t\tif o.ApprovalKind == outbox.ApprovalReview && o.ApprovedAt.After(approved) {' },
  { kind: 'added', side: 'R', line: 92, text: '\t\tif approved := reviewApprovedAt(ops); at.Before(approved) {' },
];
const HASH = hashOf(PATHS[0]);
const markText = (side, line) => `diff-${HASH}${side}${line}`;

class Unknown extends Error {}

// show is words of the page (or of an error, which may hold some) for the log: no control
// characters, no newline, not too long.
const show = s => JSON.stringify(String(s).slice(0, 400)).replace(/[\p{C}\p{Zl}\p{Zp}]/gu, c => `\\u{${c.codePointAt(0).toString(16)}}`);

// open opens the diff, and keeps the answers of GitHub's that were errors.
async function open(browser, split) {
  const page = await browser.context.newPage(), bad = [];
  page.on('response', r => {
    const u = new URL(r.url());
    if (r.status() >= 400 && bad.length < 10) bad.push(`${r.status()} ${show(u.origin + u.pathname)}`);
  });
  const url = `https://github.com/${REPO}/pull/${PR}/files?diff=${split ? 'split' : 'unified'}`;
  let r;
  try {
    r = await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 60000 });
  } catch (e) {
    if (e.name === 'TimeoutError' || /net::ERR_(INTERNET|NAME|CONNECTION|TIMED_OUT|NETWORK|ADDRESS|SSL|HTTP2|QUIC|EMPTY|SOCKET)/.test(e.message)) throw new Unknown(show(e.message));
    throw e;
  }
  const status = r?.status() ?? 0;
  if (status === 429 || status >= 500) throw new Unknown(`GitHub answered ${status}`);
  if (status !== 200) throw new Error(`GitHub answered ${status} for ${url}`);
  if (!new RegExp(`^/${REPO}/pull/${PR}/(files|changes)$`).test(new URL(page.url()).pathname)) throw new Error(`GitHub went on to ${show(page.url())}`);
  return { page, bad };
}

// look reads the page by itself, without the extension, for the log to tell which of the marks
// the extension goes by (design-page.md 2.1) is no longer there. It gives what is wrong.
const look = (page, split) => page.evaluate(({ files, lines, split }) => {
  const wrong = [], MARK = /^diff-([0-9a-f]{64})([LR])(\d+)$/;
  const cells = [...document.querySelectorAll('td[id^="diff-"], td[data-line-anchor]')];
  const isNew = c => c.hasAttribute('data-line-anchor');
  const markOf = c => isNew(c) ? c.getAttribute('data-line-anchor') : c.id;
  const marks = cells.map(markOf), good = marks.filter(m => MARK.test(m));
  const form = cells.some(isNew) ? 'new' : cells.length ? 'classic' : 'none';
  if (!good.length) {
    wrong.push(['the mark of a line (diff-<64 digits><L|R><line>)', 'some', marks.length ? `others: ${marks.slice(0, 3).join(' ')}`
      : `none; ${document.querySelectorAll('table').length} tables, ${document.querySelectorAll('td').length} cells, title ${document.title}`]);
    return { form, wrong };
  }
  const hashes = new Set(good.map(m => MARK.exec(m)[1]));
  for (const [path, hash] of files) if (!hashes.has(hash)) wrong.push([`the 64 digits of ${path} (SHA-256 of the path)`, hash, `not on the page, which has ${[...hashes].join(' ')}`]);
  for (const { kind, name, side, line, left, text, mark } of lines) {
    const own = cells.filter(c => markOf(c) === mark);
    if (!own.length) {
      wrong.push([`${name}: the mark`, mark, `not on the page, which has ${good.filter(m => m.startsWith(mark.slice(0, 69))).length} of this file`]);
      continue;
    }
    const row = own[0].closest('tr'), all = [...row?.cells ?? []];
    const code = all.filter(c => c.matches('td[data-line-anchor], td.blob-code') && c.getAttribute('data-diff-cell') !== 'empty' && !c.matches('.empty-cell'));
    // Two columns: an unchanged line has its code in both, the others in one, next to an empty one.
    const want = split && kind === 'unchanged' ? 2 : 1;
    if (code.length !== want) wrong.push([`${name}: the cells of code in the row (${split ? 'two columns' : 'one column'})`, want, code.length]);
    if (!!row && split !== (all.length === 4)) wrong.push([`${name}: the cells of the row (${split ? 'two columns' : 'one column'})`, split ? 4 : 3, all.length]);
    for (const c of code) {
      const inner = isNew(c) ? c.querySelector('code')?.lastElementChild : c.querySelector('.blob-code-inner');
      if (!inner) wrong.push([`${name}: the element of the text`, isNew(c) ? 'the last in <code>' : '.blob-code-inner', `not in ${c.outerHTML}`]);
      else if (inner.textContent !== text) wrong.push([`${name}: the text`, text, inner.textContent]);
    }
    const numbers = isNew(own[0]) ? all.map(c => [c.getAttribute('data-diff-side') === 'left' ? 'L' : 'R', c.getAttribute('data-line-number')])
      : all.filter(c => c.matches('td.blob-num')).map(c => [MARK.exec(c.id)?.[2], c.getAttribute('data-line-number')]);
    for (const [s, n] of [[side, line], ...(left ? [['L', left]] : [])]) {
      const got = numbers.filter(x => x[0] === s && x[1]).map(x => x[1]);
      if (!got.length || got.some(x => Number(x) !== n)) wrong.push([`${name}: the number on the side ${s}`, n, numbers.map(x => x.join('')).join(' ')]);
    }
  }
  return { form, wrong };
}, { split, files: PATHS.map(p => [p, hashOf(p)]), lines: LINES.map(l => ({ ...l, name: `${l.kind} line ${l.side}${l.line}`, mark: markText(l.side, l.line) })) });

// cellOf is the selector of a line's code in a column, in either form of the page.
const cellOf = (side, line, column = side) =>
  `td[id="${markText(side, line)}"] ~ td.blob-code, td[data-line-anchor="${markText(side, line)}"][data-diff-side="${column === 'L' ? 'left' : 'right'}"]`;

// refusal asks the host about the line itself, with the rows the extension reads now: which rule
// of design-page.md 2.3 it breaks.
const refusal = (browser, spot) => browser.worker.evaluate(async ({ repo, pr, spot }) => {
  for (const t of await chrome.tabs.query({})) {
    const w = await chrome.tabs.sendMessage(t.id, { type: 'line?', repo, pr, spot }).catch(() => null);
    if (!w?.rows) continue;
    const [, side, line, hash] = /^([LR])(\d+):(.*)$/.exec(spot), rows = w.rows.map(r => ({ side, ...r }));
    const r = await call('check', { repo, pr, places: [{ hash, side, line: Number(line), rows }] }).catch(e => ({ error: String(e?.message ?? e) }));
    return { answer: r, rows };
  }
  return { rows: null };
}, { repo: REPO, pr: PR, spot }).catch(e => ({ error: e.message }));

// press has the flower on a line open the field, which it does once the host found the line to be
// the one in the diff here. It gives what is wrong.
async function press(browser, page, { side, line, column }) {
  const sel = cellOf(side, line, column), cell = page.locator(sel).first();
  if (!await browser.changing(page, () => cell.count())) return 'its cell of code is not on the page';
  // The new screens mark an unchanged line as the right side's, in both columns.
  const mark = await cell.evaluate(c => c.getAttribute('data-line-anchor') ?? '');
  const [s, n] = /([LR])(\d+)$/.exec(mark)?.slice(1) ?? [side, line];
  await cell.evaluate(c => c.scrollIntoView({ block: 'center' }));
  if (!await browser.point(page, sel)) return 'the flower does not come up';
  const before = browser.frames(page).length;
  await browser.flower(page, sel);
  const words = `${n} 行目について`;
  if (!await browser.changing(page, () => browser.frames(page).length > before)) return 'the frame does not open';
  const frame = await browser.frame(page, words).catch(e => e);
  if (frame instanceof Error) return `the frame is not for the line: ${show(frame.message)}`;
  if (await frame.when(`!document.querySelector('textarea').hidden`)) return '';
  return `the check does not pass: the frame says ${show(await frame.text())}; the host, asked again: ${show(JSON.stringify(await refusal(browser, `${s}${n}:${HASH}`)))}`;
}

// view does all on one page, and writes all that is wrong with it.
async function view(browser, split) {
  const name = split ? 'two columns' : 'one column', { page, bad } = await open(browser, split);
  const wrong = [];
  // The rows may come after the page.
  await browser.changing(page, () => page.evaluate(mark => !!document.querySelector(`td[id="${mark}"], td[data-line-anchor="${mark}"]`), markText('R', 217)));
  const { form, wrong: marks } = await look(page, split);
  for (const [what, want, got] of marks) wrong.push(`${what}: want ${show(want)}, the page has ${show(got)}`);
  const all = LINES.filter(l => split || !l.fromLeft).map(l => {
    if (!l.fromLeft) return { ...l, name: `${l.kind} line ${l.side}${l.line}` };
    // The classic screen marks the left column with the number before the change.
    return form === 'new' ? { ...l, column: 'L', name: `${l.kind} line R${l.line}, from the left` } : { side: 'L', line: l.left, name: `${l.kind} line L${l.left}` };
  });
  for (const l of all) {
    const w = await press(browser, page, l).catch(e => show(e.message));
    if (w) wrong.push(`${l.name}: ${w}`);
    else console.log(`ok: ${name}, ${l.name}: the flower, the frame, the check`);
  }
  console.log(`${wrong.length ? 'NOT ok' : 'ok'}: ${name} (GitHub's ${form} screen)`);
  for (const w of wrong) console.log(`  ${w}`);
  if (wrong.length && bad.length) console.log(`  errors GitHub answered: ${bad.join(', ')}`);
  await page.close();
  return !wrong.length;
}

const [ext, native] = process.argv.slice(2);
const browser = await launch({ ext, native });
let code = 1;
try {
  // GitHub's own pages in the place of the made up ones: only read, and only what they are drawn with.
  await browser.context.unrouteAll();
  await browser.context.route(u => u.protocol !== 'chrome-extension:', r => {
    const q = r.request(), host = new URL(q.url()).hostname;
    const drawn = host === 'github.com' || host === 'github.githubassets.com' && ['script', 'stylesheet'].includes(q.resourceType());
    return q.method() === 'GET' && drawn ? r.continue() : r.abort();
  });
  // Both, even when the first is wrong or cannot be opened: the log tells whether it is of one of
  // them, and what is wrong with one is not lost when the other cannot be opened.
  let wrong = false, unknown = false;
  for (const split of [false, true]) {
    try {
      if (!await view(browser, split)) wrong = true;
    } catch (e) {
      if (e instanceof Unknown) unknown = true;
      else wrong = true;
      console.log(e instanceof Unknown ? `could not look: ${e.message}` : `NOT ok: ${show(e.message)}`);
    }
  }
  if (browser.said.length) {
    wrong = true;
    console.log(`NOT ok: the extension wrote in its console: ${browser.said.map(show).join(', ')}`);
  }
  code = wrong ? 1 : unknown ? UNKNOWN : 0;
} catch (e) {
  console.log(`NOT ok: ${show(e.message)}`);
} finally {
  await browser.close();
}
process.exit(code);
