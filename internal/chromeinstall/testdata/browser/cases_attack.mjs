// Tries to break the extension: pull requests overtaking each other, the worker stopped or the
// connection cut at a bad moment, answers of a wrong form, the bounds (lib.mjs's host and browser).
//
//   npm run chrome:attack [-- <part of a case's name>]
import assert from 'node:assert/strict';
import { FakeHost, launch, until, within, word } from './lib.mjs';

const BASE = 'https://github.com/acme/tasknote/pull/', URL42 = `${BASE}42/files`, URL7 = `${BASE}7`;

const sample = () => ({
  places: { th_a: { path: 'filter.go', line: 14, side: 'R' }, th_b: { path: 'filter_test.go', line: 32, side: 'R' } },
  items: {
    th_a: [word('user:tui', '42 の質問', 3), word('agent:cli', '42 の答え', 2)],
    th_b: [word('user:tui', 'このテストで足りている?', 2)],
  },
});
const seven = () => ({ places: { th_a: { path: 'seven.go', line: 1, side: 'R' } }, items: { th_a: [word('user:tui', '7 の質問', 1)] } });

const badgeIs = (page, text) => until(async () => (await page.badge())?.[0] === text, 5000);

const cases = {
  async 'the worker stopped after the host wrote: asked once, not sent again'({ browser, panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('書けた質問');
    host.hook = q => {
      if (q.cmd !== 'say') return undefined;
      host.say(q.repo, q.pr, q.thread, 'user:chrome', q.body, q.mark);
      return null;
    };
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('say').length === 1));
    await browser.stopWorker(host);
    await panel.click('button', '一覧'); // wakes the worker
    await panel.click('.row', '32 行目');
    assert.ok(await host.until(() => host.of('sent').length === 1));
    assert.equal(host.of('sent')[0].mark, host.of('say')[0].mark);
    assert.ok(await panel.valued(''), await panel.value());
    assert.equal(host.of('say').length, 1);
  },

  async 'cut while asking whether it was sent: asked again, the mark kept'({ panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('二度切れる');
    let asked = 0;
    host.hook = q => {
      if (q.cmd === 'say' || (q.cmd === 'sent' && ++asked === 1)) { host.cut(); return null; }
      return undefined;
    };
    await panel.click('button.p');
    assert.ok(await panel.has('送れていませんでした', '.status'), await panel.text('.status'));
    assert.equal(host.of('sent').length, 2);
    assert.equal(host.of('say').length, 1);
    assert.equal(await panel.value(), '二度切れる');
  },

  async 'a late answer of one pull request is not drawn on another, nor sent there'({ panel, host, page }) {
    host.prs['acme/tasknote#7'] = seven();
    const go = host.hold('read');
    await panel.click('.row', '14 行目');
    assert.ok(await host.until(() => host.of('read').length === 1));
    await page.goto(URL7);
    assert.ok(await panel.has('seven.go'));
    await go();
    // What the host says after it is drawn: the late answer has been in the panel by then.
    host.prs['acme/tasknote#7'].places.th_z = { path: 'z.go', line: 9, side: 'R' };
    host.say('acme/tasknote', 7, 'th_z', 'agent:cli', '目印');
    host.changed('acme/tasknote', 7);
    assert.ok(await panel.has('目印'));
    assert.ok(!(await panel.text()).includes('42 の'), await panel.text());
    await panel.click('.row', '1 行目');
    assert.ok(await panel.has('7 の質問', '.talk'));
    assert.ok(!(await panel.text()).includes('42 の'));
    await panel.type('7 へ');
    await panel.click('button.p');
    assert.ok(await panel.has('7 へ', '.talk'));
    assert.ok(!(await panel.text()).includes('42 の'));
    assert.ok(await host.until(() => host.of('say').length === 1));
    assert.deepEqual([host.of('say')[0].pr, host.of('say')[0].thread], [7, 'th_a']);
  },

  async 'an answer while another tab is in sight is counted'({ browser, panel, page, host }) {
    await panel.click('.row', '32 行目');
    const other = await browser.openPage(URL7);
    assert.ok(await panel.has('この PR はまだ手元にありません'));
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '見ていない間の答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(page, '1'));
    // It is counted still, when another is.
    host.say('acme/tasknote', 42, 'th_a', 'agent:cli', '別の会話の答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(page, '2'), String(await page.badge()));
    await other.close();
  },

  'no pull request open: the connection is closed, and what came meanwhile is counted': { clock: true, async f({ browser, panel, page, host }) {
    await browser.worker.evaluate(() => clock.stop());
    const { conn, starts } = host, ahead = ms => browser.worker.evaluate(ms => clock.ahead(ms).then(() => !!port), ms);
    await page.goto('https://github.com/acme/tasknote/pulls');
    assert.ok(await browser.working('!openPRs().length && !waiting.size'));
    await browser.worker.evaluate(() => syncing); // the ten seconds go from here
    assert.equal(await ahead(9999), true);
    assert.equal(await ahead(1), false, 'still connected');
    assert.ok(await host.until(() => conn.destroyed));
    // Nothing connects again by itself.
    assert.equal(await ahead(600000), false);
    assert.equal(host.starts, starts);
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '閉じている間の答え');
    await page.goto(URL42);
    assert.ok(await panel.has('filter_test.go'));
    assert.equal(host.starts, starts + 1);
    assert.ok(await badgeIs(page, '1'), String(await page.badge()));
  } },

  async 'ten talks answered are 9+'({ panel, host, page }) {
    const pr = host.prs['acme/tasknote#42'];
    for (let i = 0; i < 10; i++) {
      pr.places[`th_n${i}`] = { path: 'n.go', line: i + 1, side: 'R' };
      host.say('acme/tasknote', 42, `th_n${i}`, 'agent:cli', `答え ${i}`);
    }
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('n.go'));
    assert.ok(await badgeIs(page, '9+'), String(await page.badge()));
    assert.match((await page.badge())[1], /10 件/);
  },

  async '16 KiB of UTF-8 is sent, a byte more is not'({ panel, host }) {
    await panel.click('.row', '32 行目');
    const full = 'あ'.repeat(5461) + 'a';
    await panel.setValue(`${full}a`);
    assert.ok(await panel.has('長すぎます', '.status'));
    await panel.eval(`document.querySelector('button.p').click()`);
    await panel.setValue(full);
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('say').length === 1));
    assert.equal(host.of('say')[0].body, full);
  },

  async 'answers of a wrong form do not stop the extension'({ panel, host, browser }) {
    const pr = host.prs['acme/tasknote#42'];
    for (const bad of [{ result: null }, { result: {} }, { result: { talks: null } }, { result: 'x' }, {}, { error: { a: 1 } }, { error: 'x'.repeat(100000) }]) {
      host.hook = q => q.cmd === 'talks' ? bad : undefined;
      const n = host.of('talks').length;
      host.changed('acme/tasknote', 42);
      assert.ok(await host.until(() => host.of('talks').length > n), JSON.stringify(bad).slice(0, 80));
      // Each of them is taken by the worker, and drawn.
      assert.ok(await browser.working(`!prs.get('acme/tasknote#42').busy`));
      await panel.looked();
    }
    for (const m of [{ event: 'other' }, { id: 999999, result: 1 }, { event: 'changed' }, { event: 'changed', repo: 5 }, null, [1]]) {
      host.conn.write(`${JSON.stringify(m)}\n`);
    }
    host.hook = null;
    pr.items.th_b.push(word('agent:cli', 'x'.repeat(200000)));
    for (let i = 0; i < 400; i++) {
      pr.places[`th_m${i}`] = { path: `m${i % 20}.go`, line: i + 1, side: 'R', hash: 'a'.repeat(64) };
      pr.items[`th_m${i}`] = [word('user:tui', `<script>${i}</script>`)];
    }
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('<script>399</script>'), (await panel.text()).slice(0, 300));
    await panel.click('.row', '32 行目');
    assert.ok(await panel.has('xxxxxxxx', '.talk'));
    assert.deepEqual(browser.said.filter(s => s.includes('exception')), []);
  },

  async 'the link down: a tab moved to another pull request does not keep the count'({ browser, panel, host, page }) {
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(page, '1'));
    host.up = false;
    host.cut();
    assert.ok(await panel.has('yugao につながりません', '#foot'));
    await page.evaluate(u => history.pushState({}, '', u), URL7);
    assert.ok(await badgeIs(page, ''), 'the count of #42 stays on #7');
    await browser.worker.evaluate(() => markAll()); // nor does it come back
    assert.equal((await page.badge())[0], '');
  },

  // More pull requests open than are watched (8): the one in sight must still be read.
  async 'the ninth pull request, brought back to sight, is read'({ browser, panel, page, host }) {
    for (let n = 101; n <= 108; n++) await browser.openPage(`${BASE}${n}`);
    assert.ok(await panel.has('この PR はまだ手元にありません'));
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '見張りの外での答え');
    await page.front();
    assert.ok(await panel.has('filter_test.go'), await panel.text());
    assert.ok(await badgeIs(page, '1'));
    assert.ok(host.of('watch').at(-1).prs.some(p => p.pr === 42) && host.of('watch').at(-1).prs.length === 8);
  },

  // A number the host does not take must not stop the others.
  async 'a tab of a number too large does not stop the others'({ browser, panel, host }) {
    host.prs['acme/tasknote#7'] = seven();
    host.hook = q => q.cmd === 'watch' && q.prs.some(p => p.pr > 1e9) ? { error: 'bad_request' } : undefined;
    await browser.openPage(`${BASE}1500000000`);
    await browser.openPage(URL7);
    assert.ok(await panel.has('seven.go'), await panel.text());
  },

  async 'the worker stopped while sending: the panel does not stay sending'({ browser, panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('止まる質問');
    host.hook = q => q.cmd === 'say' ? null : undefined;
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('say').length === 1));
    await browser.stopWorker(host);
    assert.ok(await panel.has('送れていませんでした', '.status'), await panel.text('.status'));
    assert.equal(await panel.value(), '止まる質問');
    assert.equal(host.of('say').length, 1);
  },

  async 'the worker stopped, then send pressed: sent, or said why not'({ browser, panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('止まった後の質問');
    await browser.stopWorker(host);
    await panel.click('button.p');
    assert.ok(await until(async () => host.of('say').length === 1 || (await panel.text('.status')).includes('送れませんでした')), await panel.text('.status'));
    if (!host.of('say').length) {
      assert.equal(await panel.value(), '止まった後の質問');
      assert.ok(await panel.when(`!document.querySelector('button.p').disabled`)); // connected again
      await panel.click('button.p');
      assert.ok(await host.until(() => host.of('say').length === 1));
    }
  },

  // Not known is not the same as not sent.
  async 'whether it was sent cannot be asked: said so, and the mark kept'({ panel, host }) {
    await panel.click('.row', '32 行目');
    await panel.type('届いたか分からない');
    host.hook = q => {
      if (q.cmd === 'sent') return { error: 'unavailable' };
      if (q.cmd !== 'say' || host.of('say').length > 1) return undefined;
      host.say(q.repo, q.pr, q.thread, 'user:chrome', q.body, q.mark);
      host.cut();
      return null;
    };
    await panel.click('button.p');
    assert.ok(await panel.has('送れたか確かめられませんでした', '.status'), await panel.text('.status'));
    assert.equal(await panel.value(), '届いたか分からない');
    await panel.click('button.p');
    assert.ok(await panel.valued(''));
    assert.equal(host.of('say')[1].mark, host.of('say')[0].mark);
    assert.equal(host.prs['acme/tasknote#42'].items.th_b.filter(x => x.body === '届いたか分からない').length, 1);
  },

  async 'a read without its items: the talk is read again once the host is well'({ panel, host }) {
    let bad = true;
    host.hook = q => q.cmd === 'read' && bad ? { result: {} } : undefined;
    await panel.click('.row', '14 行目');
    assert.ok(await panel.has('会話を読めませんでした', '.status'));
    bad = false;
    host.say('acme/tasknote', 42, 'th_a', 'agent:cli', '直った後の答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('直った後の答え', '.talk'), await panel.text());
  },
};

async function run(name, c) {
  const { f, clock } = typeof c === 'function' ? { f: c } : c;
  const host = await new FakeHost().start();
  host.prs['acme/tasknote#42'] = sample();
  const browser = await launch({ native: host.script, clock });
  try {
    if (!clock) await browser.worker.evaluate(() => { WAITS.fill(50); });
    const p = await browser.openPage(URL42);
    const panel = await browser.openPanel(p);
    const page = { badge: () => browser.badge(p), front: () => p.bringToFront(), evaluate: (...a) => p.evaluate(...a), goto: u => p.goto(u) };
    assert.ok(await panel.has('filter_test.go'), 'the list');
    assert.ok(await within(120000, f({ host, browser, page, panel }).then(() => true)), 'the case does not end');
    assert.deepEqual(browser.said.filter(s => !s.includes('chrome-extension://') || s.includes('exception')), []);
  } catch (e) {
    console.error(`  what the host heard: ${host.heard.map(q => q.cmd).join(' ').slice(0, 600)}\n  consoles: ${browser.said.join('\n').slice(0, 2000)}`);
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
    console.log(`FAIL ${name}\n${e.message}`);
  }
}
process.exit(failed ? 1 : 0);
