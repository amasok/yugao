// The browser's side of internal/wire's TestChromeBrowser, with the real host:
//
//   node real.mjs <the extension's folder> <the script Chrome starts> <the thread begun in the TUI>
//
// It writes what the agent is to do (watch, heard, answer) and reads a line when it is done.
import assert from 'node:assert/strict';
import readline from 'node:readline';
import { launch, until } from './lib.mjs';

const [ext, native, thread] = process.argv.slice(2);
const lines = readline.createInterface({ input: process.stdin })[Symbol.asyncIterator]();
const agent = async what => {
  console.log(what);
  assert.equal((await lines.next()).value, 'done');
};

const browser = await launch({ ext, native });
try {
  const page = await browser.openPage('https://github.com/octo/hello/pull/2/files');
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
  assert.ok(await panel.has('答えあり', '.card'), await panel.text());
  assert.ok(await until(async () => (await browser.badge(page))[0] === '1'));
  assert.equal((await browser.badge(page))[1], 'yugao: 新しい答えのある会話 1 件');
  await panel.click('.row');
  assert.ok(await panel.has('1 行だから\n<b>です</b>', '.talk'));
  assert.ok(await until(async () => (await browser.badge(page))[0] === ''));
  assert.deepEqual(browser.said, []);
} finally {
  await browser.close();
}
process.exit(0);
