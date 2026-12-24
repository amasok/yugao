// Pages made to break what github.js puts in them: marks doubled or of another line, lines
// changed before they are sent, frames moved and navigated away by the page,
// frames of the page's own, the switch pressed over and over, and a large diff that never stops
// changing. Run with the cases of cases_page.mjs (npm run chrome:page), which gives its helpers.
import assert from 'node:assert/strict';
import { sleep, until } from './lib.mjs';

export default ({ F, G, MOD, URL42, cell, under, empty, sample }) => {
  const setText = (page, sel, text) => page.evaluate(([sel, text]) => {
    document.querySelector(sel).querySelector('.blob-code-inner').textContent = text;
  }, [sel, text]);
  const filled = frame => until(() => frame.eval(`!document.querySelector('textarea').hidden`));
  // ours are the rows of the frames, with the text of the line's row each is under.
  const lines = async page => (await under(page)).map(t => (t ?? '(no row above)').replace(/^[+\s]+/, ''));

  return {
    // ---- Another line --------------------------------------------------------------------------

    'attack: a row with the same mark and other text is put before the line: not asked': { pr: empty, async f({ browser, page, host }) {
      await page.evaluate(sel => {
        const row = document.querySelector(sel).parentElement, decoy = row.cloneNode(true);
        decoy.querySelector('.blob-code-inner').textContent = 'decoy';
        row.parentElement.prepend(decoy);
      }, cell('', F, 'R', 12));
      await browser.flower(page, `${cell('', F, 'R', 12)} >> nth=1`);
      const frame = await browser.frame(page, '手元の差分と合いません');
      assert.equal(await frame.eval(`document.querySelector('textarea').hidden`), true);
      assert.equal(host.of('ask').length, 0);
    } },

    'attack: the mark of another file is put on a line: not asked': { pr: empty, async f({ browser, page, host }) {
      await page.evaluate(([sel, id]) => {
        document.querySelector(sel).parentElement.querySelectorAll('td.blob-num')[1].id = id;
      }, [cell('', F, 'R', 12), `diff-${G}R32`]);
      // The first of that id in the page is now the line of the other file.
      await browser.flower(page, `tr:has(> [id="diff-${G}R32"]) > td.blob-code`);
      const frame = await browser.frame(page, '手元の差分と合いません');
      assert.equal(await frame.eval(`document.querySelector('textarea').hidden`), true);
      assert.equal(host.of('ask').length, 0);
    } },

    'attack: the line changed while the line is being compared again for sending: not asked': { pr: empty, async f({ browser, page, host }) {
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      assert.ok(await filled(frame));
      await frame.type('質問');
      await setText(page, `tr:has(> [id="diff-${F}R11"]) > td.blob-code`, '隣の行が変わった');
      await frame.press(MOD);
      // The host compares the lines sent with the question once more, and begins nothing.
      assert.ok(await frame.has('手元の差分と合いません', '.status'), await frame.text());
      assert.equal(host.of('ask').at(-1).place.rows.find(r => r.line === 11).text, '隣の行が変わった');
      assert.deepEqual(host.prs['acme/tasknote#42'].items, {});
      assert.equal(await frame.value(), '質問');
    } },

    'attack: moved to another pull request with the same lines while writing: nothing is said there': { async f({ browser, page, host }) {
      host.prs['acme/tasknote#7'] = { places: {}, items: {} };
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      assert.ok(await filled(frame));
      await frame.type('42 への質問');
      await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/7/files'));
      await frame.press(MOD).catch(() => {}); // the frame may be gone already
      await sleep(800);
      assert.equal(host.of('ask').filter(q => q.pr === 7).length, 0);
      assert.equal(host.of('say').length, 0);
      assert.ok(!(await browser.texts(page)).some(t => t.includes('42 への質問')));
    } },

    // ---- The frames ------------------------------------------------------------------------------

    'attack: a frame\'s row moved, or a row put before it: back under its line': { async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      await browser.frame(page, 'このテストで');
      const was = await lines(page);
      await page.evaluate(() => {
        const row = document.querySelector('tr.yugao-row');
        row.parentElement.prepend(row);
      });
      assert.ok(await until(async () => String(await lines(page)) === String(was)), String(await lines(page)));
      await browser.frame(page, '日本語でも');
      // A row put between the line and its frame, which itself is not touched.
      await page.evaluate(() => {
        const comment = document.createElement('tr');
        comment.innerHTML = '<td colspan="3">between</td>';
        document.querySelector('tr.yugao-row').before(comment);
      });
      assert.ok(await until(async () => String(await lines(page)) === String(was)), String(await lines(page)));
      // In a shadow root, the frames are none of the page's windows: it cannot send them elsewhere.
      assert.equal(await page.evaluate(() => window.length), 0);
      await browser.frame(page, '日本語でも');
      await browser.frame(page, 'このテストで');
      assert.equal(await page.evaluate(() => document.querySelectorAll('tr.yugao-row').length), 2);
      assert.equal(host.of('ask').length + host.of('say').length, 0);
    } },

    'attack: the page does not learn a frame\'s ticket from its own records': { async f({ browser, page }) {
      await page.evaluate(() => {
        globalThis.seen = [];
        const note = x => seen.push(String(x));
        new PerformanceObserver(l => l.getEntries().forEach(e => note(e.name))).observe({ type: 'resource', buffered: true });
        addEventListener('securitypolicyviolation', e => note(e.blockedURI));
      });
      await browser.flower(page, cell('', F, 'R', 12));
      await browser.frame(page, '12 行目について');
      const got = await page.evaluate(() => [...seen, ...performance.getEntries().map(e => e.name), document.documentElement.outerHTML]);
      // A ticket is 32 letters of hex (the hashes of the paths are 64).
      assert.deepEqual(got.filter(s => /frame\.html|chrome-extension:\/\/|\b[0-9a-f]{32}\b/.test(s)).map(s => s.slice(0, 200)), []);
    } },

    'attack: a frame of the page\'s own, at the frames\' address, shows and asks nothing': { async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      // As if the page had found out the address of this session, which github.js opens the
      // frames at (asked here in the extension's own world), and had no rule against frames.
      const session = await browser.context.newCDPSession(page), worlds = [];
      session.on('Runtime.executionContextCreated', e => worlds.push(e.context));
      await session.send('Runtime.enable');
      let address;
      for (const { id, auxData } of worlds) {
        if (auxData?.type !== 'isolated') continue;
        const r = await session.send('Runtime.evaluate', { contextId: id, expression: "globalThis.yugaoHere && chrome.runtime.getURL('frame.html')", returnByValue: true });
        address ||= r.result.value;
      }
      assert.match(String(address), /^chrome-extension:\/\/[\w-]+\/frame\.html$/);
      await browser.context.route(u => u.pathname === '/open', r => r.fulfill({ contentType: 'text/html', body: '<!doctype html><body>' }));
      const other = await browser.openPage('https://github.com/open');
      const before = host.heard.length;
      await other.evaluate(address => {
        for (const hash of ['', `#${'0'.repeat(32)}`, '#__proto__', '#constructor.dark']) {
          const f = document.createElement('iframe');
          f.src = address + hash;
          document.body.append(f);
        }
      }, address);
      await sleep(1500);
      assert.equal(browser.frames(other).length, 4);
      // They are the extension's page, loaded: what they show is nothing.
      assert.deepEqual(await Promise.all(browser.frames(other).map(f => f.evaluate(() => !!document.getElementById('main')))), [true, true, true, true]);
      assert.deepEqual((await browser.texts(other)).filter(t => t.trim()), []);
      assert.equal(host.heard.length, before);
    } },

    'attack: the switch pressed over and over: one frame for each talk, and what was written stays': { async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      await browser.flower(page, cell('', F, 'R', 12));
      const q = await browser.frame(page, '12 行目について');
      assert.ok(await filled(q));
      await q.type('連打の前の書きかけ');
      await sleep(200);
      await browser.worker.evaluate(async () => {
        for (let i = 0; i < 60; i++) {
          setVisible(i % 2 === 1);
          if (i % 7 === 0) await new Promise(r => setTimeout(r, 20));
        }
        setVisible(false);
      });
      await sleep(800);
      assert.equal(browser.frames(page).length, 0);
      assert.equal(await page.evaluate(() => document.querySelectorAll('tr.yugao-row, #yugao-ask').length), 0);
      await browser.worker.evaluate(() => setVisible(true));
      const back = await browser.frame(page, '12 行目について');
      assert.ok(await until(async () => await back.value() === '連打の前の書きかけ'));
      await browser.frame(page, '日本語でも');
      await browser.frame(page, 'このテストで');
      await sleep(800);
      assert.equal(await page.evaluate(() => document.querySelectorAll('tr.yugao-row').length), 3);
      assert.equal(host.of('ask').length + host.of('say').length, 0);
    } },

    // ---- A large page ------------------------------------------------------------------------------

    // The page is of the new form, with a talk whose line is not on it: each look goes over all.
    'attack: thirty thousand rows that never stop changing do not keep the page busy': { query: '?ui=new', pr() {
      const pr = sample();
      pr.places.th_away = { path: 'filter.go', hash: F, line: 999, side: 'R', local: true };
      pr.items.th_away = pr.items.th_b;
      return pr;
    }, async f({ browser, page }) {
      await browser.frame(page, '日本語でも');
      await page.evaluate(() => {
        const body = document.querySelector('tbody'), rows = [];
        for (let i = 0; i < 30000; i++) {
          const tr = document.createElement('tr');
          tr.innerHTML = `<td data-line-anchor="diff-${'0'.repeat(64)}R${i + 1}"><code><span></span><div>x</div></code></td>`;
          rows.push(tr);
        }
        body.append(...rows);
        // Not in the layout: the changes cost the page next to nothing by themselves.
        const spot = document.createElement('div');
        spot.hidden = true;
        document.body.append(spot);
        globalThis.churn = setInterval(() => spot.replaceChildren(document.createElement('i')), 5);
      });
      await sleep(2000);
      const session = await browser.context.newCDPSession(page);
      await session.send('Performance.enable');
      const busy = async () => (await session.send('Performance.getMetrics')).metrics.find(m => m.name === 'TaskDuration').value;
      const share = async () => {
        const [a, at] = [await busy(), Date.now()];
        await sleep(4000);
        return (await busy() - a) / ((Date.now() - at) / 1000);
      };
      const shown = await share();
      await browser.worker.evaluate(() => setVisible(false));
      await sleep(1000);
      const hidden = await share();
      console.log(`     busy ${shown.toFixed(3)} with yugao, ${hidden.toFixed(3)} without`);
      // A look every twenty times as long as it takes: a twentieth, and some room.
      assert.ok(shown - hidden < 0.2, `busy ${shown.toFixed(2)} with yugao, ${hidden.toFixed(2)} without`);
    } },

    // ---- The host gone ------------------------------------------------------------------------------

    'attack: the host cut while the line is compared: no question until it is compared': { pr: empty, async f({ browser, page, host }) {
      let cut = 0;
      host.hook = q => {
        if (q.cmd !== 'check' || cut++) return undefined;
        host.up = false;
        host.cut();
        return null;
      };
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      await sleep(1500);
      assert.equal(await frame.eval(`document.querySelector('textarea').hidden && document.querySelector('button.p').hidden`), true);
      assert.equal(host.of('ask').length, 0);
    } },
  };
};
