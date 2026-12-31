// Tries to break the extension: pull requests overtaking each other, the worker stopped or the
// connection cut at a bad moment, answers of a wrong form, the bounds (lib.mjs's host and browser).
//
//   npm run chrome:attack [-- <part of a case's name>]
import assert from 'node:assert/strict';
import { hashOf } from './github.mjs';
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

const badgeIs = (page, text) => until(async () => (await page.badge())?.[0] === text);

const F = hashOf('filter.go'), OLD = 'c'.repeat(40), NEW = 'd'.repeat(40);
// toLine goes from the list of the talks to the question on line 14 of filter.go.
async function toLine(panel) {
  await panel.click('#foot button', '行を選んで聞く');
  await panel.click('.row', 'filter.go');
  await panel.click('.line[data-i]', 'strings.ToLower(q)');
  assert.ok(await panel.when(`open?.checked?.ok && !document.querySelector('textarea').hidden`), await panel.text());
}

const cases = {
  // ---- The diff here, to choose a line in (chrome-ask-panel-lines) ---------------------------------

  async 'two panels, one of the diff before: what it sends is refused, and the talk of the new line is not its'({ browser, panel, host }) {
    const pr = host.prs['acme/tasknote#42'];
    const opened = browser.context.waitForEvent('page');
    const { targetId } = await browser.cdp.send('Target.createTarget', { url: `${URL42}?w=1`, newWindow: true });
    const second = await opened;
    await second.waitForURL(u => u.search === '?w=1');
    await second.waitForLoadState();
    const right = await browser.openPanel(second);
    await toLine(panel);
    // The diff here moves on, and the other panel reads the new one: line 14 is another line now.
    pr.head = NEW;
    host.changed('acme/tasknote', 42);
    assert.ok(await right.when(`view.talks?.head_oid === '${NEW}'`));
    await toLine(right);
    await right.type('新しい版の質問');
    await right.click('button.p');
    assert.ok(await right.has('新しい版の質問', '.talk'), await right.text());
    assert.deepEqual(host.of('ask').map(q => q.head_oid), [NEW]);
    const [thread] = Object.keys(pr.places).filter(t => t.startsWith('th_new'));
    // The panel of the diff before stays at its question, and is not the talk of the new line.
    assert.ok(await panel.has('手元の差分が変わりました', '.status'), await panel.text());
    assert.ok(await panel.when(`view.talks?.talks.some(t => t.thread === '${thread}')`));
    assert.equal(await panel.eval(`open.at.spot`), `R14:${F}`);
    assert.ok(!(await panel.text()).includes('新しい版の質問'), await panel.text());
    // Sent past its button, with the version it shows: refused, and nothing is written.
    const past = text => panel.eval(`ask({ type: 'say', ...open.at, ...open.chosen, text: ${JSON.stringify(text)} })`);
    await past('古い版からの質問');
    assert.ok(await browser.working(`Object.values(kept.drafts).some(d => d.text === '古い版からの質問' && d.error === 'moved')`));
    assert.deepEqual([host.of('ask').length, host.of('say').length, pr.items[thread].length], [1, 0, 1]);
    assert.equal(await panel.eval(`open.at.spot`), `R14:${F}`);
    // The same after the worker was stopped and started again.
    await browser.stopWorker(host);
    // What the worker before said is not taken for the new one's: a look overtaken by a later one
    // draws nothing, and the panel would seem connected before it is.
    await panel.eval(`view = { github: true, link: 'connecting' }, look()`);
    assert.ok(await panel.when(`view.link === 'ok' && view.talks?.head_oid === '${NEW}'`), await panel.text());
    await past('起こし直したあとの質問');
    assert.ok(await browser.working(`Object.values(kept.drafts).some(d => d.text === '起こし直したあとの質問' && d.error === 'moved')`));
    assert.deepEqual([host.of('ask').length, host.of('say').length, pr.items[thread].length], [1, 0, 1]);
    assert.equal(await panel.eval(`open.at.spot`), `R14:${F}`);
    assert.ok(await panel.has('手元の差分が変わりました', '.status'), await panel.text());
    await browser.cdp.send('Target.closeTarget', { targetId });
  },

  async 'a path and a line of the diff are text, are kept nowhere and told to no page'({ browser, panel, host }) {
    const path = '<img src=x onerror="document.title=1">.go', line = '<script>document.title = 2</script><a href="https://example.com">SECRET-LINE</a>\t**x**';
    host.files = [[path, [['@', 0, 0, '@@ -1 +1,2 @@ <b>SECRET-HEAD</b>'], [' ', 1, 1, 'a'], ['+', 0, 2, line]], { old_path: '<i>SECRET-OLD</i>', status: 'renamed' }]];
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await panel.has(path, '.card'), await panel.text());
    assert.ok(await panel.has('← <i>SECRET-OLD</i>', '.card'));
    await panel.click('.row', path);
    assert.ok(await panel.has('SECRET-LINE', '.lines'), await panel.text());
    assert.deepEqual(await panel.eval(`[document.querySelector('.head .path').textContent, document.querySelector('.hunk').textContent, document.querySelector('.line.add .code').textContent]`),
      [path, '@@ -1 +1,2 @@ <b>SECRET-HEAD</b>', line]);
    await panel.click('.line[data-i]', 'SECRET-LINE');
    assert.ok(await panel.when(`open?.checked?.ok && !document.querySelector('textarea').hidden`), await panel.text());
    assert.equal(await panel.eval(`document.querySelector('.near .sel .code').textContent`), line);
    await panel.type('この行は?');
    await panel.click('button.p');
    assert.ok(await panel.has('この行は?', '.talk'), await panel.text());
    assert.equal(await panel.eval(`document.querySelectorAll('main :is(img, a, script, i, strong), .lines b').length + document.title`), '0yugao');
    // Of the diff, the worker has nothing left, in memory or in storage; what was asked has the place only.
    const left = await browser.worker.evaluate(async () => JSON.stringify([kept, [...lastPage.values()], [...prs.values()].map(p => p.view?.talks?.talks.length),
      await chrome.storage.session.get(), await chrome.storage.local.get()]));
    for (const words of ['SECRET', 'onerror', 'document.title']) assert.ok(!left.includes(words), left);
    assert.deepEqual(Object.keys(host.of('ask')[0].place), ['hash', 'side', 'line']);
    assert.ok(!JSON.stringify(host.heard).includes('SECRET'));
  },

  async 'a version that is not the diff\'s, or a request of a wrong form: no line, and nothing asked'({ panel, host }) {
    host.prs['acme/tasknote#7'] = seven();
    await toLine(panel);
    const at = { repo: 'acme/tasknote', pr: 42 }, v = { base: 'b'.repeat(40), head: OLD };
    const asked = m => panel.eval(`ask(${JSON.stringify(m)})`);
    assert.equal((await asked({ type: 'lines', ...at, hash: F, ...v, from: 0 })).ok.lines.length, 9);
    // The host refuses a version that is not the diff's now.
    for (const other of [{ ...v, head: NEW }, { ...v, base: 'a'.repeat(40) }]) assert.deepEqual(await asked({ type: 'lines', ...at, hash: F, ...other, from: 0 }), { error: 'moved', retry: 0 });
    // The worker passes on nothing of a wrong form, nor of a pull request no tab is at.
    const n = host.heard.length;
    for (const m of [{ ...at, hash: F, ...v, from: -1 }, { ...at, hash: F, ...v, from: (1 << 20) + 1 }, { ...at, hash: F, ...v, from: 0.5 }, { ...at, hash: F, ...v }, { ...at, hash: 'x', ...v, from: 0 },
      { ...at, hash: `${F}0`, ...v, from: 0 }, { ...at, hash: F, base: 'x', head: OLD, from: 0 }, { ...at, hash: F, base: v.base, from: 0 }, { ...at, hash: F, ...v, head: ['c'], from: 0 },
      { repo: 'acme/tasknote', pr: 7, hash: F, ...v, from: 0 }, { repo: '../x', pr: 42, hash: F, ...v, from: 0 }]) {
      assert.equal(await asked({ type: 'lines', ...m }), null, JSON.stringify(m));
    }
    for (const m of [{ repo: 'acme/tasknote', pr: 7 }, { repo: 'acme/other', pr: 42 }, { pr: 42 }]) assert.equal(await asked({ type: 'files', ...m }), null, JSON.stringify(m));
    assert.equal(host.heard.length, n);
    // A question with another version, or with none, is not asked.
    const spot = `R14:${F}`;
    for (const [i, other] of [{ ...v, head: NEW }, { ...v, base: 'a'.repeat(40) }, {}, { base: 'x', head: 'y' }].entries()) {
      assert.deepEqual(await asked({ type: 'check', ...at, spot, ...other }), { error: 'moved' });
      await asked({ type: 'say', ...at, spot, ...other, text: `版の違う質問 ${i}` });
      assert.equal((await asked({ type: 'draft', ...at, spot })).error, 'moved');
    }
    assert.deepEqual([host.of('ask').length, host.of('say').length], [0, 0]);
  },

  async 'a question on a line that got a talk meanwhile goes into that talk'({ panel, host }) {
    const pr = host.prs['acme/tasknote#42'];
    await toLine(panel);
    await panel.type('書きかけの質問');
    // Begun elsewhere (the TUI) on the same line of the same diff, while this one is written.
    pr.places.th_x = { path: 'filter.go', line: 14, side: 'R', hash: F, local: true };
    pr.items.th_x = [word('user:tui', 'TUI で始めた質問', 1)];
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('TUI で始めた質問', '.talk'), await panel.text());
    assert.equal(await panel.eval('open.at.thread'), 'th_x');
    assert.ok(await panel.valued('書きかけの質問'));
    await panel.click('button.p');
    assert.ok(await panel.has('書きかけの質問', '.talk'), await panel.text());
    assert.deepEqual([host.of('ask').length, host.of('say').map(q => q.thread)], [0, ['th_x']]);
  },

  async 'a talk on the line the panel has not heard of: the question goes into it, not into a second one'({ browser, panel, host }) {
    const pr = host.prs['acme/tasknote#42'];
    await toLine(panel);
    await panel.type('知らないうちに');
    pr.places.th_x = { path: 'filter.go', line: 14, side: 'R', hash: F, local: true };
    pr.items.th_x = [word('user:tui', 'TUI で始めた質問', 1)];
    // The worker has read it, and the send comes before the panel has looked.
    await panel.eval('globalThis.looks = look, look = async () => {}');
    host.changed('acme/tasknote', 42);
    assert.ok(await browser.working(`talksOf(prs.get('acme/tasknote#42')).some(t => t.thread === 'th_x')`));
    assert.equal(await panel.eval('open.at.spot'), `R14:${F}`);
    await panel.eval(`ask({ type: 'say', ...open.at, ...open.chosen, text: '知らないうちに' })`);
    await panel.eval('look = looks, look()');
    assert.ok(await panel.has('知らないうちに', '.talk'), await panel.text());
    assert.deepEqual([host.of('ask').length, host.of('say').map(q => q.thread)], [0, ['th_x']]);
    assert.equal(await panel.eval('open.at.thread'), 'th_x');
  },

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

  // ---- The diff here: closed meanwhile, lost on the way, late and ill-formed answers ----------------

  async 'panel lines: cut after the question on a chosen line was written: the same screen is the talk, one thread'({ panel, host }) {
    await toLine(panel);
    await panel.type('切れる前に書けた');
    host.hook = async q => {
      if (q.cmd !== 'ask') return undefined;
      host.hook = null;
      await host.answer(q);
      host.cut();
      return null;
    };
    await panel.click('button.p');
    assert.ok(await panel.when(`open?.at.thread?.startsWith('th_new')`), await panel.text());
    assert.ok(await panel.has('切れる前に書けた', '.talk'), await panel.text());
    assert.ok(await panel.valued(''), await panel.value());
    assert.equal(host.of('ask').length, 1);
  },

  async 'panel lines: cut before the question on a chosen line was written: the text stays, and goes once'({ panel, host }) {
    await toLine(panel);
    await panel.type('届かなかった');
    host.hook = q => {
      if (q.cmd !== 'ask') return undefined;
      host.hook = null;
      host.cut();
      return null;
    };
    await panel.click('button.p');
    assert.ok(await panel.has('送れていませんでした', '.status'), await panel.text());
    assert.equal(await panel.value(), '届かなかった');
    assert.equal(await panel.eval('open.at.spot'), `R14:${F}`);
    await panel.click('button.p');
    assert.ok(await panel.has('届かなかった', '.talk'), await panel.text());
    const [first, second] = host.of('ask');
    assert.equal(first.mark, second.mark);
    assert.equal(Object.keys(host.prs['acme/tasknote#42'].places).filter(t => t.startsWith('th_new')).length, 1);
  },

  async 'panel lines: the worker stopped after the host wrote a chosen line\'s question: the same screen is the talk'({ browser, panel, host }) {
    await toLine(panel);
    await panel.type('働き手が止まる');
    host.hook = async q => {
      if (q.cmd !== 'ask') return undefined;
      host.hook = null;
      await host.answer(q);
      return null;
    };
    await panel.click('button.p');
    assert.ok(await host.until(() => host.of('ask').length === 1));
    await browser.stopWorker(host);
    await panel.eval('look()');
    assert.ok(await panel.when(`open?.at.thread?.startsWith('th_new')`), await panel.text());
    assert.ok(await panel.has('働き手が止まる', '.talk'), await panel.text());
    assert.ok(await panel.valued(''), await panel.value());
    assert.ok(!(await panel.text()).includes('手元の差分が変わりました'), await panel.text());
    assert.equal(host.of('ask').length, 1);
  },

  async 'panel lines: only the base moved: nothing is chosen or sent'({ panel, host }) {
    await toLine(panel);
    await panel.type('base が動く前');
    host.prs['acme/tasknote#42'].base = 'e'.repeat(40);
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.has('手元の差分が変わりました', '.status'), await panel.text());
    assert.equal(await panel.eval(`document.querySelector('button.p').disabled`), true);
    await panel.eval(`document.querySelector('textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', metaKey: true, ctrlKey: true, bubbles: true, cancelable: true }))`);
    await panel.eval(`ask({ type: 'say', ...open.at, ...open.chosen, text: 'base が動く前' })`);
    await panel.click('.head button', '行');
    assert.ok(await panel.has('手元の差分が変わりました', '.notice'), await panel.text());
    await panel.click('.line[data-i]', 'strings.ToLower(q)');
    await panel.press('ArrowDown');
    await panel.press('Enter');
    await panel.heard();
    assert.equal(await panel.eval('!!open'), false);
    assert.deepEqual([host.of('ask').length, host.of('say').length], [0, 0]);
  },

  async 'panel lines: reading on is asked once, whatever changes meanwhile, and no line comes twice'({ panel, host }) {
    host.page = 4;
    await panel.click('#foot button', '行を選んで聞く');
    await panel.click('.row', 'filter.go');
    assert.ok(await panel.when(`!!document.querySelector('.tail button')`), await panel.text());
    const go = host.hold('lines');
    await panel.click('.tail button', '続きを読む');
    assert.ok(await host.until(() => host.of('lines').length === 2));
    host.say('acme/tasknote', 42, 'th_a', 'agent:cli', '読んでいる間');
    host.changed('acme/tasknote', 42);
    assert.ok(await panel.when(`view.talks?.talks.some(t => t.items === 3)`));
    assert.equal(await panel.eval(`document.querySelectorAll('.tail button').length`), 0);
    // A line read before is chosen while the next are on their way, and left again.
    await panel.click('.line[data-i]', '// match');
    assert.ok(await panel.when('!!open'));
    await go();
    await panel.heard();
    await panel.click('.head button', '行');
    assert.ok(await panel.when(`document.querySelector('.lines')?.children.length === 8`), await panel.text());
    assert.equal(await panel.eval(`new Set([...document.querySelectorAll('.line')].map(r => r.innerText)).size === document.querySelectorAll('.line').length`), true);
    assert.equal(host.of('lines').length, 2);
  },

  async 'panel lines: the answer of a diff left, or read again, is not drawn over the one asked last'({ panel, host }) {
    const gates = [];
    const gated = cmd => host.hook = q => q.cmd === cmd && !gates.length ? new Promise(r => gates.push(r)) : undefined;
    gated('files');
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await host.until(() => gates.length === 1));
    await panel.click('.head button', '戻る');
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await panel.has('filter_test.go', '.card'), await panel.text());
    gates[0]({ result: { base_oid: 'b'.repeat(40), head_oid: OLD, files: [{ hash: F, path: 'LATE.go', lines: true }] } });
    await panel.heard();
    assert.ok(!(await panel.text()).includes('LATE'), await panel.text());
    // The same file left and opened again: the first answer comes last.
    gates.length = 0;
    gated('lines');
    await panel.click('.row', 'filter.go');
    assert.ok(await host.until(() => gates.length === 1));
    await panel.click('.head button', 'ファイル');
    await panel.click('.row', 'filter.go');
    assert.ok(await panel.has('strings.ToLower(q)', '.lines'), await panel.text());
    const n = await panel.eval(`document.querySelector('.lines').children.length`);
    gates[0]({ result: { base_oid: 'b'.repeat(40), head_oid: OLD, hash: F, from: 0, lines: [{ new: 1, text: 'LATE' }] } });
    await panel.heard();
    assert.equal(await panel.eval(`document.querySelector('.lines').children.length`), n);
    assert.ok(!(await panel.text()).includes('LATE'), await panel.text());
  },

  async 'panel lines: files of an ill form: the panel goes on, and nothing is HTML'({ panel, host }) {
    const v = { base_oid: 'b'.repeat(40), head_oid: OLD };
    for (const result of [{ ...v, files: { length: 3 } }, { files: [] }, { ...v, head_oid: 7, files: [] }]) {
      host.hook = q => q.cmd === 'files' ? { result } : undefined;
      await panel.click('#foot button', '行を選んで聞く');
      assert.ok(await panel.when(`!!document.querySelector('.card.state button')`), await panel.text());
      await panel.click('.head button', '戻る');
    }
    host.hook = q => q.cmd === 'files' ? { result: { ...v, unnamed: '<b>x</b>', more: 'no', files: [null, 5, 'x', { hash: 7, path: 'no.go' },
      { hash: F, path: { a: 1 }, old_path: ['<i>old</i>'], additions: '<b>', deletions: {}, lines: true }] } } : undefined;
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await panel.when(`document.querySelectorAll('.row').length === 1`), await panel.text());
    assert.equal(await panel.eval(`document.querySelectorAll('main :is(b.b, i, img)').length`), 0);
    assert.ok(!(await panel.text()).includes('<b>x'), await panel.text());
    await panel.press('Escape');
    assert.ok(await panel.when(`!!document.querySelector('.card h2')`), await panel.text());
  },

  async 'panel lines: lines of an ill form: only whole numbers are chosen, and nothing is read on by itself'({ panel, host }) {
    const v = { base_oid: 'b'.repeat(40), head_oid: OLD, hash: F, from: 0 };
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await panel.has('filter.go', '.card'));
    for (const other of [{ hash: hashOf('x') }, { head_oid: NEW }, { base_oid: NEW }, { from: 1 }, { from: '0' }, { lines: { length: 2 } }]) {
      host.hook = q => q.cmd === 'lines' ? { result: { ...v, lines: [{ new: 1, text: 'WRONG' }], ...other } } : undefined;
      await panel.click('.row', 'filter.go');
      assert.ok(await panel.when(`!!document.querySelector('.tail .bad') && !document.querySelector('.line')`), JSON.stringify(other));
      await panel.click('.head button', 'ファイル');
    }
    const lines = [null, 3, 'x', {}, { new: '14', text: 'string' }, { new: 1.5, text: 'half' }, { new: -1, text: 'minus' }, { old: 0, text: 'zero' },
      { hunk: ['<img src=x>'] }, { new: 2 }, { new: 3, text: '<img src=x onerror="document.title=1">' }];
    for (const next of [0, -5, '9', 1.5]) {
      host.hook = q => q.cmd === 'lines' ? { result: { ...v, next, lines } } : undefined;
      const asked = host.of('lines').length;
      await panel.click('.row', 'filter.go');
      assert.ok(await panel.has('onerror', '.lines'), await panel.text());
      await panel.heard();
      assert.deepEqual(await panel.eval(`[...document.querySelectorAll('.line[data-i] .code')].map(c => c.textContent)`), ['', lines.at(-1).text], String(next));
      assert.equal(await panel.eval(`document.querySelectorAll('.tail button, main img').length + document.title`), '0yugao');
      for (let i = 0; i < 4; i++) await panel.press('ArrowDown');
      assert.equal(await panel.eval(`document.querySelector('.line.sel .code').textContent`), lines.at(-1).text);
      assert.equal(host.of('lines').length, asked + 1);
      await panel.click('.head button', 'ファイル');
    }
  },

  async 'panel lines: keys while the lines are on their way, a conversion\'s esc, and esc in the field'({ panel, host }) {
    await panel.click('#foot button', '行を選んで聞く');
    assert.ok(await panel.has('filter.go', '.card'));
    const go = host.hold('lines');
    await panel.click('.row', 'filter.go');
    assert.ok(await host.until(() => host.of('lines').length === 1));
    for (const key of ['ArrowUp', 'ArrowDown', 'Enter']) await panel.press(key);
    assert.equal(await panel.eval('!!open'), false);
    await go();
    assert.ok(await panel.has('strings.ToLower(q)', '.lines'), await panel.text());
    const key = (sel, more) => panel.eval(`document.querySelector('${sel}').dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...${JSON.stringify(more)} }))`);
    await panel.press('ArrowDown');
    await key('.lines', { key: 'Enter', isComposing: true });
    await key('.lines', { key: 'Escape', isComposing: true });
    await key('.lines', { key: 'Escape', keyCode: 229 });
    assert.equal(await panel.eval(`!open && !!document.querySelector('.lines .sel')`), true);
    await panel.press('Enter');
    assert.ok(await panel.when(`open?.checked?.ok && !document.querySelector('textarea').hidden`), await panel.text());
    await panel.type('消えない');
    await panel.press('Escape');
    await key('body', { key: 'Escape' });
    await panel.heard();
    assert.equal(await panel.eval(`open?.at.spot?.startsWith('R') && document.querySelector('textarea').value`), '消えない');
  },

  async 'panel lines: a page and a frame cannot ask for the diff, and are told nothing of it'({ browser, panel, host }) {
    host.files = [['filter.go', [['@', 0, 0, '@@ -14 +14 @@ SECRET-HEAD'], ['+', 0, 14, 'SECRET-LINE']]]];
    const p = browser.context.pages().find(x => x.url() === URL42);
    assert.ok(await browser.working(`Object.values(kept.tabs).some(t => t.diff)`));
    await browser.settle(p);
    await browser.inPage(p, `void chrome.runtime.onMessage.addListener(m => { (globalThis.got ??= []).push(JSON.stringify(m)); })`);
    await panel.click('#foot button', '行を選んで聞く');
    await panel.click('.row', 'filter.go');
    await panel.click('.line[data-i]', 'SECRET-LINE');
    assert.ok(await panel.when(`open?.checked?.ok && !document.querySelector('textarea').hidden`), await panel.text());
    await panel.type('行の下にも出る');
    assert.ok(await browser.changing(p, () => browser.frames(p).length === 1));
    const [f] = browser.frames(p), at = { repo: 'acme/tasknote', pr: 42 }, v = { base: 'b'.repeat(40), head: OLD };
    const asks = [{ type: 'files', ...at }, { type: 'lines', ...at, hash: F, ...v, from: 0 }, { type: 'check', ...at, spot: `R14:${F}`, ...v }];
    const before = [host.of('files').length, host.of('lines').length];
    for (const m of asks) {
      assert.equal(await browser.inPage(p, `chrome.runtime.sendMessage(${JSON.stringify(m)}).then(r => JSON.stringify(r ?? null), () => 'null')`), 'null', `page ${m.type}`);
    }
    for (const m of asks.slice(0, 2)) {
      assert.equal(await f.evaluate(async m => JSON.stringify(await chrome.runtime.sendMessage(m).catch(() => null) ?? null), m), 'null', `frame ${m.type}`);
    }
    assert.deepEqual([host.of('files').length, host.of('lines').length], before);
    const view = await f.evaluate(async () => JSON.stringify(await chrome.runtime.sendMessage({ type: 'view' })));
    await panel.click('button.p');
    assert.ok(await panel.has('行の下にも出る', '.talk'), await panel.text());
    await browser.settle(p);
    const told = await browser.inPage(p, `JSON.stringify(globalThis.got ?? [])`);
    assert.ok(told.includes('became') || told.includes('R14'), told);
    for (const all of [told, view, browser.said.join('\n'), JSON.stringify(host.heard)]) assert.ok(!all.includes('SECRET'), all.slice(0, 500));
    assert.ok(!told.includes('filter.go'), told);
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
