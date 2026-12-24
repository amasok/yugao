// Pages made to break what github.js puts in them: marks doubled or of another line, lines
// changed before they are sent, frames moved and navigated away by the page,
// frames of the page's own, the switch pressed over and over, and a large diff that never stops
// changing. Run with the cases of cases_page.mjs (npm run chrome:page), which gives its helpers.
import assert from 'node:assert/strict';
import { FILES } from './github.mjs';
import { word } from './lib.mjs';

export default ({ F, G, MOD, URL42, FIELD, cell, under, rows, empty, sample }) => {
  const setText = (page, sel, text) => page.evaluate(([sel, text]) => {
    document.querySelector(sel).querySelector('.blob-code-inner').textContent = text;
  }, [sel, text]);
  const filled = frame => frame.when(FIELD);
  const looked = page => page.evaluate(() => { document.dispatchEvent(new Event('visibilitychange')); });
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

    'attack: moved to another pull request with the same lines while writing: nothing is said there': { clock: true, async f({ browser, page, host }) {
      host.prs['acme/tasknote#7'] = { places: {}, items: {} };
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      assert.ok(await filled(frame));
      await frame.type('42 への質問');
      await page.evaluate(() => history.pushState({}, '', '/acme/tasknote/pull/7/files'));
      await frame.press(MOD).catch(() => {}); // the frame may be gone already
      await frame.heard().catch(() => {}); // what it asked before has come to the worker
      await browser.settle(page, 1000);
      assert.equal(host.of('ask').filter(q => q.pr === 7).length, 0);
      assert.equal(host.of('say').length, 0);
      assert.ok(!(await browser.texts(page)).some(t => t.includes('42 への質問')));
    } },

    'attack: the line changed before the new talk was begun: its frame is not under it': { pr: empty, clock: true, async f({ browser, page, host }) {
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      assert.ok(await filled(frame));
      await frame.type('前の行への質問');
      const go = host.hold('ask'), n = host.of('talks').length;
      await frame.press(MOD);
      assert.ok(await host.until(() => host.of('ask').length === 1));
      await setText(page, cell('', F, 'R', 12), 'まったく別の行');
      await go();
      assert.ok(await host.until(() => host.of('talks').length > n)); // the new talk is read
      await browser.settle(page, 4000);
      assert.deepEqual((await lines(page)).filter(t => t.includes('まったく別の行')), []);
    } },

    'attack: asked in one tab: not put under another line in the other': { pr: empty, clock: true, async f({ browser, page, host }) {
      const other = await browser.openPage(URL42);
      await setText(other, cell('', F, 'R', 12), '別のタブの別の行');
      await page.bringToFront();
      await browser.flower(page, cell('', F, 'R', 12));
      const frame = await browser.frame(page, '12 行目について');
      assert.ok(await filled(frame));
      await frame.type('こちらの行への質問');
      // The draft has its field under line 12 of the other tab too: refused there.
      await browser.frame(other, '手元の差分と合いません');
      await frame.press(MOD);
      assert.ok(await frame.has('こちらの行への質問', '.talk'));
      await other.bringToFront();
      await browser.settle(other, 4000);
      assert.deepEqual((await lines(other)).filter(t => t.includes('別のタブの別の行')), []);
      assert.equal(host.of('ask').length, 1);
    } },

    'attack: a talk\'s line changed while the comparison is refused: not left under it': { clock: true, async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      const n = host.of('check').length;
      host.hook = q => q.cmd === 'check' ? { error: 'rate', retry_after: 60 } : undefined;
      await setText(page, cell('', F, 'R', 14), 'まったく別の行');
      await browser.settle(page, 4000);
      assert.ok(host.of('check').length > n);
      assert.deepEqual((await lines(page)).filter(t => t.includes('まったく別の行')), []);
    } },

    'attack: the marks of two lines changed over in place: the frame goes to its own': { query: '?ui=new', async f({ browser, page }) {
      await browser.frame(page, '日本語でも');
      const [was] = await lines(page);
      await page.evaluate(([a, b]) => {
        const [x, y] = [a, b].map(m => document.querySelector(`td[data-line-anchor="${m}"]`));
        x.setAttribute('data-line-anchor', b);
        y.setAttribute('data-line-anchor', a);
      }, [`diff-${F}R14`, `diff-${F}R13`]);
      assert.ok(await browser.changing(page, async () => !(await lines(page)).includes(was)), String(await lines(page)));
    } },

    'attack: a talk that did not match is compared again when the diff here changes': {
      clock: true, pr: () => ({ places: { th_a: { path: 'filter.go', hash: F, line: 14, side: 'R', local: true } }, items: { th_a: [word('user:tui', '追いついたら出る', 1)] } }),
      async f({ browser, page, host }) {
        // The screen is ahead: the line before is another one here, and the talk's own is not.
        host.files = FILES.map(([p, rows]) => [p, rows.map(([k, l, r, t]) => [k, l, r, r === 13 && p === 'filter.go' ? `${t} // old` : t])]);
        const n = host.of('check').length;
        await page.reload();
        assert.ok(await host.until(() => host.of('check').length > n));
        await browser.settle(page, 2000);
        assert.equal(browser.frames(page).length, 0);
        const panel = await browser.openPanel(page);
        assert.ok(await panel.has('画面の行と合わない'));
        host.files = FILES; // fetched: the diff here is the screen's
        host.changed('acme/tasknote', 42);
        await browser.frame(page, '追いついたら出る');
        assert.ok(await panel.when(`!document.body.innerText.includes('画面の行と合わない')`));
      },
    },

    // ---- The frames ------------------------------------------------------------------------------

    'the talks cannot be read for a while: the frames stay, with why, and come back': { clock: true, async f({ browser, page, host }) {
      const frame = await browser.frame(page, '日本語でも');
      await frame.type('大事な書きかけ');
      host.hook = q => q.cmd === 'talks' ? { error: 'store_new' } : undefined;
      host.changed('acme/tasknote', 42);
      assert.ok(await frame.has('手元の記録が、新しい版の形です', '.status'), await frame.text());
      await browser.settle(page, 1000);
      assert.equal(browser.frames(page).length, 2);
      assert.equal(await frame.value(), '大事な書きかけ');
      assert.ok((await frame.text()).includes('14 行目'));
      // Put right: read again when the user is back at the page, more than three seconds after.
      host.hook = undefined;
      await browser.worker.evaluate(() => { clock.stop(); return clock.ahead(3001); });
      await looked(page);
      assert.ok(await frame.has('見張り中', '.status'), await frame.text());
      assert.equal(await frame.value(), '大事な書きかけ');
    } },

    'the worker begun again without the host: the frames stay': { clock: true, async f({ browser, page, host }) {
      const frame = await browser.frame(page, '日本語でも');
      await frame.type('大事な書きかけ');
      host.up = false;
      host.cut();
      assert.ok(await frame.has('つながりません', '.status'), await frame.text());
      // As after a restart: what is only in its memory is gone.
      await browser.worker.evaluate(() => { prs.clear(); lastPage.clear(); slotsIn.clear(); });
      await looked(page);
      await browser.settle(page, 1500);
      assert.equal(browser.frames(page).length, 2);
      assert.equal(await frame.value(), '大事な書きかけ');
      assert.ok((await frame.text()).includes('14 行目'), await frame.text());
    } },

    'a draft is not sent in the first second it is in sight': { clock: true, async f({ browser, page, host }) {
      const off = `document.querySelector('button.p').disabled`;
      const frame = await browser.frame(page, '日本語でも');
      await frame.type('畳んだ書きかけ');
      await frame.click('button', '畳む');
      assert.ok(await frame.when(`!document.querySelector('button.bar').hidden`));
      await frame.eval('clock.stop(); clock.ahead(5000)');
      assert.equal(await frame.eval(off), false);
      // Told by the frame itself, from when the button is in sight.
      await frame.eval(`(() => {
        const seen = globalThis.seen = [];
        new MutationObserver(() => {
          const b = document.querySelector('button.p');
          if (b.offsetParent) seen.push(b.disabled);
        }).observe(document.body, { subtree: true, childList: true, attributes: true });
      })()`);
      await frame.click('button.bar');
      assert.ok(await frame.when('seen.length'));
      await frame.eval('clock.ahead(999)');
      assert.equal(await frame.eval(off), true);
      await frame.press(MOD); // nor by the keys, which do not ask the button
      assert.deepEqual(await frame.eval('seen.filter(off => !off)'), []);
      await frame.eval('clock.ahead(51)'); // it is drawn again a little after the second
      assert.equal(await frame.eval(off), false);
      await frame.heard();
      assert.equal(host.of('say').length, 0);
      // Opened anew, too.
      await browser.context.addInitScript(() => { if (location.protocol === 'chrome-extension:') clock.stop(); });
      await page.reload();
      const again = await browser.frame(page, '日本語でも');
      assert.ok(await again.valued('畳んだ書きかけ'));
      assert.ok(await again.when(`view.link === 'ok' && view.talks`));
      await again.eval('clock.ahead(999)');
      assert.equal(await again.eval(off), true);
      await again.eval('clock.ahead(51)');
      assert.equal(await again.eval(off), false);
      await again.click('button.p');
      assert.ok(await host.until(() => host.of('say').length === 1));
    } },

    'attack: a frame\'s row moved, or a row put before it: back under its line': { async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      await browser.frame(page, 'このテストで');
      const was = await lines(page);
      await page.evaluate(() => {
        const row = document.querySelector('tr.yugao-row');
        row.parentElement.prepend(row);
      });
      assert.ok(await browser.changing(page, async () => String(await lines(page)) === String(was)), String(await lines(page)));
      await browser.frame(page, '日本語でも');
      // A row put between the line and its frame, which itself is not touched.
      await page.evaluate(() => {
        const comment = document.createElement('tr');
        comment.innerHTML = '<td colspan="3">between</td>';
        document.querySelector('tr.yugao-row').before(comment);
      });
      assert.ok(await browser.changing(page, async () => String(await lines(page)) === String(was)), String(await lines(page)));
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
      const address = await browser.inPage(page, `chrome.runtime.getURL('frame.html')`);
      assert.match(String(address), /^chrome-extension:\/\/[\w-]+\/frame\.html$/);
      await browser.context.route(u => u.pathname === '/open', r => r.fulfill({ contentType: 'text/html', body: '<!doctype html><body>' }));
      const other = await browser.openPage('https://github.com/open');
      const before = host.heard.length;
      await other.evaluate(address => Promise.all(['', `#${'0'.repeat(32)}`, '#__proto__', '#constructor.dark'].map(hash => new Promise(loaded => {
        const f = document.createElement('iframe');
        f.onload = loaded;
        f.src = address + hash;
        document.body.append(f);
      }))).then(() => {}), address);
      assert.equal(browser.frames(other).length, 4);
      // They are the extension's page, loaded: what they show is nothing. What they asked of the
      // worker is answered before what they are made to ask here, once for each thing a good one
      // asks one after another (the ticket, the view, the draft and the talk).
      for (let i = 0; i < 4; i++) {
        assert.deepEqual(await Promise.all(browser.frames(other).map(f => f.evaluate(`ask({ type: 'view' })`))), [null, null, null, null]);
      }
      assert.deepEqual(await Promise.all(browser.frames(other).map(f => f.evaluate(() => !!document.getElementById('main')))), [true, true, true, true]);
      assert.deepEqual((await browser.texts(other)).filter(t => t.trim()), []);
      assert.equal(host.heard.length, before);
    } },

    'attack: the switch pressed over and over: one frame for each talk, and what was written stays': { clock: true, async f({ browser, page, host }) {
      await browser.frame(page, '日本語でも');
      await browser.flower(page, cell('', F, 'R', 12));
      const q = await browser.frame(page, '12 行目について');
      assert.ok(await filled(q));
      await q.type('連打の前の書きかけ');
      assert.ok(await browser.working(`Object.values(kept.drafts).some(d => d.text === '連打の前の書きかけ')`));
      await browser.worker.evaluate(async () => {
        const [tab] = Object.keys(kept.tabs).map(Number);
        for (let i = 0; i < 60; i++) {
          setVisible(i % 2 === 1);
          if (i % 7 === 0) await toPage(tab, { type: 'where?' }); // the page has heard those before
        }
        setVisible(false);
      });
      await browser.settle(page, 1000);
      assert.equal(browser.frames(page).length, 0);
      assert.equal(await page.evaluate(() => document.querySelectorAll('tr.yugao-row, #yugao-ask').length), 0);
      await browser.worker.evaluate(() => setVisible(true));
      const back = await browser.frame(page, '12 行目について');
      assert.ok(await back.valued('連打の前の書きかけ'));
      await browser.frame(page, '日本語でも');
      await browser.frame(page, 'このテストで');
      await browser.settle(page, 3000);
      assert.equal(await rows(page), 3);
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
        // churned is when the page has changed n times more.
        let left = Infinity, over;
        globalThis.churned = n => new Promise(r => { left = n; over = r; });
        setInterval(() => {
          spot.replaceChildren(document.createElement('i'));
          if (--left === 0) over();
        }, 5);
      });
      const churned = n => page.evaluate(n => churned(n), n);
      await churned(400);
      const session = await browser.context.newCDPSession(page);
      await session.send('Performance.enable');
      const busy = async () => (await session.send('Performance.getMetrics')).metrics.find(m => m.name === 'TaskDuration').value;
      const share = async () => {
        const [a, at] = [await busy(), Date.now()];
        await churned(800);
        return (await busy() - a) / ((Date.now() - at) / 1000);
      };
      const shown = await share();
      await browser.worker.evaluate(() => setVisible(false));
      assert.ok(await browser.changing(page, async () => await rows(page) === 0));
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
      // Every try to connect again is over, and the frame says so.
      assert.ok(await browser.working(`kept.link.state === 'down'`));
      await frame.looked();
      assert.ok((await frame.text('.status')).includes('つながりません'), await frame.text());
      assert.equal(await frame.eval(`document.querySelector('textarea').hidden && document.querySelector('button.p').hidden`), true);
      assert.equal(host.of('ask').length, 0);
    } },
  };
};
