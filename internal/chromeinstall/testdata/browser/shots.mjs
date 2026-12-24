// Takes pictures of the side panel (light and dark, Japanese and English) into a folder, to
// look at beside the design:
//
//   node internal/chromeinstall/testdata/browser/shots.mjs <folder>
import fs from 'node:fs';
import path from 'node:path';
import { FakeHost, launch, sleep, word } from './lib.mjs';

const out = process.argv[2];
if (!out) throw new Error('which folder?');
fs.mkdirSync(out, { recursive: true });

const sample = () => ({
  places: {
    th_a: { path: 'filter.go', line: 14, side: 'R' },
    th_b: { path: 'filter_test.go', line: 32, side: 'R' },
    th_c: { path: 'internal/store/very/long/path/that/does/not/fit/in/the/panel/migrations_test.go', line: 1204, side: 'L' },
    th_o: { path: 'old.go', line: 9, side: 'L', outdated: true },
  },
  items: {
    th_a: [word('user:tui', '日本語でも正しく比べられる?', 6), word('agent:mcp:claude-code', 'はい。strings.EqualFold は Unicode の単純な大文字小文字をそろえて比べます。\n\n全角と半角は別の文字のままです (ＡＢＣ と abc は一致しません)。', 4),
      word('user:chrome', 'それも一致させるには?', 2)],
    th_b: [word('user:tui', 'このテストで足りている?', 9), word('agent:mcp:claude-code', '空の文字列の場合が抜けています。', 8)],
    th_c: [word('user:tui', 'この行を消した理由は? 長い質問は一覧では 1 行に収めて、残りは会話を開くと読めるようにしてあります', 90), word('agent:cli', '使わないためです', 80)],
    th_o: [word('user:tui', '前の版の話', 90), word('agent:cli', 'はい', 80)],
    '': [word('user:tui', 'どこから読むとよい?', 60, { path: 'main.go', line: 3 }), word('agent:cli', 'filter.go から', 50)],
  },
});

for (const lang of ['ja', 'en']) {
  for (const dark of [false, true]) {
    const host = await new FakeHost().start();
    const browser = await launch({ native: host.script, dark, lang });
    try {
      const page = await browser.openPage('https://github.com/acme/tasknote/pull/42/files');
      const panel = await browser.openPanel(page);
      const shot = async name => {
        await sleep(400);
        await panel.shot(path.join(out, `${name}-${lang}${dark ? '-dark' : ''}.png`), { width: 420, height: 760 });
      };
      const back = lang === 'ja' ? '一覧' : 'List';
      const show = async pr => {
        host.prs['acme/tasknote#42'] = pr;
        host.changed('acme/tasknote', 42);
        await sleep(300);
      };
      await sleep(1000);
      await show(sample());
      await shot('list');
      await panel.click('.row', '14');
      await shot('talk');
      await panel.type('全角と半角も同じに扱いたいです。');
      await shot('talk-draft');
      await panel.setValue('');
      await panel.click('button', back);
      await panel.click('.row', '32');
      await shot('talk-answered');
      await panel.click('button', back);
      await show({ ...sample(), read_only: true, theirs: true });
      await shot('list-closed');
      await show({ ...sample(), theirs: true, watch: { state: 'none', names: [] } });
      await shot('list-theirs');
      await panel.click('.row', '14');
      await shot('talk-unwatched');
      await panel.click('button', back);
      await show({ places: {}, items: {} });
      await shot('empty');
      for (const kind of ['not_registered', 'no_change', 'store_new', 'failed']) {
        await show(kind);
        await shot(`state-${kind}`);
      }
      await show(sample());
      await browser.worker.evaluate(() => { WAITS.fill(20); });
      host.up = false;
      host.cut();
      await sleep(1500);
      await shot('state-lost');
      host.up = true;
      host.match = false;
      await panel.click('button', lang === 'ja' ? 'もう一度確かめる' : 'Check again');
      await sleep(500);
      await shot('state-version');
      await page.goto('https://github.com/acme/tasknote/pull/7');
      await shot('state-version-first');
      host.up = false;
      await panel.click('button', lang === 'ja' ? 'もう一度確かめる' : 'Check again');
      await sleep(1500);
      await shot('state-lost-first');
      await page.goto('https://github.com/acme/tasknote');
      await shot('no-pr');
    } finally {
      await browser.close();
      host.close();
    }
  }
}
process.exit(0);
