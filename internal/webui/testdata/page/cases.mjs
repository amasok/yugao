// The behavior of the approval page (assets/app.js), run by page_test.go: it gives, on
// stdin, the page as embedded and the server's answers made from its Go types; the names of
// the cases, each case's outcome and what the page sent go to stdout, a JSON a line.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { Page, assertion, settle } from "./dom.mjs";

const input = JSON.parse(readFileSync(0, "utf8"));
const copy = (x) => structuredClone(x);

// The server's answers (page_test.go): a (lane alpha), b (lane beta) and c (no lane) can be
// approved; g is a group of two.
const list = () => copy(input.list);
const [A, B, C] = input.list.screens;
const pathOf = (sc) => "/c/" + sc.scope.replace("/", "%2F") + "/" + sc.change;

// open is the page at path, its list read. begin answers with the items of what was asked.
async function open({ path = "/", state = null, data = list() } = {}) {
  const page = new Page({ html: input.html, js: input.js, path, state });
  page.data = data;
  page.on("GET /api/screens", () => page.data);
  page.on("POST /api/screens/open", (q) => ({ screen: copy(page.data.screens.find((s) => s.id === q.screen_id)) }));
  page.on("POST /api/approve/begin", (q) => ({ ...copy(input.begin), group: q.group,
    items: input.begin.items.filter((it) => q.screens.some((s) => s.id === it.id)) }));
  page.on("POST /api/approve/cancel", {});
  page.on("POST /api/approve/finish", input.finish);
  pages.push(page);
  await page.start();
  return page;
}
let pages = [];

const status = (page) => page.$("status").textContent;
const row = (page, sc) => {
  const li = [...page.$("ok-list").children, ...page.$("tui-list").children].find((e) => e.textContent.includes(sc.head));
  assert.ok(li, "no row of " + sc.head);
  return li;
};
const box = (page, sc) => row(page, sc).children.find((e) => e.tag === "input");
const heads = (page) => [A, B, C].filter((sc) => page.$("ok-list").textContent.includes(sc.head)).map((sc) => sc.head);
const button = (page, text) => {
  const b = page.all().find((e) => e.tag === "button" && e.textContent.startsWith(text));
  assert.ok(b, "no button " + text);
  return b;
};

// choose opens sc's screen and picks it; ask then opens the confirmation.
async function choose(page, sc) {
  await page.click(row(page, sc));
  await page.click(box(page, sc));
}
async function ask(page, ...scs) {
  for (const sc of scs) await choose(page, sc);
  await page.click(page.$("approve"));
}
// openGroup opens the screen of the group's item to approve, and closes it: only then can the
// group be approved.
async function openGroup(page) {
  await page.click(button(page, "開く"));
  await page.click(page.$("detail-close"));
  page.groupOpened = true;
}
const refused = (page, message) => {
  assert.equal(status(page), message);
  assert.equal(page.$("status").className, "ng");
  assert.ok(page.$("results-box").hidden, "results are shown");
  assert.equal(page.$("results").textContent, "");
};
const byThePage = (page) => page.requests.filter((q) => q.method === "POST");

const cases = {
  // ---- what is sent ----

  async "every POST carries the CSRF token as JSON"() {
    const page = await open();
    page.on("POST /api/screens/refresh", list());
    page.on("POST /api/screens/pick", { screen: A });
    page.on("POST /api/groups/exclude", list());
    page.on("POST /api/groups/discard", list());
    await page.click(page.$("refresh"));
    await page.click(row(page, A));
    await page.select(page.all(page.$("detail-body")).find((e) => e.tag === "select"), "REQUEST_CHANGES");
    await page.click(button(page, "外す"));
    await page.click(button(page, "組を捨てる"));
    await page.click(box(page, A));
    await page.click(page.$("approve"));
    await page.click(page.$("confirm-cancel"));
    await page.click(page.$("approve"));
    await page.click(page.$("confirm-ok"));
    assert.deepEqual([...new Set(byThePage(page).map((q) => q.path))].sort(), ["/api/approve/begin", "/api/approve/cancel",
      "/api/approve/finish", "/api/groups/discard", "/api/groups/exclude", "/api/screens/open", "/api/screens/pick", "/api/screens/refresh"]);
    for (const q of byThePage(page)) {
      assert.deepEqual(q.headers, { "Content-Type": "application/json", "X-Yugao-CSRF": input.csrf, "X-Yugao-Page": input.page }, q.path);
      assert.equal(q.credentials, "same-origin", q.path);
    }
  },

  async "only what was opened and picked is approved, with the passkey's answer"() {
    const page = await open();
    assert.ok(!page.pressable(page.$("approve")), "approve can be pressed with nothing picked");
    assert.ok(!page.pressable(box(page, A)), "a screen not opened can be picked");
    await ask(page, A);
    assert.deepEqual(page.sent("/api/approve/begin")[0].body, { screens: [{ id: A.id, rev: A.rev }] });
    assert.equal(page.$("confirm-list").children.length, 1);
    assert.ok(page.$("confirm-list").textContent.includes(A.head));
    assert.equal(page.passkeys.length, 0, "the passkey was asked before the confirmation");
    await page.click(page.$("confirm-ok"));
    const asked = page.passkeys[0];
    assert.equal(asked.userVerification, "required");
    assert.equal(asked.rpId, input.begin.rp_id);
    assert.equal(Buffer.from(asked.challenge).toString("base64url"), input.begin.challenge);
    assert.deepEqual(asked.allowCredentials.map((c) => Buffer.from(c.id).toString("base64url")), input.begin.allow_credentials);
    assert.deepEqual(page.sent("/api/approve/finish").map((q) => q.body), [{ session: input.begin.session, credential_id: "-_8",
      client_data_json: "AQ", authenticator_data: "AgM", signature: "_---Bw" }]);
  },

  async "a group is approved with its approvable items and its rev"() {
    const page = await open();
    const g = input.list.groups[0];
    assert.ok(!page.pressable(button(page, "この組を承認")), "a group not opened can be approved");
    assert.ok(page.$("groups").textContent.includes("まだ開いていない件: [1]"));
    await openGroup(page);
    assert.ok(!page.$("groups").textContent.includes("まだ開いていない件"));
    await page.click(button(page, "この組を承認"));
    assert.deepEqual(page.sent("/api/approve/begin")[0].body,
      { screens: [{ id: g.items[0].screen_id, rev: 4 }], group: g.id, rev: g.rev });
  },

  // ---- a screen is chosen only once the server gave it whole ----

  async "a screen the server does not give is not shown nor picked"() {
    const page = await open();
    page.on("POST /api/screens/open", { error: "一覧にない画面です" }, 409);
    await page.click(row(page, A));
    assert.equal(status(page), "一覧にない画面です");
    assert.ok(page.$("detail").hidden && !page.pressable(box(page, A)));
  },

  async "what is drawn and approved is what the server gave, not the list's"() {
    const page = await open();
    const now = copy(A);
    now.rev = A.rev + 1;
    now.approval_fp = "given-now";
    page.on("POST /api/screens/open", { screen: now });
    await ask(page, A);
    assert.ok(page.$("detail-title").textContent.includes("given-now"));
    assert.deepEqual(page.sent("/api/approve/begin")[0].body, { screens: [{ id: A.id, rev: A.rev + 1 }] });
  },

  async "an answer after another screen was opened, or the list again, is not drawn"() {
    const page = await open();
    const answer = page.hold("POST /api/screens/open");
    await page.click(row(page, A));
    page.on("POST /api/screens/open", { screen: copy(C) });
    await page.click(row(page, C));
    await answer({ screen: copy(A) });
    assert.ok(page.$("detail-title").textContent.includes(C.head));
    assert.ok(!page.pressable(box(page, A)), "a screen not drawn can be picked");
    const late = page.hold("POST /api/screens/open");
    await page.click(row(page, A));
    await page.click(page.$("detail-close"));
    await late({ screen: copy(A) });
    assert.ok(page.$("detail").hidden, "a screen closed is drawn");
  },

  async "a begin refused as not opened takes the choice off"() {
    const page = await open();
    await choose(page, C);
    page.on("POST /api/approve/begin", { error: "まだ開いていない画面があります", not_opened: [A.id] }, 409);
    await ask(page, A);
    refused(page, "まだ開いていない画面があります");
    assert.ok(!page.pressable(box(page, A)) && !box(page, A).checked);
    assert.ok(box(page, C).checked, "a screen that was opened is let go of");
  },

  async "a group the browser may not approve cannot be"() {
    const data = list();
    Object.assign(data.groups[0], { web_approvable: false, why_not_web: "TUI で" });
    const page = await open({ data });
    await openGroup(page);
    assert.ok(!page.pressable(button(page, "この組を承認")));
  },

  // ---- a refusal or a failure is not shown as approved ----

  async "a refused begin opens no confirmation"() {
    const page = await open();
    page.on("POST /api/approve/begin", { error: "間を空けてください" }, 429);
    await ask(page, A);
    assert.ok(!page.$("confirm").open);
    refused(page, "間を空けてください");
    assert.equal(page.passkeys.length, 0);
  },

  async "a begin with every screen left out cannot be confirmed"() {
    const page = await open();
    page.on("POST /api/approve/begin", { items: [], excluded: [{ id: A.id, message: "中身が変わりました" }] });
    await ask(page, A);
    assert.ok(page.$("confirm-excluded").textContent.includes("中身が変わりました"));
    assert.ok(!page.pressable(page.$("confirm-ok")));
  },

  async "a begin that differs from what the page shows cannot be confirmed"() {
    for (const change of [{ event: "APPROVE" }, { sends: 2 }, { rev: A.rev + 1 }, { reviewers: ["mallory"] }, { send_mode: "pending" }]) {
      const page = await open();
      page.on("POST /api/approve/begin", { ...copy(input.begin), items: [{ ...copy(input.begin.items[0]), ...change }] });
      await ask(page, A);
      assert.ok(page.$("confirm").open);
      assert.ok(!page.pressable(page.$("confirm-ok")), "confirmed with " + JSON.stringify(change));
    }
  },

  async "a passkey refused or cancelled sends no approval and tells the server"() {
    for (const passkey of [async () => { throw new Error("NotAllowedError"); }, async () => null]) {
      const page = await open();
      page.passkey = passkey;
      await ask(page, A);
      await page.click(page.$("confirm-ok"));
      refused(page, "本人確認ができませんでした。もう一度押してください");
      assert.equal(page.sent("/api/approve/finish").length, 0);
      assert.deepEqual(page.sent("/api/approve/cancel").map((q) => q.body), [{ session: input.begin.session }]);
    }
  },

  async "the confirmation cancelled by its button or Esc approves nothing"() {
    for (const leave of [(page) => page.click(page.$("confirm-cancel")), (page) => page.esc()]) {
      const page = await open();
      await ask(page, A);
      await leave(page);
      assert.ok(!page.$("confirm").open);
      assert.equal(page.passkeys.length, 0);
      assert.deepEqual(page.sent("/api/approve/cancel").map((q) => q.body), [{ session: input.begin.session }]);
    }
  },

  async "a refused finish is shown as refused"() {
    for (const [status, body, message] of [[400, { error: "期限が切れました" }, "期限が切れました"], [500, undefined, "失敗しました (500)"]]) {
      const page = await open();
      page.on("POST /api/approve/finish", body, status);
      await ask(page, A);
      await page.click(page.$("confirm-ok"));
      refused(page, message);
      assert.ok(!page.$("lane-select").disabled, "the lane cannot be changed after a refusal");
    }
  },

  async "a screen not approved is marked so among those approved"() {
    const page = await open();
    page.on("POST /api/approve/finish", { done: true, results: [{ ...input.finish.results[0], head: A.head },
      { ...input.finish.results[0], head: B.head, approved: false, message: "断りました" }] });
    await ask(page, A, B);
    await page.click(page.$("confirm-ok"));
    const [ok, no] = page.$("results").children;
    assert.ok(ok.textContent.startsWith("✓ ") && ok.textContent.includes(A.head) && ok.className === "ok");
    assert.ok(no.textContent.startsWith("✗ ") && no.textContent.includes(B.head) && no.className === "ng");
    assert.ok(no.textContent.includes("断りました"));
    assert.ok(!page.pressable(page.$("approve")), "what was approved is still picked");
  },

  async "results are shown only once the server is done"() {
    const page = await open();
    const results = "GET /api/results/" + input.begin.session;
    page.on("POST /api/approve/finish", { done: false, results: [] });
    page.on(results, { done: false, results: [] });
    await ask(page, A);
    await page.click(page.$("confirm-ok"));
    await page.runTimers();
    assert.equal(status(page), "承認しています…");
    assert.ok(page.$("results-box").hidden, "results are shown before the server is done");
    page.on(results, input.finish);
    await page.runTimers();
    assert.equal(page.$("results").children.length, 1);
    assert.equal(page.sent("/api/results/" + input.begin.session).length, 2);
  },

  async "results that cannot be read are not shown as approved"() {
    const page = await open();
    page.on("POST /api/approve/finish", { done: false, results: [] });
    page.on("GET /api/results/" + input.begin.session, { error: "x" }, 500);
    await ask(page, A);
    await page.click(page.$("confirm-ok"));
    await page.runTimers();
    refused(page, "結果を読めません。TUI で確かめてください");
    assert.equal(page.timers.length, 0, "the page asks on");
  },

  // ---- pressed twice, and back, while an approval runs ----

  async "pressed twice, the approval is sent once"() {
    const page = await open();
    let touch;
    const touched = new Promise((ok) => { touch = ok; });
    page.passkey = () => touched;
    const answer = page.hold("POST /api/approve/finish");
    await ask(page, A);
    assert.ok(page.press(page.$("confirm-ok")));
    page.press(page.$("confirm-ok"));
    await settle();
    page.press(page.$("confirm-ok"));
    touch(assertion());
    await settle();
    page.press(page.$("confirm-ok"));
    await answer(input.finish);
    assert.equal(page.passkeys.length, 1);
    assert.equal(page.sent("/api/approve/finish").length, 1);
  },

  async "back while approving adds no entry of the same path"() {
    const page = await open();
    await page.click(row(page, C));
    await page.click(page.$("detail-close"));
    assert.deepEqual(page.entries.map((e) => e.path), ["/", pathOf(C), "/"]);
    // From the list, two back is the list again: the same path.
    await approving(page, C, false);
    await page.go(-2);
    assert.deepEqual(page.entries.map((e) => e.path), ["/", pathOf(C), "/"], "an entry was added");
    assert.equal(page.path, "/");
    await page.answer(input.finish);
    assert.equal(page.$("results").children.length, 1, "the approval was let go of");
  },

  async "back while approving stays on the screen, and works after it"() {
    const page = await open();
    await approving(page, A, true);
    assert.equal(page.path, pathOf(A));
    await page.go(-1);
    assert.deepEqual(page.entries.map((e) => e.path), ["/", pathOf(A)]);
    assert.equal(page.path, pathOf(A));
    assert.ok(!page.$("detail").hidden);
    assert.equal(page.sent("/api/approve/cancel").length, 0);
    await page.answer(input.finish);
    assert.equal(page.$("results").children.length, 1);
    await page.go(-1);
    assert.equal(page.path, "/");
    assert.ok(page.$("detail").hidden);
  },

  async "the lane and the picks cannot be changed while approving"() {
    const page = await open({ path: "/l/alpha" });
    await approving(page, A, true);
    assert.ok(!page.pressable(page.$("lane-select")) && !page.pressable(page.$("lane-all")));
    const select = page.all(page.$("detail-body")).find((e) => e.tag === "select");
    assert.ok(!page.pressable(select));
    await page.answer(input.finish);
    assert.ok(page.pressable(page.$("lane-select")) && page.pressable(page.$("lane-all")));
  },

  async "a group is left as it is while approving"() {
    const page = await open();
    await approving(page, A, true);
    const before = byThePage(page).length;
    assert.ok(!page.pressable(button(page, "この組を承認")));
    for (const b of ["外す", "戻す", "組を捨てる"]) await page.click(button(page, b));
    assert.equal(byThePage(page).length, before);
    assert.deepEqual(page.confirms, []);
    await page.answer(input.finish);
  },

  // ---- while the server's begin or the passkey is waited for ----

  async "the lane stays while a begin is waited for, by its controls and by the history"() {
    // The history: all, beta, all, then a's screen (and one more to go forward to).
    for (const n of [-1, -2, -3, 1]) {
      const page = await open();
      await page.select(page.$("lane-select"), "l:beta");
      await page.click(page.$("lane-all"));
      await choose(page, A);
      if (n > 0) {
        await page.click(page.$("detail-close"));
        await page.select(page.$("lane-select"), "l:beta");
        await page.go(-2);
        await page.click(box(page, A));
      }
      const answer = page.hold("POST /api/approve/begin");
      await page.click(page.$("approve"));
      assert.ok(!page.pressable(page.$("lane-select")), "the lane can be chosen");
      await page.go(n);
      assert.deepEqual(heads(page), [A.head, B.head, C.head], "the lane changed by " + n);
      assert.equal(page.path, pathOf(A));
      assert.ok(!page.$("detail").hidden);
      await answer(beginOf(A));
      assert.ok(page.$("confirm").open);
      assert.ok(page.pressable(page.$("confirm-ok")));
      await page.click(page.$("confirm-cancel"));
      free(page);
      await page.select(page.$("lane-select"), "l:beta");
      assert.deepEqual(heads(page), [B.head]);
    }
  },

  async "the lane's band cannot be pressed while a begin is waited for"() {
    const page = await open({ path: "/l/alpha" });
    const answer = page.hold("POST /api/approve/begin");
    await ask(page, A);
    assert.ok(!page.pressable(page.$("lane-all")));
    await answer(beginOf(A));
    await page.click(page.$("confirm-cancel"));
    assert.ok(page.pressable(page.$("lane-all")));
  },

  async "what is no longer shown or picked when the begin answers cannot be confirmed"() {
    const moved = list();
    moved.screens[0].lane = "beta";
    for (const leave of [
      (page) => { page.on("POST /api/screens/refresh", moved); return page.click(page.$("refresh")); },
      async (page) => { if (page.pressable(box(page, A))) await page.click(box(page, A)); },
    ]) {
      const page = await open({ path: "/l/alpha" });
      const answer = page.hold("POST /api/approve/begin");
      await ask(page, A);
      await leave(page);
      page.data = moved;
      await answer(beginOf(A));
      assert.ok(!page.pressable(page.$("confirm-ok")), "what the page does not show as picked can be confirmed");
    }
    // A group too: its lane is another when the begin answers.
    const page = await open({ path: "/l/beta" });
    await openGroup(page);
    const answer = page.hold("POST /api/approve/begin");
    await page.click(button(page, "この組を承認"));
    const other = list();
    other.groups[0].lane = "alpha";
    page.data = other;
    page.on("POST /api/screens/refresh", other);
    await page.click(page.$("refresh"));
    await answer({ ...copy(input.begin), group: input.list.groups[0].id, items: input.begin.items.slice(3) });
    assert.ok(!page.pressable(page.$("confirm-ok")), "a group not shown can be confirmed");
  },

  async "approve pressed twice begins once, and can be pressed again after a refusal"() {
    const page = await open();
    await openGroup(page);
    const answer = page.hold("POST /api/approve/begin");
    await choose(page, A);
    assert.ok(page.press(page.$("approve")));
    page.press(page.$("approve"));
    await settle();
    page.press(page.$("approve"));
    page.press(button(page, "この組を承認"));
    await settle();
    assert.equal(page.sent("/api/approve/begin").length, 1);
    await answer({ error: "間を空けてください" }, 429);
    refused(page, "間を空けてください");
    free(page);
  },

  async "a group's approve pressed twice begins once, its screen open or closed"() {
    for (const detail of [false, true]) {
      const page = await open();
      await openGroup(page);
      if (detail) await page.click(row(page, A));
      const answer = page.hold("POST /api/approve/begin");
      assert.ok(page.press(button(page, "この組を承認")));
      page.press(button(page, "この組を承認"));
      await settle();
      assert.ok(!page.pressable(button(page, "この組を承認")));
      assert.equal(page.sent("/api/approve/begin").length, 1);
      await answer({ error: "組が変わりました" }, 409);
      refused(page, "組が変わりました");
      assert.ok(page.pressable(button(page, "この組を承認")), "the group cannot be approved again");
    }
  },

  async "nothing else is begun while the passkey is waited for or the approval sent"() {
    for (const detail of [false, true]) {
      const page = await open();
      await openGroup(page);
      let touch;
      page.passkey = () => new Promise((ok) => { touch = ok; });
      const answer = page.hold("POST /api/approve/finish");
      await choose(page, A);
      if (!detail) await page.click(page.$("detail-close"));
      await page.click(page.$("approve"));
      await page.click(page.$("confirm-ok"));
      const held = async (when) => {
        assert.ok(!page.pressable(page.$("approve")), "approve can be pressed " + when);
        assert.ok(!page.pressable(button(page, "この組を承認")), "the group can be approved " + when);
        assert.ok(!page.pressable(page.$("lane-select")), "the lane can be chosen " + when);
        const path = page.path;
        await page.go(-1);
        assert.equal(page.path, path);
        assert.equal(page.sent("/api/approve/cancel").length, 0);
      };
      await held("while the passkey is waited for");
      touch(assertion());
      await settle();
      assert.equal(status(page), "承認しています…");
      await held("while the approval is sent");
      await answer(input.finish);
      assert.ok(page.pressable(button(page, "この組を承認")) && page.pressable(page.$("lane-select")));
      assert.equal(page.sent("/api/approve/begin").length, 1);
    }
  },

  async "an approval that failed or was cancelled can be pressed again"() {
    const ok = (page) => page.click(page.$("confirm-ok"));
    const ends = {
      "a begin refused": [(page) => page.on("POST /api/approve/begin", { error: "x" }, 500), () => {}],
      "a begin not answered": [(page) => page.on("POST /api/approve/begin", () => { throw new Error("x"); }), () => {}],
      "the confirmation cancelled": [() => {}, (page) => page.click(page.$("confirm-cancel"))],
      "Esc": [() => {}, (page) => page.esc()],
      "the passkey refused": [(page) => { page.passkey = async () => { throw new Error("x"); }; }, ok],
      "no passkey": [(page) => { page.passkey = async () => null; }, ok],
      "a finish refused": [(page) => page.on("POST /api/approve/finish", { error: "x" }, 400), ok],
      "results not read": [(page) => {
        page.on("POST /api/approve/finish", { done: false, results: [] });
        page.on("GET /api/results/" + input.begin.session, { error: "x" }, 500);
      }, async (page) => { await ok(page); await page.runTimers(); }],
    };
    for (const [name, [set, end]] of Object.entries(ends)) {
      for (const detail of [false, true]) {
        const page = await open();
        set(page);
        await choose(page, A);
        if (!detail) await page.click(page.$("detail-close"));
        await page.click(page.$("approve"));
        await end(page);
        free(page, name);
      }
    }
  },

  async "the results of the last approval go when the next one begins"() {
    for (const [set, end, message] of [
      [(page) => { page.passkey = async () => { throw new Error("NotAllowedError"); }; }, (page) => page.click(page.$("confirm-ok")),
        "本人確認ができませんでした。もう一度押してください"],
      [(page) => page.on("POST /api/approve/begin", { error: "間を空けてください" }, 429), () => {}, "間を空けてください"],
    ]) {
      const page = await open();
      await ask(page, A);
      await page.click(page.$("confirm-ok"));
      assert.ok(page.$("results").textContent.startsWith("✓ "));
      set(page);
      await ask(page, B);
      await end(page);
      refused(page, message);
    }
  },

  // ---- the server's texts are texts ----

  async "a text from the server is never read as HTML"() {
    const evil = '<img src=x onerror="alert(1)"><script>alert(1)</script>&lt;b&gt;';
    const data = list();
    const [a] = data.screens;
    Object.assign(a, { head: "head" + evil, lane: "alpha" });
    Object.assign(a.screen, { repo: evil, warnings: [evil] });
    Object.assign(a.screen.sends[0], { label: "label" + evil, text: { title: evil, body: evil + "\n" + evil, bytes: 1, hidden: [evil] },
      author: evil, proposed_event: "APPROVE", proposed_by: evil, proposed_reason: evil });
    Object.assign(data.groups[0], { created_by: evil, rationale: "why" + evil + "\nmore", notes: [evil] });
    Object.assign(data, { not_your_turn: [evil], note: evil });
    data.sections.push({ scope: evil, status: "held", reason: evil, approvals: 1, open: false });
    const page = await open({ data });
    page.on("POST /api/approve/begin", { ...copy(input.begin), items: [{ ...copy(input.begin.items[0]), head: "begin" + evil, points: [evil] }],
      excluded: [{ id: B.id, message: evil }] });
    page.on("POST /api/approve/finish", { done: true, results: [{ ...input.finish.results[0], head: evil, message: "result" + evil }] });
    const seen = (id, text) => assert.ok(page.$(id).textContent.includes(text), id + " does not show " + text);
    await page.click(page.$("ok-list").children.find((e) => e.textContent.includes(evil)));
    seen("ok-list", "head" + evil);
    seen("groups", "why" + evil);
    seen("sections", evil);
    seen("sections-more", evil);
    seen("other", evil);
    seen("detail-title", "head" + evil);
    seen("detail-body", "label" + evil);
    await page.click(page.$("detail-pick"));
    await page.click(page.$("approve"));
    seen("confirm-list", "begin" + evil);
    seen("confirm-excluded", evil);
    await page.click(page.$("confirm-ok"));
    seen("results", "result" + evil);
    page.on("POST /api/screens/refresh", { error: "error" + evil }, 500);
    await page.click(page.$("refresh"));
    seen("status", "error" + evil);
    // The other half of this case is in dom.mjs: a use of innerHTML and the like, or an
    // element that only a text could ask for, fails it.
  },

  // ---- the lanes and the history ----

  async "the path's lane narrows the list"() {
    assert.deepEqual(heads(await open()), [A.head, B.head, C.head]);
    const page = await open({ path: "/l/alpha" });
    assert.deepEqual(heads(page), [A.head]);
    assert.equal(page.$("lane-select").value, "l:alpha");
    assert.equal(page.$("lane-band").textContent, "レーン alpha で絞っています (1 件) ・ ほかに 3 件"); // the group's too
    assert.ok(page.$("groups-box").hidden, "a group of another lane is shown");
    // A path that names no lane: all.
    assert.deepEqual(heads(await open({ path: "/l/-x" })), [A.head, B.head, C.head]);
  },

  async "a lane chosen is a path, and back and forward follow it"() {
    const page = await open();
    const select = page.$("lane-select");
    await page.select(select, "l:alpha");
    assert.equal(page.path, "/l/alpha");
    assert.deepEqual(heads(page), [A.head]);
    await page.select(select, "-");
    assert.equal(page.path, "/");
    assert.deepEqual(heads(page), [C.head]);
    await page.click(page.$("lane-all"));
    assert.deepEqual(heads(page), [A.head, B.head, C.head]);
    const at = [];
    for (const n of [-1, -1, -1, 1]) { await page.go(n); at.push(heads(page)); }
    assert.deepEqual(at, [[C.head], [A.head], [A.head, B.head, C.head], [A.head]]);
    assert.equal(page.entries.length, 4, "back or forward added an entry");
  },

  async "a screen opened from a lane goes back to it"() {
    const page = await open({ path: "/l/alpha" });
    await page.click(row(page, A));
    assert.equal(page.path, pathOf(A));
    assert.deepEqual(heads(page), [A.head]);
    await page.click(row(page, A));
    assert.equal(page.entries.length, 2, "pressed again, the open screen added an entry");
    await page.click(page.$("detail-close"));
    assert.equal(page.path, "/l/alpha");
    await page.go(-1);
    assert.equal(page.path, pathOf(A));
    assert.ok(!page.$("detail").hidden);
    assert.deepEqual(heads(page), [A.head]);
    // The same path loaded again takes the lane from the history.
    const again = await open({ path: pathOf(A), state: page.entries[page.at].state });
    assert.deepEqual(heads(again), [A.head]);
    assert.ok(again.$("detail-title").textContent.includes(A.head));
  },

  async "a change of the lane lets go of the picks and of the confirmation"() {
    const page = await open();
    await page.select(page.$("lane-select"), "l:alpha");
    await ask(page, A);
    assert.ok(page.$("confirm").open);
    await page.go(-2);
    assert.equal(page.path, "/");
    assert.ok(!page.$("confirm").open);
    assert.deepEqual(page.sent("/api/approve/cancel").map((q) => q.body), [{ session: input.begin.session }]);
    assert.ok(!page.pressable(page.$("approve")), "a pick is kept");
    assert.ok(!box(page, A).checked);
  },

  async "a screen changed elsewhere is to be opened and picked again"() {
    const page = await open();
    await choose(page, A);
    await page.click(page.$("detail-close"));
    assert.ok(page.pressable(page.$("approve")));
    page.data.screens[0].rev++;
    page.on("POST /api/screens/refresh", page.data);
    await page.click(page.$("refresh"));
    assert.ok(!page.pressable(page.$("approve")), "what the user did not see is picked");
    assert.ok(!page.pressable(box(page, A)));
  },

  async "a screen's own path opens its section once and shows it"() {
    const closed = list();
    closed.screens = [];
    closed.sections[0].open = false;
    const page = new Page({ html: input.html, js: input.js, path: pathOf(B) });
    pages.push(page);
    page.on("GET /api/screens", closed);
    page.on("POST /api/repos/open", list());
    page.on("POST /api/screens/open", { screen: copy(B) });
    await page.start();
    assert.deepEqual(page.sent("/api/repos/open").map((q) => q.body), [{ scope: B.scope }]);
    assert.ok(!page.$("detail").hidden);
    assert.ok(page.$("detail-title").textContent.includes(B.head));
    assert.ok(!page.pressable(page.$("approve")), "a screen is picked by a link");
    assert.equal(page.entries.length, 1);
  },

  // ---- one pull request over one of the user's own, and GitHub's stack ----

  async "one pull request says of the stack in its screen and in the confirmation"() {
    const stacked = "GitHub の stack に足す (#12 の上。全部で 3 枚)";
    const plain = "GitHub の stack にはしません (base でつなぐだけ)";
    for (const [name, set, inBody, inDialog, not] of [
      ["in", {}, [stacked, "PR ができたあと"], [stacked], ["agent の案", plain]],
      ["out", { stack: false }, [stacked, "いまは入れません"], [plain], ["agent の案"]],
      ["proposed", { advice: { choice: "add" } }, [stacked + "  [agent の案]"], [stacked + "  [agent の案]"], [plain]],
      ["proposed, taken out", { stack: false, advice: { choice: "add" } }, [stacked + "  [agent の案]"], [plain, "agent の案: stack に足す"], []],
      ["proposed none", { stack: false, advice: { choice: "none" } }, ["agent の案: stack にしない"], [plain, "agent の案: stack にしない"], ["[agent の案]"]],
      ["kept", { advice: { choice: "none", kept: true } }, ["前の承認の選びのままにしました (agent の案: stack にしない)"],
        [stacked, "前の承認の選びのままにしました (agent の案: stack にしない)"], ["[agent の案]"]],
      ["not used", { advice: { choice: "new", why: "#12 はもう stack に入っています" } }, ["agent の案は使いません: #12 はもう stack に入っています"],
        [stacked, "agent の案は使いません: #12 はもう stack に入っています"], ["[agent の案]"]],
      ["a new one", { add_to: undefined, size: 2, advice: { choice: "new" } }, ["新しい GitHub の stack を作る (#12 と合わせて 2 枚)  [agent の案]"],
        ["新しい GitHub の stack を作る (#12 と合わせて 2 枚)  [agent の案]"], []],
      ["with others", { with: [12, 13], size: 4 }, ["GitHub の stack に足す (#12 の上。#13 も足す。全部で 4 枚)"],
        ["GitHub の stack に足す (#12 の上。#13 も足す。全部で 4 枚)"], []],
      ["cannot", { stack: false, can_stack: false, why: "WHY" }, ["GitHub の stack には入れられません", "WHY", "PR は出せます"], [plain, "WHY"], []],
      ["cannot, proposed", { stack: false, can_stack: false, why: "WHY", advice: { choice: "add", why: "WHY" } }, ["agent の案は使いません: WHY"],
        [plain, "agent の案は使いません: WHY"], ["[agent の案]"]],
    ]) {
      const { page, sc } = await openOne(set);
      const body = page.$("detail-body").textContent;
      for (const w of inBody) assert.ok(body.includes(w), name + ": the screen has no " + w + ": " + body);
      for (const w of ["PR of feat-y", "PR #12 (もうある)", "main"]) assert.ok(body.includes(w), name + ": the screen has no " + w + ": " + body);
      assert.ok(!body.includes("下から順に"), name + ": told as several");
      assert.ok(body.split("WHY").length <= 2, name + ": why is told twice");
      const cb = stackBox(page);
      assert.equal(cb.checked, sc.screen.choices.publish_stack.stack, name);
      assert.equal(page.pressable(cb), sc.screen.choices.publish_stack.can_stack, name);
      await askOne(page);
      const dialog = page.$("confirm-list").textContent;
      for (const w of [...inDialog, "出す PR:"]) assert.ok(dialog.includes(w), name + ": the dialog has no " + w + ": " + dialog);
      for (const w of not) assert.ok(!dialog.includes(w), name + ": the dialog has " + w + ": " + dialog);
      assert.ok(page.pressable(page.$("confirm-ok")), name + ": cannot be approved: " + dialog);
    }
  },

  async "the stack is picked of the screen, the draft of its layer"() {
    const { page, sc } = await openOne();
    page.on("POST /api/screens/pick", { screen: sc });
    await page.click(stackBox(page));
    const draft = page.$("detail-body").querySelectorAll(".picks input")[1];
    assert.ok(draft, "no draft to pick");
    await page.click(draft);
    assert.deepEqual(page.sent("/api/screens/pick").map((q) => q.body.pick),
      [{ what: "stack", on: false }, { layer: sc.change, what: "draft", on: true }]);
  },

  async "a stack in the answer other than the page's is not approved"() {
    for (const other of [{ stack: false }, { advice: { choice: "add" } }, { with: [12, 13] }, { size: 4 }]) {
      const { page } = await openOne({}, other);
      await askOne(page);
      assert.ok(page.$("confirm").open);
      assert.ok(!page.pressable(page.$("confirm-ok")), "approved with " + JSON.stringify(other));
    }
  },

  async "why there is no stack is text"() {
    const evil = "<img src=x onerror=alert(1)>";
    const { page } = await openOne({ stack: false, can_stack: false, why: "a" + evil, trunk: "t" + evil, under: [{ number: 12, head: "u" + evil, mine: true }],
      advice: { choice: "add", why: "b" + evil } });
    for (const w of ["a", "b", "t", "u"]) assert.ok(page.$("detail-body").textContent.includes(w + evil), w);
    await askOne(page);
    for (const w of ["a", "b"]) assert.ok(page.$("confirm-list").textContent.includes(w + evil), w);
  },
};

// openOne is the page with the pull request published alone (input.one) open, its stack with
// set; the begin answers the same with other too.
async function openOne(set = {}, other = {}) {
  const sc = copy(input.one), data = list();
  Object.assign(sc.screen.choices.publish_stack, set);
  data.screens = [sc];
  data.groups = [];
  const page = await open({ data });
  const it = { ...copy(input.one_begin), publish_stack: { ...copy(sc.screen.choices.publish_stack), ...other } };
  page.on("POST /api/approve/begin", { ...copy(input.begin), items: [it] });
  await page.click(row(page, sc));
  return { page, sc };
}
const stackBox = (page) => {
  const cb = page.$("detail-body").querySelectorAll(".picks input")[0];
  assert.ok(cb, "no box of the stack");
  return cb;
};
async function askOne(page) {
  await page.click(page.$("detail-pick"));
  await page.click(page.$("approve"));
}

// beginOf is the server's begin of the screens scs.
const beginOf = (...scs) => ({ ...copy(input.begin), items: input.begin.items.filter((it) => scs.some((sc) => sc.id === it.id)) });

// free is that no approval runs: with a screen picked, all can be pressed again.
function free(page, after = "") {
  for (const e of [page.$("approve"), ...(page.groupOpened ? [button(page, "この組を承認")] : []), page.$("lane-select")]) {
    assert.ok(page.pressable(e), (e.id || "the group's approve") + " cannot be pressed again " + after);
  }
}

// approving is page with the approval of sc running, its screen open or closed; the finish
// is answered by page.answer.
async function approving(page, sc, detail) {
  page.answer = page.hold("POST /api/approve/finish");
  if (detail) await choose(page, sc);
  else await page.click(box(page, sc));
  await page.click(page.$("approve"));
  await page.click(page.$("confirm-ok"));
  assert.equal(page.sent("/api/approve/finish").length, 1);
  assert.equal(status(page), "承認しています…");
}

const print = (o) => process.stdout.write(JSON.stringify(o) + "\n");
let rejected = [];
process.on("unhandledRejection", (e) => rejected.push(String(e && e.stack || e)));

print({ cases: Object.keys(cases) });
for (const [name, run] of Object.entries(cases)) {
  pages = [];
  rejected = [];
  let error = "";
  try {
    await run();
    await settle();
    assert.deepEqual([...pages.flatMap((p) => p.broken), ...rejected], []);
  } catch (e) { error = String(e && e.stack || e); }
  print({ name, error, posts: pages.flatMap((p) => p.requests).filter((q) => q.method === "POST").map((q) => ({ path: q.path, body: q.body })) });
}
