// Takes pictures of the side panel and of the frames in GitHub's page (light and dark,
// Japanese and English) into a folder, to look at beside the design:
//
//   node internal/chromeinstall/testdata/browser/shots.mjs <folder>
import fs from 'node:fs';
import path from 'node:path';
import { hashOf } from './github.mjs';
import { FakeHost, launch, word } from './lib.mjs';

const out = process.argv[2];
if (!out) throw new Error('which folder?');
fs.mkdirSync(out, { recursive: true });

// told waits for what is to be in a picture: one without it is none.
const told = async (on, expr) => {
  if (!await on.when(expr)) throw new Error(`not so: ${expr}\n${await on.text()}`);
};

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
      await panel.size(420, 760);
      const shot = async name => {
        await panel.drawn();
        await panel.shot(path.join(out, `${name}-${lang}${dark ? '-dark' : ''}.png`));
      };
      const back = lang === 'ja' ? '一覧' : 'List';
      const show = async pr => {
        host.prs['acme/tasknote#42'] = pr;
        const n = host.of('talks').length;
        host.changed('acme/tasknote', 42);
        if (!await host.until(() => host.of('talks').length > n)) throw new Error('the talks are not read');
        await browser.settle(page); // the worker has them
      };
      await told(panel, 'view.error'); // the host knows of no pull request yet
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
      // The diff here, to choose a line in: its files, the lines of one, and the line chosen.
      const lined = sample(), files = host.files;
      Object.assign(lined.places.th_a, { hash: hashOf('filter.go'), local: true });
      host.files = [...files, ['assets/logo.png', [], { binary: true, lines: false }],
        ['internal/store/migrate.go', [['@', 0, 0, '@@ -1 +1 @@'], ['+', 0, 1, 'package store']], { old_path: 'internal/store/move.go', status: 'renamed' }]];
      lined.listed = { unnamed: 1 };
      await show(lined);
      await panel.click('#foot button');
      await told(panel, '!!pick?.files');
      await shot('pick-files');
      await panel.click('.row', 'filter.go');
      await told(panel, 'pick.lines?.length > 0 && !pick.busy');
      for (let i = 0; i < 6; i++) await panel.press('ArrowDown');
      await told(panel, 'pick.at === 6');
      await shot('pick-lines');
      await panel.press('Enter');
      await told(panel, 'open?.checked?.ok');
      await panel.type('小文字にそろえるのは、名前のほうだけで足りますか。');
      await shot('pick-line');
      await panel.setValue('');
      for (const gone of ['!open', '!pick.file', '!pick']) {
        await panel.click('.head button');
        await told(panel, gone);
      }
      host.files = files;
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
      await told(panel, `view.link === 'down'`);
      await shot('state-lost');
      host.up = true;
      host.match = false;
      await panel.click('button', lang === 'ja' ? 'もう一度確かめる' : 'Check again');
      await told(panel, `view.link === 'version'`);
      await shot('state-version');
      await page.goto('https://github.com/acme/tasknote/pull/7');
      await told(panel, 'view.pr === 7');
      await shot('state-version-first');
      host.up = false;
      await panel.click('button', lang === 'ja' ? 'もう一度確かめる' : 'Check again');
      await told(panel, `view.link === 'down'`);
      await shot('state-lost-first');
      await page.goto('https://github.com/acme/tasknote');
      await told(panel, '!view.repo');
      await shot('no-pr');
    } finally {
      await browser.close();
      host.close();
    }
  }
}

// ---- GitHub's page, with what is put in it, and the panel beside it ----------------------------

const F = hashOf('filter.go'), G = hashOf('filter_test.go'), at = `td[data-line-anchor="diff-${F}R12"], tr:has(> [id="diff-${F}R12"]) > td.blob-code`;
const onPage = () => ({
  places: {
    th_a: { path: 'filter.go', hash: F, line: 14, side: 'R', local: true }, th_b: { path: 'filter_test.go', hash: G, line: 32, side: 'R', local: true },
    th_o: { path: 'old.go', line: 9, side: 'L', outdated: true },
  },
  items: {
    th_a: [word('user:tui', '日本語やドイツ語の名前でも、これで正しく比べられる?', 2), word('agent:mcp:claude-code', '日本語は問題ありません。ドイツ語の ß は、大文字だと SS と書きますが、ToLower では同じになりません。\n\n  match(Task{Name: "Straße"}, "STRASSE") → false', 1),
      word('user:chrome', 'それも一致させるには?', 1), word('agent:mcp:claude-code', 'cases.Fold() を使うと、ß と SS も同じものとして比べられます。ただし依存が 1 つ増えます。', 0)],
    th_b: [word('user:tui', 'このテストで足りている?', 2)],
    th_o: [word('user:tui', '前の版の 9 行目を消した理由は?', 90), word('agent:cli', 'はい', 80)],
    '': [word('user:tui', 'どこから読むとよい?', 60), word('agent:cli', 'filter.go から', 50)],
  },
});

for (const lang of ['ja', 'en']) {
  for (const dark of [false, true]) {
    const host = await new FakeHost().start();
    host.prs['acme/tasknote#42'] = onPage();
    const browser = await launch({ native: host.script, dark, lang, clock: true });
    const name = n => path.join(out, `${n}-${lang}${dark ? '-dark' : ''}.png`), url = q => `https://github.com/acme/tasknote/pull/42/files?dark=${dark ? 1 : 0}${q}`;
    const shot = async (page, n) => {
      await browser.drawn(page);
      await page.screenshot({ path: name(n) });
    };
    const words = lang === 'ja' ? { line: '12 行目', first: 'このテストで', fold: '畳む', again: 'もう一度確かめる' } : { line: 'Line 12', first: 'このテストで', fold: 'Fold', again: 'Check again' };
    try {
      // High enough for all of it: Chrome does not draw a frame that is out of sight.
      let page = await browser.openPage(url(''));
      await page.setViewportSize({ width: 1440, height: 1600 });
      await (await browser.frame(page, words.first)).click('button', words.fold);
      await shot(page, 'page-talks');
      await browser.flower(page, at);
      const q = await browser.frame(page, words.line);
      await q.type('空の文字列を渡すとどうなる?');
      await browser.drawn(page);
      await browser.point(page, at);
      await shot(page, 'page-new');
      host.hook = m => m.cmd === 'ask' ? { error: 'near' } : undefined;
      await q.click('button.p');
      await told(q, 'talk.draft.error');
      await shot(page, 'page-refused');
      host.hook = null;
      await q.f.locator('textarea').fill('');
      await q.press('Escape');
      host.prs['acme/tasknote#42'].watch = { state: 'none', names: [] };
      host.changed('acme/tasknote', 42);
      await (await browser.frame(page, words.first)).click('button.bar');
      await shot(page, 'page-unwatched');
      host.prs['acme/tasknote#42'].watch = undefined;
      host.changed('acme/tasknote', 42);
      await page.goto(url('&ui=new&split=1'));
      await browser.frame(page, 'cases.Fold');
      await shot(page, 'page-new-two-columns');
      const panel = await browser.openPanel(page);
      await panel.size(420, 820);
      await panel.click('[role=switch]');
      host.say('acme/tasknote', 42, 'th_b', 'agent:mcp:claude-code', '空の文字列の場合が抜けています');
      host.changed('acme/tasknote', 42);
      await told(panel, `view.visible === false && view.fresh?.includes('th_b')`);
      await shot(page, 'page-hidden');
      await panel.shot(name('panel-hidden'));
      await panel.click('[role=switch]');
      await page.goto(url('&marks=none'));
      await browser.settle(page, 11500); // the lines are not found for ten seconds
      await told(panel, 'view.unread');
      await panel.shot(name('panel-unread'));
      await page.goto('https://github.com/acme/tasknote/pull/42/changes/0123456');
      await told(panel, 'view.part');
      await panel.shot(name('panel-part'));
      host.prs = {};
      host.changed('acme/tasknote', 42);
      page = await browser.openPage(url(''));
      await browser.flower(page, at);
      await browser.frame(page, 'yugao tui');
      await shot(page, 'page-no-change');
    } finally {
      await browser.close();
      host.close();
    }
  }
}
process.exit(0);
