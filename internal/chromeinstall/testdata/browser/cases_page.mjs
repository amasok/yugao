// What the extension puts in GitHub's pages, on made up ones of the four forms (github.mjs):
// the flower, the frames under the lines, the comparison with the diff here, the switch, the
// mark for lines that cannot be read, and what the page's own scripts can do (nothing).
//
//   npm run chrome:page [-- <part of a case's name>]
import assert from 'node:assert/strict';
import fs from 'node:fs';
import attacks from './cases_page_attack.mjs';
import { FILES, hashOf } from './github.mjs';
import { FakeHost, launch, tempDir, until, within, word } from './lib.mjs';

const URL42 = 'https://github.com/acme/tasknote/pull/42/files';
const FORMS = { classic: '', 'classic, two columns': '?split=1', new: '?ui=new', 'new, two columns': '?ui=new&split=1' };
const F = hashOf('filter.go'), G = hashOf('filter_test.go');
const MOD = process.platform === 'darwin' ? 'Meta+Enter' : 'Control+Enter';

// cell is the selector of a line's code, in the column of its side (or another).
function cell(query, hash, side, line, column = side) {
  const half = column === 'L' ? 'left' : 'right';
  if (query.includes('ui=new')) return `td[data-line-anchor="diff-${hash}${side}${line}"][data-diff-side=${half}]`;
  return `tr:has(> [id="diff-${hash}${side}${line}"]) > td.blob-code${query.includes('split') ? `[data-split-side=${half}]` : ''}`;
}

const talk = (hash, line, side = 'R') => ({ path: hash === F ? 'filter.go' : 'filter_test.go', hash, line, side, local: true });
const sample = () => ({
  places: { th_a: talk(F, 14), th_b: talk(G, 32) },
  items: {
    th_a: [word('user:tui', '日本語でも正しく比べられる?', 3), word('agent:mcp:claude-code', '<img src=x onerror=1>\n  はい', 1)],
    th_b: [word('user:tui', 'このテストで足りている?', 2)],
  },
});
const empty = () => ({ places: {}, items: {} });

// under is, for each frame in the page, the text of the row it is under.
const under = page => page.evaluate(() => [...document.querySelectorAll('tr.yugao-row')].map(r => {
  let p = r.previousElementSibling;
  while (p?.matches('.yugao-row')) p = p.previousElementSibling;
  return p?.innerText.replace(/\s+/g, ' ').trim();
}));
// theirs is GitHub's page without what is ours.
const theirs = page => page.evaluate(() => {
  const d = document.documentElement.cloneNode(true);
  for (const e of d.querySelectorAll('tr.yugao-row, #yugao-ask')) e.remove();
  return d.outerHTML;
});
// rows is how many frames are put in the page, open or not.
const rows = page => page.evaluate(() => document.querySelectorAll('tr.yugao-row').length);
const FIELD = `!document.querySelector('textarea').hidden`, FOCUSED = `document.activeElement === document.querySelector('textarea')`;
const badgeIs = (browser, page, text) => until(async () => (await browser.badge(page))?.[0] === text);

const cases = {
  // Each kind of line, in each form of the page: the flower, the check, the question, the answer.
  ...Object.fromEntries(Object.entries(FORMS).map(([form, query]) => [`a question on every kind of line: ${form}`, { pr: empty, query, async f({ browser, page, host }) {
    const before = await theirs(page);
    const two = query.includes('split');
    const lines = [[F, 'R', 14, 'R'], [F, 'L', 13, 'L'], [F, 'R', 12, 'R'], [G, 'R', 32, 'R'], [F, 'R', 11, 'R'], ...(two ? [[F, 'R', 10, 'L']] : [])];
    for (const [hash, side, line, column] of lines) {
      const at = `${side}${line} ${column}`, n = host.of('ask').length;
      // The classic page's left column has its own number for the same line.
      const sel = query.includes('ui=new') || column === side ? cell(query, hash, side, line, column) : cell(query, hash, column, line);
      await browser.flower(page, sel);
      const frame = await browser.frame(page, `${line} 行目について claude-code に質問`);
      assert.ok(await frame.when(FIELD), `${at}: ${await frame.text()}`);
      assert.equal(host.of('ask').length, n);
      await frame.type(`${at} の質問`);
      await frame.press(MOD);
      assert.ok(await host.until(() => host.of('ask').length === n + 1), `${at}: ${await frame.text()}`);
      const { place } = host.of('ask').at(-1);
      const own = query.includes('ui=new') || column === side ? side : column;
      assert.deepEqual([place.hash, place.side, place.line], [hash, own, line], at);
      const text = FILES.find(([p]) => hashOf(p) === hash)[1].find(r => r[side === 'L' ? 1 : 2] === line && '+- '.includes(r[0]) && r[0] !== (side === 'L' ? '+' : '-'))[3];
      assert.equal(place.rows[0].text, text, at);
      assert.ok(await frame.has(`${at} の質問`, '.talk'), await frame.text());
      assert.ok(await browser.changing(page, () => browser.frames(page).length === n + 1));
      assert.equal(await frame.value(), '');
    }
    const thread = Object.keys(host.prs['acme/tasknote#42'].items)[0];
    host.say('acme/tasknote', 42, thread, 'agent:mcp:claude-code', '<b>答え</b>\n    字下げ');
    host.changed('acme/tasknote', 42);
    const frame = await browser.frame(page, '<b>答え</b>');
    assert.equal(await frame.eval(`document.querySelectorAll('.item')[1].querySelector('.body').textContent`), '<b>答え</b>\n    字下げ');
    // Nothing of GitHub's was changed.
    assert.equal(await theirs(page), before);
  } }])),

  'talks are under their lines from the start': { async f({ browser, page, host }) {
    const a = await browser.frame(page, '日本語でも'), b = await browser.frame(page, 'このテストで');
    const rows = await under(page);
    assert.ok(rows.length === 2 && rows[0].endsWith('strings.ToLower(q))') && rows[1].endsWith('区別している</b>")'), String(rows));
    assert.match(await a.text('.bar'), /filter\.go 14 行目\s+1 往復\s+手元だけ\s+畳む/);
    assert.match(await b.text('.status'), /^見張り中: claude-code ・ 返事待ち 2 分$/);
    assert.equal(await a.eval(`document.querySelectorAll('.talk img').length`), 0);
    // The frame is as high as what is in it.
    await browser.placed(page);
    assert.ok(await until(async () => { // the height is in a closed root, which tells of no change
      const inside = await a.eval(`document.getElementById('main').getBoundingClientRect().height`);
      const row = await page.evaluate(() => document.querySelector('tr.yugao-row > td > div').getBoundingClientRect().height);
      return Math.abs(inside - row) <= 1;
    }));
    assert.equal(host.of('check').length, 1);
  } },

  'a line that has a talk goes on with it': { async f({ browser, page, host }) {
    await browser.frame(page, '日本語でも');
    host.prs['acme/tasknote#42'].places.th_gh = { ...talk(F, 12), local: undefined };
    host.prs['acme/tasknote#42'].items.th_gh = [word('user:tui', 'GitHub のスレッド', 5)];
    host.changed('acme/tasknote', 42);
    await browser.frame(page, 'GitHub のスレッド');
    await browser.flower(page, cell('', F, 'R', 14));
    const frame = await browser.frame(page, '日本語でも');
    assert.ok(await frame.when(FOCUSED));
    assert.equal(browser.frames(page).length, 3);
    // Not with one that is on GitHub: that is not only here. Its frame comes the way another one
    // of the flower before would have: there is none but it.
    await browser.flower(page, cell('', F, 'R', 12));
    await browser.frame(page, '12 行目について');
    assert.equal(browser.frames(page).length, 4);
    assert.equal(await rows(page), 4);
  } },

  'fold, open, and esc': { async f({ browser, page, host }) {
    const a = await browser.frame(page, '日本語でも');
    await a.click('button', '畳む');
    assert.ok(await a.has('答えあり'), await a.text());
    assert.match(await a.text(), /答えあり\s+「日本語でも正しく比べられる\?」\s+手元だけ/);
    // It stays so when the page is loaded again, and the other is not folded.
    await page.reload();
    const again = await browser.frame(page, '「日本語でも');
    await (await browser.frame(page, 'このテストで')).has('続けて聞く');
    await again.click('button.bar');
    assert.ok(await again.when(FOCUSED));
    // Esc folds a talk; what is written stays.
    await again.type('書きかけ');
    await again.press('Escape');
    assert.ok(await again.has('「日本語でも'));
    await again.click('button.bar');
    assert.equal(await again.value(), '書きかけ');
    // A new question: folded with words, gone without.
    await browser.flower(page, cell('', F, 'R', 12));
    const q = await browser.frame(page, '12 行目について');
    await q.type('まだ途中');
    await q.press('Escape');
    assert.ok(await q.has('書きかけ'), await q.text());
    assert.ok((await q.text()).includes('「まだ途中」'));
    await page.reload();
    const back = await browser.frame(page, '「まだ途中」');
    await back.click('button.bar');
    assert.equal(await back.value(), 'まだ途中');
    await back.f.locator('textarea').fill('');
    await back.press('Escape');
    assert.ok(await browser.changing(page, async () => browser.frames(page).length === 2 && (await under(page)).length === 2));
    assert.equal(host.of('ask').length + host.of('say').length, 0);
  } },

  'resolved talks, and the third on a line, are folded': { async f({ browser, page }) {
    // Each is drawn: its first words are told of.
    for (const words of ['済んだ話', '3 つ目', '別の行', '日本語でも', 'このテストで']) await browser.frame(page, words);
    assert.equal(browser.frames(page).length, 5);
    const texts = await browser.texts(page);
    const folded = texts.filter(t => !t.includes('畳む'));
    assert.equal(folded.length, 2, JSON.stringify(texts));
    assert.ok(folded.some(t => t.includes('解決済み') && t.includes('済んだ話')) && folded.some(t => t.includes('3 つ目')));
    // Line 12, then the three of line 14 in the order they were begun, then the other file's.
    assert.deepEqual((await under(page)).map(t => t.includes('strings.ToLower(q)')), [false, true, true, true, false]);
  }, pr() {
    const pr = sample();
    for (const [id, first, line, state] of [['th_1', '済んだ話', 14, 'resolved'], ['th_2', '3 つ目', 14, 'open'], ['th_3', '別の行', 12, 'open']]) {
      pr.places[id] = { ...talk(F, line), state };
      pr.items[id] = [word('user:tui', first, 5), word('agent:cli', 'はい', 4)];
    }
    return pr;
  } },

  'a talk opened by hand is folded when it is resolved later, and stays open when opened again': { async f({ browser, page, host }) {
    const frame = await browser.frame(page, '日本語でも');
    await frame.click('button', '畳む');
    await frame.click('button.bar');
    assert.ok(await frame.has('畳む'));
    host.prs['acme/tasknote#42'].places.th_a.state = 'resolved';
    host.changed('acme/tasknote', 42);
    assert.ok(await frame.has('解決済み'), await frame.text());
    assert.ok(!(await frame.text()).includes('畳む'));
    await frame.click('button.bar');
    assert.ok(await frame.has('畳む'));
    host.say('acme/tasknote', 42, 'th_a', 'agent:cli', 'あとから来た答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await frame.has('あとから来た答え', '.talk')); // read after the frame was drawn again
    assert.ok((await frame.text()).includes('畳む'));
  } },

  // ---- Refused, so that no question is on another line -----------------------------------------

  ...Object.fromEntries([
    ['the screen is one line off', files => files.map(([p, rows]) => [p, rows.map(([k, l, r, t], i) => [k, l, r, rows[i + 1]?.[3] ?? t])]), F, 14, 'この行は手元の差分と合いません'],
    ['the same } one line off', files => files.map(([p, rows]) => [p, rows.map(([k, l, r, t]) => [k, l, r && r > 32 ? r + 1 : r, t])]), G, 34, 'この行は手元の差分と合いません'],
    ['a file that is not in the diff here', files => files.map(([p, rows]) => [`other/${p}`, rows]), hashOf('other/filter.go'), 14, 'この行は手元の差分と合いません'],
    ['a line shown around the diff', files => files, F, 17, '差分に入っていない行には聞けません'],
  ].map(([name, change, hash, line, words]) => [`refused: ${name}`, { files: change(FILES), async f({ browser, page, host }) {
    await browser.flower(page, cell('', hash, 'R', line));
    const frame = await browser.frame(page, words);
    assert.equal(await frame.eval(`document.querySelector('textarea').hidden && document.querySelector('button.p').hidden`), true);
    assert.equal(host.of('ask').length, 0);
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].items).length, 2);
  } }])),

  'refused: the diff here became another meanwhile': { async f({ browser, page, host }) {
    await browser.flower(page, cell('', F, 'R', 12));
    const frame = await browser.frame(page, '12 行目について');
    await frame.type('古い差分への質問');
    host.hook = q => q.cmd === 'ask' && q.head_oid === 'c'.repeat(40) ? { error: 'moved' } : undefined;
    await frame.press(MOD);
    assert.ok(await frame.has('手元の差分が新しくなりました', '.status'), await frame.text());
    assert.equal(await frame.value(), '古い差分への質問');
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].items).length, 2);
    host.hook = null;
    await frame.click('button', 'もう一度確かめる');
    assert.ok(await frame.when(`!document.querySelector('button.p').disabled`));
    await frame.press(MOD);
    assert.ok(await frame.has('古い差分への質問', '.talk'));
  } },

  'the line changed on the screen after the field was opened: not asked': { async f({ browser, page, host }) {
    await browser.flower(page, cell('', F, 'R', 12));
    const frame = await browser.frame(page, '12 行目について');
    await frame.type('この行の質問');
    await page.evaluate(sel => { document.querySelector(sel).querySelector('.blob-code-inner').textContent = 'ほかの行'; }, cell('', F, 'R', 12));
    await frame.press(MOD);
    assert.ok(await frame.has('手元の差分と合いません', '.status'), await frame.text());
    assert.equal(await frame.value(), 'この行の質問');
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].items).length, 2);
  } },

  'a talk whose line is another on the screen is in the panel only': { async f({ browser, page }) {
    await browser.frame(page, 'このテストで');
    const panel = await browser.openPanel(page);
    assert.ok(await panel.has('14 行目 ・ 画面の行と合わない'), await panel.text());
    assert.equal(browser.frames(page).length, 1);
  }, files: FILES.map(([p, rows]) => [p, rows.map(([k, l, r, t]) => [k, l, r, r === 14 ? `${t} ` : t])]) },

  'cut while asking: asked once, and the frame is the talk': { async f({ browser, page, host }) {
    await browser.flower(page, cell('', F, 'R', 12));
    const frame = await browser.frame(page, '12 行目について');
    await frame.type('届いていた質問');
    host.hook = async q => {
      if (q.cmd !== 'ask') return undefined;
      host.hook = null;
      await host.answer(q);
      host.cut();
      return null;
    };
    await frame.press(MOD);
    assert.ok(await frame.has('届いていた質問', '.talk'), await frame.text());
    assert.equal(await frame.value(), '');
    // A question on another line goes every way the first would go again: only its own is added.
    await browser.flower(page, cell('', F, 'R', 11));
    const next = await browser.frame(page, '11 行目について');
    assert.ok(await next.when(FIELD));
    await next.type('次の質問');
    await next.press(MOD);
    assert.ok(await next.has('次の質問', '.talk'), await next.text());
    assert.deepEqual(host.of('ask').map(q => q.body), ['届いていた質問', '次の質問']);
    assert.equal(browser.frames(page).length, 4);
    assert.equal(await rows(page), 4);
  } },

  // ---- A line chosen in the panel, and the frame under the same line -------------------------------

  'written under a line, the question is in the panel on that line too; sent from both, it is asked once': { pr: empty, async f({ browser, page, host }) {
    await browser.flower(page, cell('', F, 'R', 12));
    const frame = await browser.frame(page, '12 行目について');
    assert.ok(await frame.when(FIELD));
    await frame.type('枠で書いた質問');
    const panel = await browser.openPanel(page);
    await panel.click('#foot button', '行を選んで聞く');
    await panel.click('.row', 'filter.go');
    await panel.click('.line[data-i]', 'func match');
    assert.ok(await panel.valued('枠で書いた質問'), await panel.text());
    assert.ok(await panel.when('open.checked?.ok'));
    // Both have come to the worker before the first is answered.
    const go = host.hold('ask');
    await Promise.all([frame.press(MOD), panel.eval(`document.querySelector('button.p').click()`)]);
    await Promise.all([frame.heard(), panel.heard()]);
    assert.ok(await host.until(() => host.of('ask').length === 1));
    await go();
    // Asked from the panel, with no lines of the page, the page compares the line itself and puts the talk under it again.
    const again = await browser.frame(page, '1 往復');
    for (const p of [again, panel]) assert.ok(await p.has('枠で書いた質問', '.talk'), await p.text());
    for (const p of [again, panel]) assert.ok(await p.valued(''));
    assert.equal(host.of('ask').length, 1);
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].items).length, 1);
    assert.equal(await rows(page), 1);
  } },

  'asked under the line, the panel that had the line open goes on in the same talk': { pr: empty, async f({ browser, page, host }) {
    const panel = await browser.openPanel(page);
    await panel.click('#foot button', '行を選んで聞く');
    await panel.click('.row', 'filter.go');
    await panel.click('.line[data-i]', 'func match');
    assert.ok(await panel.when('open.checked?.ok'), await panel.text());
    await browser.flower(page, cell('', F, 'R', 12));
    const frame = await browser.frame(page, '12 行目について');
    assert.ok(await frame.when(FIELD));
    await frame.type('枠からの質問');
    await frame.press(MOD);
    assert.ok(await frame.has('枠からの質問', '.talk'), await frame.text());
    assert.ok(await panel.has('枠からの質問', '.talk'), await panel.text());
    const [thread] = Object.keys(host.prs['acme/tasknote#42'].items);
    assert.equal(await panel.eval('open.at.thread'), thread);
    await panel.type('パネルで続ける');
    await panel.click('button.p');
    assert.ok(await frame.has('パネルで続ける', '.talk'), await frame.text());
    assert.deepEqual([host.of('ask').length, host.of('say').map(q => q.thread)], [1, [thread]]);
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].items).length, 1);
    // A question written in the panel shows under its line, with the place and no more told to the page.
    await panel.click('.head button', '行');
    await panel.click('.line[data-i]', '// match');
    assert.ok(await panel.when('open.checked?.ok'), await panel.text());
    await panel.type('パネルで書いた');
    const under10 = await browser.frame(page, '10 行目について');
    assert.ok(await under10.valued('パネルで書いた'));
    assert.deepEqual(await browser.worker.evaluate(() => [...lastPage.values()].map(s => JSON.parse(s).slots.map(x => Object.keys(x).join())).flat()), ['id,hash,side,line', 'id,hash,side,line']);
  } },

  'the frame and the panel, at once: one word': { async f({ browser, page, host }) {
    const frame = await browser.frame(page, '日本語でも'), panel = await browser.openPanel(page);
    await panel.click('.row', '14 行目');
    await panel.eval(`document.querySelector('textarea').blur()`); // the user is in the frame
    await frame.type('なぜ');
    assert.ok(await panel.valued('なぜ'));
    await panel.setValue('なぜ?');
    await page.evaluate(() => document.activeElement?.blur());
    // Both have come to the worker before the first is answered.
    const go = host.hold('say');
    await Promise.all([frame.press(MOD), panel.eval(`document.querySelector('button.p').click()`)]);
    await Promise.all([frame.heard(), panel.heard()]);
    assert.ok(await host.until(() => host.of('say').length === 1));
    await go();
    for (const p of [frame, panel]) assert.ok(await p.has('なぜ', '.talk'), await p.text());
    for (const p of [frame, panel]) assert.ok(await p.valued(''));
    assert.equal(host.of('say').length, 1);
  } },

  // ---- GitHub draws its page anew --------------------------------------------------------------

  'the rows made anew: the frame comes back, with the words and the focus': { clock: true, async f({ browser, page }) {
    const frame = await browser.frame(page, '日本語でも');
    await frame.type('途中まで');
    // The page is told a moment later that the frame has the focus, and github.js looks then.
    assert.ok(await browser.changing(page, () => page.evaluate(() => !!document.activeElement?.closest('tr.yugao-row'))));
    await browser.settle(page, 500);
    const redraw = () => page.evaluate(() => {
      const t = document.querySelector('tbody'), html = [...t.rows].filter(r => !r.matches('.yugao-row')).map(r => r.outerHTML).join('');
      t.innerHTML = html;
    });
    await redraw();
    const again = await browser.frame(page, '日本語でも');
    assert.ok(await again.valued('途中まで'));
    assert.ok(await again.when(FOCUSED));
    // Folded away and opened by GitHub: the whole table goes and comes.
    await page.evaluate(() => { const t = document.querySelector('table'); globalThis.at = t.parentElement; globalThis.kept = t; t.remove(); });
    await browser.settle(page, 500);
    assert.equal(browser.frames(page).length, 1);
    await page.evaluate(() => at.append(kept));
    const last = await browser.frame(page, '日本語でも');
    assert.ok(await last.valued('途中まで'));
    assert.equal(browser.frames(page).length, 2);
    assert.equal((await under(page)).length, 2);
  } },

  'frames taken away over and over are left alone': { clock: true, async f({ browser, page }) {
    await browser.frame(page, '日本語でも');
    await page.evaluate(() => {
      globalThis.gone = 0;
      new MutationObserver(() => { for (const r of document.querySelectorAll('tr.yugao-row')) { r.remove(); gone++; } }).observe(document.body, { childList: true, subtree: true });
      document.body.append('.');
    });
    await browser.settle(page, 6000);
    const n = await page.evaluate(() => gone);
    assert.ok(n >= 5 && n <= 14, String(n)); // two frames
    await browser.settle(page, 60000, 5000);
    assert.equal(await page.evaluate(() => gone), n);
  } },

  'moving to another screen, and back': { async f({ browser, page, host }) {
    host.prs['acme/tasknote#7'] = { places: { th_a: talk(F, 12) }, items: { th_a: [word('user:tui', '7 の質問', 1)] } };
    await browser.frame(page, '日本語でも');
    await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/42'));
    assert.ok(await browser.changing(page, () => browser.frames(page).length === 0));
    assert.ok(await browser.bare(page, cell('', F, 'R', 12)));
    await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/7/changes'));
    await browser.frame(page, '7 の質問');
    assert.equal(browser.frames(page).length, 1);
    // The diff of one commit is another one.
    await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/42/changes/0123456'));
    assert.ok(await browser.changing(page, () => browser.frames(page).length === 0));
    const panel = await browser.openPanel(page);
    assert.ok(await panel.has('新しい質問は、差分の全体の画面の花か、下の「行を選んで聞く」から聞けます'));
    await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/42/files'));
    await browser.frame(page, '日本語でも');
  } },

  // ---- The switch --------------------------------------------------------------------------------

  'hidden, answered, and shown again; in every tab, and kept': { async f({ browser, page, host }) {
    const before = await theirs(page);
    const other = await browser.openPage(`${URL42}?ui=new`);
    await browser.frame(other, '日本語でも');
    await page.bringToFront();
    const frame = await browser.frame(page, 'このテストで');
    await frame.type('隠す前の書きかけ');
    const panel = await browser.openPanel(page);
    const knob = () => panel.eval(`document.querySelector('[role=switch]').getAttribute('aria-checked')`);
    assert.ok(await panel.has('花のボタンと、行の下の質問'));
    assert.equal(await knob(), 'true');
    await panel.click('[role=switch]');
    assert.ok(await panel.has('隠しています。質問と答えは残っています'));
    assert.equal(await knob(), 'false');
    for (const p of [page, other]) assert.ok(await browser.changing(p, async () => (await under(p)).length === 0 && browser.frames(p).length === 0));
    assert.equal(await theirs(page), before);
    assert.equal(await page.evaluate(() => document.querySelectorAll('[class*=yugao], [id*=yugao]').length), 0);
    assert.ok(await browser.bare(page, cell('', F, 'R', 12)));
    assert.ok(await badgeIs(browser, page, 'off'));
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '隠している間の答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(browser, page, '1'));
    assert.match((await browser.badge(page))[1], /新しい答えのある会話 1 件\nyugao: GitHub のページには出していません/);
    assert.ok(await panel.has('新しい答え', '.card:nth-of-type(2)'), await panel.text());
    // The shortcut does the same.
    await browser.worker.evaluate(() => chrome.commands.onCommand.dispatch('toggle-visible'));
    const back = await browser.frame(page, '隠している間の答え');
    assert.ok(await back.valued('隠す前の書きかけ'));
    await browser.frame(other, '日本語でも');
    assert.ok(await badgeIs(browser, page, ''));
    assert.equal(await knob(), 'true');
  } },

  'the switch pressed before the panel knows of the tab hides': { async f({ browser, page }) {
    await browser.frame(page, '日本語でも');
    const panel = await browser.openPanel(page);
    // As soon as it is drawn, before any answer of the worker.
    await panel.send('Page.addScriptToEvaluateOnNewDocument', { source: `addEventListener('DOMContentLoaded', () => document.querySelector('[role=switch]').click());` });
    await panel.send('Page.reload');
    assert.ok(await browser.changing(page, () => browser.frames(page).length === 0));
    assert.ok(await panel.has('隠しています'));
  } },

  // ---- A tab not in sight ------------------------------------------------------------------------

  // Playwright has every tab in sight: what a tab that is not does not do is taken away here.
  'opened in a tab not in sight: the frames stay, with no height told': { clock: true, async f({ browser, page, host }) {
    await browser.context.addInitScript(() => { if (location.protocol === 'chrome-extension:') globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }; });
    const other = await browser.openPage(`${URL42}?ui=new`);
    await browser.frame(other, '日本語でも');
    await browser.frame(other, 'このテストで');
    const reads = host.of('read').length, rows = await other.evaluate(() => { globalThis.first = document.querySelector('tr.yugao-row'); return document.querySelectorAll('tr.yugao-row').length; });
    assert.equal(rows, 2);
    await browser.settle(other, 26000, 1000); // over the tries of a frame that does not open
    assert.equal(browser.frames(other).length, 2);
    assert.ok(await other.evaluate(() => first.isConnected));
    assert.equal(host.of('read').length, reads);
    assert.equal(browser.frames(page).length, 2);
  } },

  'frames that could not open are tried again when the tab is looked at': { clock: true, async f({ browser }) {
    await browser.worker.evaluate(() => { globalThis.redeem = fromFrame.redeem; fromFrame.redeem = () => null; });
    const other = await browser.openPage(`${URL42}?ui=new`);
    // Both are put there four times, five seconds each.
    for (let i = 0; i < 4; i++) {
      assert.ok(await browser.changing(other, () => other.evaluate(() => document.querySelectorAll('tr.yugao-row:not([data-old])').length === 2)), String(i));
      await other.evaluate(() => { for (const r of document.querySelectorAll('tr.yugao-row')) r.dataset.old = ''; });
      await browser.settle(other, 5000, 1000);
    }
    assert.equal(await rows(other), 0); // given up
    await browser.settle(other, 60000, 5000);
    assert.equal(await rows(other), 0);
    assert.equal(browser.frames(other).length, 0);
    await browser.worker.evaluate(() => { fromFrame.redeem = redeem; });
    await other.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await browser.frame(other, '日本語でも');
  } },

  'a folded talk is opened while the talks cannot be read': { async f({ browser, page, host }) {
    const frame = await browser.frame(page, '日本語でも');
    await frame.click('button.q', '畳む');
    assert.ok(await frame.when(`!document.querySelector('button.bar').hidden`));
    // As after the worker began again: what was read is not known any more.
    host.prs['acme/tasknote#42'] = 'failed';
    await browser.worker.evaluate(() => { for (const p of prs.values()) { p.view = undefined; p.last = undefined; } });
    host.changed('acme/tasknote', 42);
    assert.ok(await frame.when('view.error'));
    await frame.click('button.bar');
    assert.ok(await frame.when(`document.querySelector('button.bar').hidden`));
  } },

  // ---- GitHub changed its screen -----------------------------------------------------------------

  'no line can be read: the mark, and the panel goes on': { query: '?marks=none', clock: true, async f({ browser, page, host }) {
    const before = await theirs(page), panel = await browser.openPanel(page);
    assert.ok(await panel.has('filter_test.go'));
    // Ten seconds after github.js began to look: not a second before, whatever the machine takes.
    const [left, at] = await browser.inPage(page, `clock.waiting(2001).then(async () => {
      clock.stop();
      const left = await clock.waiting(2001);
      return [left, Date.now() + left - performance.timeOrigin];
    })`);
    assert.ok(at >= 10000 && left <= 10010, `${left} ${at}`);
    await browser.settle(page, left - 1000);
    assert.equal((await browser.badge(page))[0], '');
    await browser.settle(page, 1000);
    assert.ok(await badgeIs(browser, page, '!'));
    assert.match((await browser.badge(page))[1], /^GitHub の画面が変わったようです。アイコンを押すと会話を続けられます$/);
    assert.ok(await panel.has('行を読めません'));
    for (const words of ['差分が空のとき・全部畳んでいるときにも出ます', 'TUI でも読めます']) assert.ok((await panel.text()).includes(words), words);
    await panel.click('.row', '32 行目');
    await panel.type('続けて聞く');
    await panel.click('button.p');
    assert.ok(await panel.has('続けて聞く', '.talk'));
    assert.equal(host.of('say').length, 1);
    assert.equal(await theirs(page), before);
    assert.equal((await under(page)).length, 0);
    // The answer elsewhere is told beside it.
    host.say('acme/tasknote', 42, 'th_a', 'agent:cli', '補足');
    host.changed('acme/tasknote', 42);
    assert.ok(await until(async () => /画面が変わった[^]*新しい答えのある会話 1 件/.test((await browser.badge(page))[1])));
    assert.equal((await browser.badge(page))[0], '!');
    // A line that can be read takes it away.
    await page.goto(URL42);
    assert.ok(await until(async () => (await browser.badge(page))?.[0] !== '!'));
  } },

  'marks of a wrong form are none': { async f({ browser, page, host }) {
    await browser.frame(page, '日本語でも');
    assert.ok(await browser.point(page, cell('', F, 'R', 12))); // a good one has the flower
    // Heard after github.js, which listened first.
    await page.evaluate(() => document.addEventListener('mouseover', e => { globalThis.over = e.target; }, { capture: true }));
    const bad = [`diff-${F}R0`, `diff-${F.slice(1)}R12`, `diff-${F}X12`, `diff-${F}R12x`, `diff-${F}R1234567890`, `diff-${F.toUpperCase()}R12`];
    for (const id of bad) {
      await page.evaluate(([sel, id]) => {
        const row = document.querySelector(sel)?.parentElement ?? globalThis.row;
        globalThis.row = row;
        for (const c of row.querySelectorAll('.blob-num')) c.removeAttribute('id');
        row.querySelector('.blob-num:nth-child(2)').id = id;
      }, [cell('', F, 'R', 12), id]);
      await page.mouse.move(5, 5);
      const b = await page.evaluate(() => { const r = row.cells[2].getBoundingClientRect(); return [r.x + 200, r.y + 5]; });
      await page.mouse.move(...b);
      assert.equal(await page.evaluate(() => row.contains(over)), true, id);
      assert.equal(await page.evaluate(() => !!document.getElementById('yugao-ask')), false, id);
    }
    assert.equal(host.of('ask').length, 0);
  } },

  // ---- What the page can do -------------------------------------------------------------------------

  'the page cannot press, read or make a frame': { clock: true, async f({ browser, page, host }) {
    await browser.frame(page, '日本語でも');
    const id = new URL(browser.worker.url()).host;
    await browser.point(page, cell('', F, 'R', 12));
    await page.evaluate(async id => {
      const host = document.getElementById('yugao-ask'), row = document.querySelector('tr.yugao-row'), box = row.querySelector('div');
      host.click();
      for (const type of ['pointerdown', 'mousedown', 'mouseup', 'click']) host.dispatchEvent(new MouseEvent(type, { bubbles: true, composed: true, clientX: 30, clientY: 200 }));
      const heard = globalThis.heard = [];
      addEventListener('message', e => heard.push(e.data));
      for (let i = 0; i < frames.length; i++) frames[i].postMessage({ type: 'view', to: 'pages' }, '*');
      const f = document.createElement('iframe');
      f.src = `chrome-extension://${id}/frame.html#${'0'.repeat(32)}`;
      const over = new Promise(r => { f.onload = r; });
      document.body.append(f);
      await over; // refused, or not
    }, id);
    // What any of that began is over.
    await browser.settle(page, 1000);
    assert.equal(await rows(page), 2);
    const got = await page.evaluate(() => {
      const host = document.getElementById('yugao-ask'), row = document.querySelector('tr.yugao-row'), box = row.querySelector('div');
      let inside = '';
      try { inside = frames[0].document.body.innerText; } catch { inside = 'no'; }
      let where = '';
      try { where = frames[0].location.href; } catch { where = 'no'; }
      return { roots: [host.shadowRoot, box.shadowRoot], srcs: [...row.querySelectorAll('iframe')].length, inside, where, heard, html: row.outerHTML };
    });
    assert.deepEqual({ ...got, html: '' }, { roots: [null, null], srcs: 0, inside: 'no', where: 'no', heard: [], html: '' });
    assert.ok(!/日本語|chrome-extension|#[0-9a-f]{32}/.test(got.html), got.html);
    assert.equal((await browser.texts(page)).filter(Boolean).length, 2);
    assert.equal(host.of('ask').length, 0);
    assert.equal(host.of('check').length, 1); // the talks' lines only: the flower was not pressed
    // The iframe taken out and put back by the page asks for another ticket, and shows the same.
    await page.evaluate(() => { const r = document.querySelector('tr.yugao-row'), p = r.parentElement, n = r.nextSibling; r.remove(); p.insertBefore(r, n); });
    await browser.frame(page, '日本語でも');
  } },

  'a ticket is for one frame, once, in its tab, for ten seconds': { clock: true, async f({ browser, page }) {
    await browser.frame(page, '日本語でも');
    const got = await browser.worker.evaluate(async () => {
      clock.stop();
      const tab = Number(Object.keys(kept.tabs)[0]), s = documentId => ({ tab: { id: tab }, documentId }), ask = { repo: 'acme/tasknote', pr: 42 };
      const page = { tab: { id: tab }, documentId: 'p' }, t = () => fromPage.ticket({ ...ask, id: 'th_a' }, page);
      const once = t(), late = t(), last = t(), other = t();
      const out = [!!fromFrame.redeem({ ticket: once }, s('a')), fromFrame.redeem({ ticket: once }, s('b')), fromFrame.redeem({ ticket: other }, { tab: { id: tab + 1 }, documentId: 'c' }),
        fromFrame.redeem({ ticket: other }, s('c'))];
      await clock.ahead(10000);
      out.push(!!fromFrame.redeem({ ticket: last }, s('g')));
      await clock.ahead(1);
      out.push(fromFrame.redeem({ ticket: late }, s('d')), fromFrame.redeem({ ticket: '__proto__' }, s('e')), fromFrame.redeem({}, s('f')));
      out.push(fromPage.ticket({ ...ask, id: 'th_none' }, page), fromPage.ticket({ ...ask, pr: 7, id: 'th_a' }, page), fromPage.ticket({ ...ask, id: `R1:${'0'.repeat(63)}` }, page));
      out.push(fromFrame.view({}, s('b')));
      return out;
    });
    assert.deepEqual(got, [true, null, null, null, true, ...Array(7).fill(null)]);
  } },

  'lines past 4 KiB are cut at a letter': { files: [['filter.go', [[' ', 1, 1, 'a'], ['+', 0, 2, `${'あ'.repeat(3000)}`], [' ', 2, 3, `a${'あ'.repeat(3000)}`]]]], pr: empty, async f({ browser, page, host }) {
    host.files = [['filter.go', [[' ', 1, 1, 'a'], ['+', 0, 2, `${'あ'.repeat(3000)}`], [' ', 2, 3, `a${'あ'.repeat(3000)}`]]]];
    await browser.flower(page, cell('', F, 'R', 2));
    const frame = await browser.frame(page, '2 行目について');
    assert.ok(await frame.when(FIELD), await frame.text());
    assert.deepEqual(host.of('check')[0].places[0].rows.map(r => [r.line, Buffer.byteLength(r.text), r.cut]), [[2, 4095, true], [1, 1, undefined], [3, 4096, true]]);
  } },
};

Object.assign(cases, attacks({ F, G, MOD, URL42, FIELD, cell, under, rows, empty, sample }));

// run runs one case. clock: the case moves the time on for github.js, the worker and the frames.
async function run(name, { f, query = '', files, pr = sample, clock }) {
  const host = await new FakeHost().start(), dir = tempDir();
  host.prs['acme/tasknote#42'] = pr();
  let browser = await launch({ dir, native: host.script, files, clock });
  try {
    await browser.worker.evaluate(() => { WAITS.fill(50); });
    const page = await browser.openPage(URL42 + query);
    assert.ok(await within(120000, f({ host, browser, page }).then(() => true)), 'the case does not end');
    assert.deepEqual(browser.said.filter(s => !s.includes('chrome-extension://') || s.includes('exception')), []);
  } catch (e) {
    console.error(`  what the host heard: ${host.heard.map(q => q.cmd).join(' ')}\n  consoles: ${browser.said.join('\n')}`);
    throw e;
  } finally {
    await browser.close();
    host.close();
  }
}

// Hidden stays hidden when the browser is started again.
async function restart() {
  const host = await new FakeHost().start(), dir = tempDir();
  host.prs['acme/tasknote#42'] = sample();
  try {
    let browser = await launch({ dir, native: host.script, clock: true });
    const first = await browser.openPage(URL42);
    await browser.frame(first, '日本語でも');
    await browser.worker.evaluate(() => setVisible(false));
    assert.ok(await browser.changing(first, () => browser.frames(first).length === 0));
    await browser.context.close();
    browser = await launch({ dir, native: host.script, ext: browser.ext, clock: true }); // from the same folder
    const page = await browser.openPage(URL42);
    assert.ok(await badgeIs(browser, page, 'off'));
    await browser.settle(page, 3000);
    assert.equal(await rows(page), 0);
    assert.equal(browser.frames(page).length, 0);
    await browser.close();
  } finally {
    host.close();
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  }
}

const only = process.argv[2] ?? '';
const all = [...Object.entries(cases).map(([name, c]) => [name, () => run(name, c)]), ['hidden, over a restart of the browser', restart]].filter(([n]) => n.includes(only));
let failed = 0;
// Three browsers at a time: most of the time is waiting.
await Promise.all([0, 1, 2].map(async () => {
  for (let c; (c = all.shift());) {
    try {
      await c[1]();
      console.log(`ok   ${c[0]}`);
    } catch (e) {
      failed++;
      console.log(`FAIL ${c[0]}\n${e.stack}`);
    }
  }
}));
process.exit(failed ? 1 : 0);
