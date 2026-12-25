// The browser's side of internal/wire's TestChromeBrowser, with the real host:
//
//   node real.mjs <the extension's folder> <the script Chrome starts> <the thread begun in the TUI>
//
// It writes what others are to do (watch, heard, answer, resolve, resolve the last) and reads a line
// when it is done.
import assert from 'node:assert/strict';
import readline from 'node:readline';
import { hashOf } from './github.mjs';
import { launch, until } from './lib.mjs';

const [ext, native, thread] = process.argv.slice(2);
const lines = readline.createInterface({ input: process.stdin })[Symbol.asyncIterator]();
const agent = async what => {
  console.log(what);
  assert.equal((await lines.next()).value, 'done');
};

const browser = await launch({ ext, native, files: [['b.go', [['+', 0, 1, 'parser'], ['~', 1, 2, 'ほかの行']]]] });
try {
  const page = await browser.openPage('https://github.com/octo/hello/pull/2');
  const panel = await browser.openPanel(page);
  assert.ok(await panel.has('なぜ parser だけ?'), await panel.text());
  assert.match(await panel.text('.card'), /^b\.go\s+1 行目\s+なぜ parser だけ\?\s+返事待ち/);
  assert.ok((await panel.text('#where')).startsWith('octo/hello #2 ・ 見張っている agent が見つかりません'));
  assert.equal((await browser.badge(page))[0], '');

  await agent('watch');
  assert.ok(await panel.has('octo/hello #2 ・ 見張り中: claude-code', '#where'), await panel.text());

  await panel.click(`.row[data-thread="${thread}"]`);
  assert.ok(await panel.has('なぜ parser だけ?', '.talk'));
  await panel.type('続けて聞きます');
  await panel.click('button.p');
  assert.ok(await panel.has('続けて聞きます', '.talk'), await panel.text());
  assert.equal(await panel.value(), '');
  await agent('heard');

  // The answer comes while the talk is not in sight: the list and the icon tell.
  await panel.click('button', '一覧');
  await agent('answer');
  assert.ok(await panel.has('新しい答え', '.card'), await panel.text());
  assert.ok(await until(async () => (await browser.badge(page))[0] === '1'));
  assert.equal((await browser.badge(page))[1], 'yugao: 新しい答えのある会話 1 件');
  await panel.click('.row');
  assert.ok(await panel.has('1 行だから\n<b>です</b>', '.talk'));
  assert.ok(await until(async () => (await browser.badge(page))[0] === ''));

  // Under the line in the diff: the same talk, and the flower goes on with it.
  await page.goto('https://github.com/octo/hello/pull/2/changes?ui=new');
  const cell = `td[data-line-anchor="diff-${hashOf('b.go')}R1"]`, frame = await browser.frame(page, 'なぜ parser だけ?');
  assert.ok(await frame.has('1 行だから\n<b>です</b>', '.talk'));
  await browser.flower(page, cell);
  assert.ok(await until(() => frame.eval(`document.activeElement === document.querySelector('textarea')`)));
  assert.equal(browser.frames(page).length, 1);
  // Resolved, it is folded, and the flower begins another.
  await agent('resolve');
  assert.ok(await frame.has('解決済み'), await frame.text());
  await browser.flower(page, cell);
  const fresh = await browser.frame(page, '1 行目について');
  assert.ok(await until(() => fresh.eval(`!document.querySelector('textarea').hidden`)), await fresh.text());
  await fresh.type('花からの質問');
  await fresh.click('button.p');
  assert.ok(await fresh.has('花からの質問', '.talk'), await fresh.text());
  await panel.click('button', '一覧');
  assert.ok(await panel.has('花からの質問'), await panel.text());
  // A line GitHub shows that is not in the diff here.
  await browser.flower(page, `td[data-line-anchor="diff-${hashOf('b.go')}R2"]`);
  await browser.frame(page, '差分に入っていない行には聞けません');
  assert.equal(browser.frames(page).length, 3);

  // A line chosen in the panel, in the diff as the host reads it here. The talk on it is gone on with.
  await panel.click('#foot button', '行を選んで聞く');
  assert.ok(await panel.has('手元の差分', '#where'), await panel.text());
  await panel.click('.row', 'b.go');
  assert.ok(await panel.when(`document.querySelector('.line.add .code')?.textContent === 'parser' && !!document.querySelector('.line.add .mark')`), await panel.text());
  await panel.click('.line[data-i]', 'parser');
  assert.ok(await panel.has('花からの質問', '.talk'), await panel.text());
  await panel.type('パネルで続ける');
  await panel.click('button.p');
  assert.ok(await panel.has('パネルで続ける', '.talk'), await panel.text());
  // Once that one is resolved, a question is begun on the line, with no line of the page read.
  await agent('resolve the last');
  await panel.click('.head button', '行');
  assert.ok(await panel.when(`!!document.querySelector('.line.add') && !document.querySelector('.line .mark')`), await panel.text());
  await panel.click('.line[data-i]', 'parser');
  assert.ok(await panel.when(`open?.checked?.ok && !document.querySelector('textarea').hidden`), await panel.text());
  await panel.type('パネルからの質問');
  await panel.click('button.p');
  assert.ok(await panel.has('パネルからの質問', '.talk'), await panel.text());
  assert.ok(await panel.when(`!!open.at.thread`));
  assert.deepEqual(browser.said, []);
} finally {
  await browser.close();
}
process.exit(0);
