// Tries to break the extension: pull requests overtaking each other, the worker stopped or the
// connection cut at a bad moment, answers of a wrong form, the bounds (lib.mjs's host and browser).
//
//   node internal/chromeinstall/testdata/browser/cases_attack.mjs [part of a case's name]
import assert from 'node:assert/strict';
import { FakeHost, launch, sleep, until, word } from './lib.mjs';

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

async function killWorker(browser) {
  const { targetInfos } = await browser.cdp.send('Target.getTargets');
  await browser.cdp.send('Target.closeTarget', { targetId: targetInfos.find(t => t.type === 'service_worker').targetId });
  await sleep(500);
}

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
    assert.ok(await until(() => host.of('say').length === 1));
    await killWorker(browser);
    await panel.click('button', '一覧'); // wakes the worker
    await panel.click('.row', '32 行目');
    assert.ok(await until(() => host.of('sent').length === 1));
    assert.equal(host.of('sent')[0].mark, host.of('say')[0].mark);
    assert.ok(await until(async () => await panel.value() === ''), await panel.value());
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
    host.hook = async q => { if (q.cmd === 'read' && q.pr === 42) await sleep(800); };
    await panel.click('.row', '14 行目');
    await page.goto(URL7);
    assert.ok(await panel.has('seven.go'));
    await sleep(1200);
    assert.ok(!(await panel.text()).includes('42 の'), await panel.text());
    await panel.click('.row', '1 行目');
    assert.ok(await panel.has('7 の質問', '.talk'));
    await sleep(300);
    assert.ok(!(await panel.text()).includes('42 の'));
    await panel.type('7 へ');
    await panel.click('button.p');
    assert.ok(await until(() => host.of('say').length === 1));
    assert.deepEqual([host.of('say')[0].pr, host.of('say')[0].thread], [7, 'th_a']);
  },

  async 'an answer while another tab is in sight is counted'({ browser, panel, page, host }) {
    await panel.click('.row', '32 行目');
    const other = await browser.openPage(URL7);
    assert.ok(await panel.has('この PR はまだ手元にありません'));
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '見ていない間の答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(page, '1'));
    await sleep(300);
    assert.equal((await page.badge())[0], '1');
    await other.close();
  },

  async 'no pull request open: the connection is closed, and what came meanwhile is counted'({ browser, panel, page, host }) {
    await browser.worker.evaluate(() => { LIMITS.linger = 100; });
    let closed = false;
    host.conn.on('close', () => { closed = true; });
    await page.goto('https://github.com/acme/tasknote/pulls');
    assert.ok(await until(() => closed, 5000), 'still connected');
    const starts = host.starts;
    await sleep(500);
    assert.equal(host.starts, starts);
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '閉じている間の答え');
    await page.goto(URL42);
    assert.ok(await panel.has('filter_test.go'));
    assert.equal(host.starts, starts + 1);
    assert.ok(await badgeIs(page, '1'), String(await page.badge()));
  },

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
    assert.ok(await until(() => host.of('say').length === 1));
    assert.equal(host.of('say')[0].body, full);
  },

  async 'answers of a wrong form do not stop the extension'({ panel, host, browser }) {
    const pr = host.prs['acme/tasknote#42'];
    for (const bad of [{ result: null }, { result: {} }, { result: { talks: null } }, { result: 'x' }, {}, { error: { a: 1 } }, { error: 'x'.repeat(100000) }]) {
      host.hook = q => q.cmd === 'talks' ? bad : undefined;
      const n = host.of('talks').length;
      host.changed('acme/tasknote', 42);
      assert.ok(await until(() => host.of('talks').length > n), JSON.stringify(bad).slice(0, 80));
      await sleep(150);
    }
    for (const m of [{ event: 'other' }, { id: 999999, result: 1 }, { event: 'changed' }, { event: 'changed', repo: 5 }, null, [1]]) {
      host.conn.write(`${JSON.stringify(m)}\n`);
    }
    host.hook = null;
    pr.items.th_b.push(word('agent:cli', 'x'.repeat(200000)));
    for (let i = 0; i < 400; i++) {
      pr.places[`th_m${i}`] = { path: `m${i % 20}.go`, line: i + 1, side: 'R' };
      pr.items[`th_m${i}`] = [word('user:tui', `<script>${i}</script>`)];
    }
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('<script>399</script>'), (await panel.text()).slice(0, 300));
    await panel.click('.row', '32 行目');
    assert.ok(await panel.has('xxxxxxxx', '.talk'));
    assert.deepEqual(browser.said.filter(s => s.includes('exception')), []);
    browser.said.length = 0; // an error of the worker's own would still be here
  },

  async 'the link down: a tab moved to another pull request does not keep the count'({ panel, host, page }) {
    host.say('acme/tasknote', 42, 'th_b', 'agent:cli', '答え');
    host.changed('acme/tasknote', 42);
    assert.ok(await badgeIs(page, '1'));
    host.up = false;
    host.cut();
    assert.ok(await panel.has('yugao につながりません', '#foot'));
    await page.evaluate(u => history.pushState({}, '', u), URL7);
    await sleep(600);
    assert.equal((await page.badge())[0], '', 'the count of #42 stays on #7');
  },
};

async function run(name, f) {
  const host = await new FakeHost().start();
  host.prs['acme/tasknote#42'] = sample();
  const browser = await launch({ native: host.script });
  try {
    await browser.worker.evaluate(() => { WAITS.fill(50); });
    const p = await browser.openPage(URL42);
    const panel = await browser.openPanel(p);
    const page = { badge: () => browser.badge(p), front: () => p.bringToFront(), evaluate: (...a) => p.evaluate(...a), goto: u => p.goto(u) };
    assert.ok(await panel.has('filter_test.go'), 'the list');
    await f({ host, browser, page, panel });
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
