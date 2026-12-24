// The extension's behavior in Chrome, with a host played by the test (lib.mjs): the side
// panel, the drafts and sending, the icon's mark, what is refused.
//
//   npm run chrome:test [-- <part of a case's name>]
import assert from 'node:assert/strict';
import { FakeHost, launch, until, within, word } from './lib.mjs';

const URL42 = 'https://github.com/acme/tasknote/pull/42/files', URL7 = 'https://github.com/acme/tasknote/pull/7';
const MAC = process.platform === 'darwin';
const HOSTILE = '<img src=x onerror="document.title=1"> あなた\n  **2 行目** https://example.com';

// sample is a pull request with a talk of every place.
const sample = () => ({
  places: {
    th_a: { path: 'filter.go', line: 14, side: 'R', hash: 'a'.repeat(64) },
    th_l: { path: 'filter.go', line: 9, side: 'L', hash: 'a'.repeat(64) },
    th_b: { path: 'filter_test.go', line: 32, side: 'R', hash: 'b'.repeat(64) },
    th_o: { path: 'old.go', line: 9, side: 'L', outdated: true },
    th_t: { about: 'title' },
  },
  items: {
    th_b: [word('user:tui', 'このテストで足りている?', 2)],
    th_a: [word('user:tui', '日本語でも正しく比べられる?', 3), word('agent:mcp:claude-code', HOSTILE, 1)],
    th_l: [word('user:chrome', '消した理由は?', 9), word('agent:cli', '使わないため', 8)],
    th_o: [word('user:tui', '前の版の話', 90), word('agent:cli', 'はい', 80)],
    th_t: [word('user:tui', '題はこれでよい?', 90), word('agent:cli', 'はい', 80)],
    '': [word('user:tui', 'どこから読むとよい?', 60, { path: 'main.go', line: 3 }), word('agent:cli', '上から', 50)],
  },
});

const cases = {
  async 'the list, by file and line'({ page, panel, host }) {
    assert.ok(await panel.has('filter_test.go'));
    assert.match(await panel.text('#where'), /^acme\/tasknote #42 ・ 見張り中: claude-code$/);
    const rows = await panel.eval(`[...document.querySelectorAll('.card')].map(c => [c.querySelector('h2')?.innerText ?? '', ...[...c.querySelectorAll('.row')].map(r => r.innerText.replaceAll('\\n', ' | '))])`);
    assert.deepEqual(rows, [
      ['filter.go', '変更前の 9 行目 | 消した理由は? | 答えあり', '14 行目 | 日本語でも正しく比べられる? | 答えあり'],
      ['filter_test.go', '32 行目 | このテストで足りている? | 返事待ち 2 分'],
      ['', '今の差分に無い行 | 前の版の話 | 答えあり', 'PR の題 | 題はこれでよい? | 答えあり', '変更全体 | どこから読むとよい? | 答えあり'],
    ]);
    // Watched first, then read; and what was there before is not told as new.
    const order = host.heard.map(q => q.cmd);
    assert.ok(order.indexOf('watch') < order.indexOf('talks'), String(order));
    assert.deepEqual(host.of('watch')[0].prs, [{ repo: 'acme/tasknote', pr: 42 }]);
    assert.equal((await page.badge())[0], '');
  },

  async 'an answer is text, and its writer the record\'s'({ panel }) {
    await panel.click('.row', '14 行目');
    assert.ok(await panel.has('**2 行目**', '.talk'));
    const got = await panel.eval(`[...document.querySelectorAll('.item')].map(i => [i.querySelector('b').textContent, i.querySelector('.body').textContent])`);
    assert.deepEqual(got, [['あなた', '日本語でも正しく比べられる?'], ['agent:mcp:claude-code', HOSTILE]]);
    assert.equal(await panel.eval(`document.querySelectorAll('.talk :is(img, a, strong, script)').length + document.title`), '0yugao');
    assert.match(await panel.text('.head'), /filter\.go\s+14 行目/);
    await panel.click('button', '一覧');
    assert.ok(await panel.has('filter_test.go'));
  },

  async 'the whole change tells the line of then'({ panel }) {
    await panel.click('.row', '変更全体');
    assert.ok(await panel.has('main.go の 3 行目 (書いたときの版)', '.talk'));
  },

  async 'asking on, and the answer'({ panel, host, page }) {
    await panel.click('.row', '14 行目');
    await panel.type('それも一致させるには?');
    // Enter alone, and one that ends a conversion, do not send.
    const key = more => panel.eval(`document.querySelector('textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true, ...${JSON.stringify(more)} }))`);
    const mod = MAC ? { metaKey: true } : { ctrlKey: true };
    await key({});
    await key({ ...mod, isComposing: true });
    await key({ ...mod, keyCode: 229 });
    // A word in another talk goes the same way, after them: it is the only one that came.
    await panel.eval(`ask({ type: 'say', repo: 'acme/tasknote', pr: 42, thread: 'th_b', text: '目印' })`);
    assert.deepEqual(host.of('say').map(q => q.thread), ['th_b']);
    const asked = () => host.of('say').filter(q => q.thread === 'th_a');
    // Twice at once is once: all three have come to the worker before the first is answered.
    const go = host.hold('say');
    await key(mod);
    assert.ok(await host.until(() => asked().length === 1));
    await panel.eval(`document.querySelector('button.p').click()`);
    const third = panel.eval(`ask({ type: 'say', repo: 'acme/tasknote', pr: 42, thread: 'th_a', text: 'それも一致させるには?' })`);
    await panel.heard();
    await go();
    await third;
    assert.ok(await panel.has('それも一致させるには?', '.talk'));
    const says = asked();
    assert.equal(says.length, 1);
    assert.deepEqual({ ...says[0], id: 0, mark: '' }, { id: 0, cmd: 'say', repo: 'acme/tasknote', pr: 42, thread: 'th_a', body: 'それも一致させるには?', mark: '' });
    assert.match(says[0].mark, /^[0-9a-f]{32}$/);
    assert.ok(await panel.valued(''));
    assert.ok(await panel.has('見張り中: claude-code ・ 返事待ち', '.status'));
    // The answer comes while the talk is in sight: shown, and not told as new.
    host.say('acme/tasknote', 42, 'th_a', 'agent:mcp:claude-code', 'cases.Fold() を使います');
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('cases.Fold()', '.talk'));
    assert.ok(await until(async () => (await page.badge())[0] === ''));
    // The same words again are another question.
    await panel.setValue('それも一致させるには?');
    await panel.click('button.p');
    assert.ok(await host.until(() => asked().length === 2));
    assert.notEqual(asked()[1].mark, says[0].mark);
  },

  async 'the mark counts the talks answered since shown'({ panel, host, page }) {
    const answer = async (thread, text) => {
      host.say('acme/tasknote', 42, thread, 'agent:cli', text);
      host.changed('acme/tasknote', 42);
    };
    const is = (text, title) => until(async () => { const b = await page.badge(); return b[0] === text && b[1] === title; });
    assert.ok(await panel.has('filter_test.go'));
    await answer('th_b', '足りています');
    assert.ok(await is('1', 'yugao: 新しい答えのある会話 1 件'));
    await answer('th_b', 'もう 1 つ');
    await answer('', '全体の答え');
    assert.ok(await is('2', 'yugao: 新しい答えのある会話 2 件'));
    await panel.click('.row', '32 行目');
    assert.ok(await is('1', 'yugao: 新しい答えのある会話 1 件'));
    await panel.click('button', '一覧');
    await panel.click('.row', '変更全体');
    assert.ok(await is('', 'yugao'));
    // Another page of the same pull request has the mark too, and keeps it when it is loaded.
    await panel.click('button', '一覧');
    await answer('th_l', '補足');
    assert.ok(await is('1', 'yugao: 新しい答えのある会話 1 件'));
    await page.reload();
    assert.ok(await is('1', 'yugao: 新しい答えのある会話 1 件'));
  },

  async 'cut while sending: not sent, the text comes back'({ panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('途中で切れる質問');
    host.hook = q => { if (q.cmd === 'say') { host.cut(); return null; } };
    await panel.click('button.p');
    assert.ok(await panel.has('送れていませんでした', '.status'));
    assert.equal(await panel.value(), '途中で切れる質問');
    const first = host.of('say')[0];
    assert.deepEqual(host.of('sent').map(q => q.mark), [first.mark]);
    assert.equal(host.of('say').length, 1); // nothing is sent again by itself
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('say').length === 2));
    assert.equal(host.of('say')[1].mark, first.mark);
    // Another text is another sending.
    assert.ok(await panel.has('送れていませんでした', '.status'));
    host.hook = null;
    await panel.setValue('書き直した質問');
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('say').length === 3));
    assert.notEqual(host.of('say')[2].mark, first.mark);
    assert.ok(await panel.has('書き直した質問', '.talk'));
  },

  async 'cut while sending: it was sent'({ panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('届いていた質問');
    host.hook = q => {
      if (q.cmd !== 'say') return undefined;
      host.say(q.repo, q.pr, q.thread, 'user:chrome', q.body, q.mark);
      host.cut();
      return null;
    };
    await panel.click('button.p');
    assert.ok(await panel.has('届いていた質問', '.talk'));
    assert.ok(await panel.valued(''));
    assert.equal(host.of('say').length, 1);
  },

  async 'refused: the text stays, with the reason'({ panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('だめな質問');
    for (const [answer, words] of [[{ error: 'rate', retry_after: 30 }, 'あと 30 秒'], [{ error: 'closed' }, '閉じています'], [{ error: 'full' }, '増やせません'], [{ error: 'failed' }, '送れませんでした'], [{ error: 'mark_used' }, '送れませんでした']]) {
      host.hook = q => q.cmd === 'say' ? answer : undefined;
      await panel.click('button.p');
      assert.ok(await panel.has(words, '.status'), words);
      assert.equal(await panel.value(), 'だめな質問');
    }
    const marks = host.of('say').map(q => q.mark);
    assert.equal(new Set(marks).size, 1);
    host.hook = null;
    await panel.click('button.p'); // the mark refused as used is not used again
    assert.ok(await host.until(() => host.of('say').length === 6));
    assert.notEqual(host.of('say')[5].mark, marks[0]);
    await panel.setValue('あ'.repeat(5462)); // 16,386 bytes
    assert.ok(await panel.has('長すぎます', '.status'));
    assert.equal(await panel.eval(`document.querySelector('button.p').disabled`), true);
  },

  async 'a draft is kept over the talks, the tabs and a restart of the worker'({ browser, panel, page, host }) {
    await panel.click('.row', '14 行目');
    await panel.type('書きかけ');
    await panel.click('button', '一覧');
    await panel.click('.row', '32 行目');
    assert.equal(await panel.value(), '');
    const other = await browser.openPage(URL7);
    assert.ok(await panel.has('この PR はまだ手元にありません'));
    await other.close();
    await page.front();
    assert.ok(await panel.has('filter_test.go'));
    // An answer comes before the worker is stopped: the mark is not lost with it.
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await until(async () => (await page.badge())[0] === '1'));
    const starts = host.starts;
    await browser.stopWorker(host);
    await panel.click('.row', '14 行目');
    assert.ok(await panel.valued('書きかけ'));
    assert.ok(await host.until(() => host.starts > starts));
    const again = browser.context.serviceWorkers().at(-1);
    assert.ok(await until(() => again.evaluate(async () => (await Promise.all(Object.keys(kept.tabs).map(id => chrome.action.getBadgeText({ tabId: Number(id) })))).includes('1'))));
  },

  async 'two panels write one draft, and send it once'({ browser, panel, host }) {
    const opened = browser.context.waitForEvent('page');
    const { targetId } = await browser.cdp.send('Target.createTarget', { url: `${URL42}?w=1`, newWindow: true });
    const second = await opened;
    await second.waitForURL(u => u.search === '?w=1');
    await second.waitForLoadState();
    const right = await browser.openPanel(second);
    await panel.click('.row', '14 行目');
    await right.click('.row', '14 行目');
    await right.eval(`document.querySelector('textarea').blur()`);
    await panel.type('なぜ');
    assert.ok(await right.valued('なぜ'));
    const go = host.hold('say');
    await Promise.all([panel, right].map(p => p.eval(`document.querySelector('button.p').click()`)));
    await Promise.all([panel.heard(), right.heard()]);
    assert.ok(await host.until(() => host.of('say').length === 1));
    await go();
    for (const p of [panel, right]) {
      assert.ok(await p.has('なぜ', '.talk'));
      assert.ok(await p.valued(''));
    }
    assert.equal(host.of('say').length, 1);
    await browser.cdp.send('Target.closeTarget', { targetId });
  },

  async 'the panel goes with the page'({ browser, panel, page, host }) {
    host.prs['acme/tasknote#7'] = { places: { th_x: { path: 'x.go', line: 1, side: 'R' } }, items: { th_x: [word('user:tui', '別の PR', 1)] } };
    assert.ok(await panel.has('filter_test.go'));
    await panel.click('.row', '14 行目');
    // Without loading a page, as GitHub moves.
    await page.evaluate(u => history.pushState({}, '', u), URL7);
    assert.ok(await panel.has('別の PR'));
    assert.deepEqual(await host.until(() => host.of('watch').at(-1).prs.some(p => p.pr === 7) && host.of('watch').at(-1).prs), [{ repo: 'acme/tasknote', pr: 7 }]);
    await page.evaluate(() => history.back());
    assert.ok(await panel.has('filter_test.go'));
    await page.goto('https://github.com/acme/tasknote/pulls');
    assert.ok(await panel.has('PR のページを開くと、ここに会話が出ます'));
    assert.ok(!(await panel.text()).includes('読み込み直して'));
    const blank = await browser.context.newPage();
    assert.ok(await panel.has('もう開いているなら、ページを読み込み直してください'));
    await blank.close();
  },

  async 'the talks that cannot be read say why'({ panel, host }) {
    for (const [kind, words, act] of [['not_registered', 'yugao repos add acme/tasknote', '写す'], ['no_change', 'まだ手元にありません', 'もう一度確かめる'],
      ['many_changes', '2 つ以上あります', 'もう一度確かめる'], ['store_old', '前の版の形', 'もう一度確かめる'], ['store_new', '新しい版の形', 'もう一度確かめる'],
      ['unavailable', '読めません', 'もう一度確かめる'], ['failed', '読めません', 'もう一度確かめる']]) {
      host.prs['acme/tasknote#42'] = kind;
      host.changed('acme/tasknote', 42);
      assert.ok(await panel.has(words), kind);
      assert.equal(await panel.eval(`document.querySelector('.state button').textContent`), act);
    }
    host.prs['acme/tasknote#42'] = sample();
    await panel.click('button', 'もう一度確かめる');
    assert.ok(await panel.has('filter_test.go'));
  },

  async 'only to read, or to go on in the TUI'({ panel, host }) {
    const pr = host.prs['acme/tasknote#42'];
    const open = async (row, words) => {
      host.changed('acme/tasknote', 42);
      await panel.click('.row', row);
      assert.ok(await panel.has(words, '.status'), words);
      assert.equal(await panel.eval(`document.querySelector('textarea').hidden && document.querySelector('button.p').hidden`), true);
      await panel.click('button', '一覧');
    };
    pr.places.th_a.refuse = 'drafts';
    pr.places.th_b.refuse = 'not_shown';
    pr.places.th_b.proposal = true;
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.when(`view.talks?.talks.find(t => t.thread === 'th_b')?.proposal`));
    await open('14 行目', 'TUI で下書きを渡して');
    await panel.click('.row', '32 行目');
    assert.ok(await panel.has('案があります。TUI で開いてください', 'main'));
    await panel.click('button', '一覧');
    await open('32 行目', 'まだ見せていない');
    pr.read_only = true;
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('この PR は閉じています (読むだけ)', '#foot'));
    await open('9 行目', 'この PR は閉じています (読むだけ)');
  },

  async 'who watches'({ panel, host }) {
    const pr = host.prs['acme/tasknote#42'];
    await panel.click('.row', '32 行目');
    for (const [watch, words] of [[{ state: 'none', names: [] }, '質問は残しました。今は見張っている agent が見つかりません'], [{ state: 'other', names: ['agent:cli'] }, '質問では起きません'],
      [{ state: 'replying', names: ['agent:cli'] }, '返事を書いています: cli ・ 返事待ち 2 分'], [{ state: 'watching', names: ['agent:mcp:a', 'agent:mcp:b'] }, '見張り中: a, b ・ 返事待ち 2 分']]) {
      pr.watch = watch;
      host.changed('acme/tasknote', 42);
      assert.ok(await panel.has(words, '.status'), words);
    }
  },

  'no host: a few tries, then the user\'s button': { clock: true, async f({ browser, panel, host }) {
    assert.ok(await panel.has('filter_test.go'));
    await browser.worker.evaluate(() => clock.stop());
    // ahead gives whether the worker has a host, or is starting one, after ms.
    const ahead = ms => browser.worker.evaluate(ms => clock.ahead(ms).then(() => !!port), ms);
    host.up = false;
    const starts = host.starts;
    host.cut();
    for (const [i, wait] of [1000, 5000, 30000, 30000, 30000].entries()) {
      assert.ok(await browser.working(`kept.link.state === 'retry' && kept.link.fails === ${i + 1}`), String(i));
      assert.ok(await panel.has('yugao につながりません。端末で yugao chrome install', '#foot'));
      assert.equal(await ahead(wait - 1), false, `before ${wait}`);
      assert.equal(await ahead(1), true, `after ${wait}`);
      assert.ok(await host.until(() => host.starts === starts + i + 1));
    }
    // Given up, however long it is.
    assert.ok(await browser.working(`kept.link.state === 'down'`));
    assert.equal(await ahead(600000), false);
    assert.equal(host.starts, starts + 5);
    assert.ok(await panel.has('yugao につながりません。端末で yugao chrome install', '#foot'));
    assert.ok((await panel.text()).includes('filter_test.go')); // what was read stays
    host.up = true;
    await panel.click('button', 'もう一度確かめる');
    assert.ok(await panel.has('手元に残っています', '#foot'));
    assert.ok(await browser.working(`kept.link.state === 'ok'`)); // the panel shows it from when it is tried
    assert.equal(host.starts, starts + 6);
    // What was written meanwhile is read.
    host.cut();
    host.say('acme/tasknote', 42, 'th_b', 'user:tui', '切れている間に');
    assert.ok(await browser.working(`kept.link.state === 'retry'`));
    assert.equal(await ahead(1000), true);
    await panel.click('.row', '32 行目');
    assert.ok(await panel.has('切れている間に', '.talk'));
  } },

  'another version stops': { clock: true, async f({ browser, panel, host }) {
    assert.ok(await panel.has('filter_test.go'));
    await browser.worker.evaluate(() => clock.stop());
    host.match = false;
    const starts = host.starts;
    host.cut();
    assert.ok(await browser.working(`kept.link.state === 'retry'`));
    await browser.worker.evaluate(() => clock.ahead(1000));
    assert.ok(await panel.has('版が違います。yugao chrome install のあと', '#foot'));
    assert.equal(await browser.worker.evaluate(() => clock.ahead(600000).then(() => !!port)), false);
    assert.equal(host.starts, starts + 1);
  } },

  async 'a page gets nothing'({ browser, panel, page, host }) {
    assert.ok(await panel.has('filter_test.go'));
    const id = new URL(browser.worker.url()).host;
    assert.equal(await page.evaluate(() => typeof globalThis.chrome?.runtime?.sendMessage), 'undefined');
    assert.equal(await page.evaluate(async id => {
      const f = document.createElement('iframe');
      f.src = `chrome-extension://${id}/panel.html`;
      const over = new Promise(r => { f.onload = r; });
      document.body.append(f);
      await over; // refused, or not
      return fetch(`chrome-extension://${id}/words.js`).then(() => 'read', () => 'no');
    }, id), 'no');
    // Whom the worker answers, by what Chrome says of the sender.
    const table = s => browser.worker.evaluate(s => Object.keys(askable({ id: chrome.runtime.id, ...s }) ?? {}).join(), s);
    const web = { origin: 'https://github.com', url: 'https://github.com/x', frameId: 0, tab: { id: 1 } };
    const frame = { url: `chrome-extension://${id}/frame.html`, origin: `chrome-extension://${id}`, frameId: 3, tab: { id: 1 }, documentId: 'd' };
    assert.equal(await table(web), 'where,page,rows,fit,flower,ticket');
    assert.equal(await table({ url: `chrome-extension://${id}/panel.html`, origin: `chrome-extension://${id}` }), 'view,show,read,draft,write,say,shown,again');
    assert.equal(await table(frame), 'redeem,view,check,fold,close,height,read,draft,write,say,shown,again');
    for (const s of [{ ...web, frameId: 1 }, { ...web, origin: 'https://github.com.example.com' }, { ...web, origin: 'null' }, { ...web, tab: undefined }, { ...web, documentLifecycle: 'prerender' },
      { ...web, id: 'a'.repeat(32) }, { url: `chrome-extension://${id}/other.html` }, { url: `https://example.com/panel.html` }, {},
      { ...frame, tab: undefined }, { ...frame, documentId: undefined }, { ...frame, origin: 'null' }, { ...frame, url: `chrome-extension://${id}/frame.htmlx` }]) {
      assert.equal(await table(s), '', JSON.stringify(s));
    }
    // A URL that is not of the form is no pull request, and is asked of nobody.
    const asked = host.of('watch').length;
    for (const u of ['/--path=x/y/pull/1', '/acme/tasknote/pull/0', '/acme/tasknote/pull/99999999999', '/acme/task%20note/pull/1', '/acme/tasknote/pullx/42', '/acme/tasknote/pull/4x']) {
      await page.evaluate(u => history.pushState({}, '', u), u);
      assert.ok(await panel.has('PR のページを開くと'), u);
    }
    assert.equal(host.of('watch').length, asked);
  },
};

// run runs one case in a browser of its own, with the waits before a new connection cut short;
// or, with clock, as they are, and the case moves the clock on.
async function run(name, c) {
  const { f, clock } = typeof c === 'function' ? { f: c } : c;
  const host = await new FakeHost().start();
  host.prs['acme/tasknote#42'] = sample();
  const browser = await launch({ native: host.script, clock });
  try {
    if (!clock) await browser.worker.evaluate(() => { WAITS.fill(50); });
    const p = await browser.openPage(URL42);
    const panel = await browser.openPanel(p);
    const page = { badge: () => browser.badge(p), front: () => p.bringToFront(), evaluate: (...a) => p.evaluate(...a), goto: u => p.goto(u), reload: () => p.reload() };
    assert.ok(await panel.has('filter_test.go'), 'the list, in Japanese');
    assert.ok(await within(120000, f({ host, browser, page, panel }).then(() => true)), 'the case does not end');
    // Nothing of the talks, nor an error, is in any console.
    assert.deepEqual(browser.said.filter(s => !s.includes('chrome-extension://') || s.includes('exception')), []);
  } catch (e) {
    console.error(`  what the host heard: ${host.heard.map(q => q.cmd).join(' ')}\n  consoles: ${browser.said.join('\n')}`);
    throw e;
  } finally {
    await browser.close();
    host.close();
  }
}

const only = process.argv[2] ?? '';
let failed = 0;
for (const [name, f] of Object.entries(cases).filter(([n]) => n.includes(only))) {
  try {
    await run(name, f);
    console.log(`ok   ${name}`);
  } catch (e) {
    failed++;
    console.log(`FAIL ${name}\n${e.stack}`);
  }
}
process.exit(failed ? 1 : 0);
