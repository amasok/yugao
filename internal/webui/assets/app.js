// yugao web: the page draws only with textContent (no HTML from text), and approves only
// what the server's begin returned (openspec/changes/archive/2026-12-07-web-approval design-web.md).
"use strict";

(function () {
  const csrf = document.querySelector('meta[name="yugao-csrf"]').getAttribute("content");
  const kinds = { publish_pr: "PR を出す", respond_pr: "返信を送る", merge_pr: "merge", review_pr: "レビューを送る" };
  const $ = (id) => document.getElementById(id);
  let screens = [];
  const opened = new Set();
  const picked = new Map(); // change -> screen id
  let current = null;

  function el(tag, text, cls) {
    const e = document.createElement(tag);
    if (text !== undefined && text !== null) e.textContent = String(text);
    if (cls) e.className = cls;
    return e;
  }
  function clear(e) { while (e.firstChild) e.removeChild(e.firstChild); }
  function status(text, bad) { const s = $("status"); s.textContent = text || ""; s.className = bad ? "ng" : ""; }

  async function post(path, body) {
    const r = await fetch(path, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-Yugao-CSRF": csrf },
      body: JSON.stringify(body),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || ("失敗しました (" + r.status + ")"));
    return j;
  }

  function b64urlToBuf(s) {
    const b = atob(s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4));
    const u = new Uint8Array(b.length);
    for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i);
    return u.buffer;
  }
  function bufToB64url(buf) {
    const u = new Uint8Array(buf);
    let s = "";
    for (let i = 0; i < u.length; i++) s += String.fromCharCode(u[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function summary(sc) {
    const s = sc.screen;
    const parts = [];
    if (s.push) parts.push("push " + (s.push.commits || []).length + " コミット → " + (s.push.base || ""));
    for (const sd of s.sends || []) parts.push(sd.label);
    return parts.slice(0, 4).join("・");
  }

  function render(data) {
    screens = data.screens || [];
    $("repo").textContent = data.repo || "";
    $("read-at").textContent = data.read_at ? "読んだ時刻 " + new Date(data.read_at).toLocaleTimeString() : "";
    const ok = $("ok-list"), tui = $("tui-list");
    clear(ok); clear(tui);
    const live = new Set(screens.map((s) => s.id));
    for (const [c, id] of Array.from(picked)) if (!live.has(id)) picked.delete(c);
    let nOK = 0, nTUI = 0;
    for (const sc of screens) {
      const li = el("li");
      if (sc.web_approvable) {
        const cb = el("input");
        cb.type = "checkbox";
        cb.disabled = !opened.has(sc.id);
        cb.checked = picked.get(sc.change) === sc.id;
        cb.title = cb.disabled ? "中身を開いてから選べます" : "";
        cb.addEventListener("click", (ev) => { ev.stopPropagation(); pick(sc, cb.checked); });
        li.appendChild(cb);
        nOK++;
      } else {
        li.className = "off";
        li.appendChild(el("span", "⊘"));
        nTUI++;
      }
      li.appendChild(el("span", sc.head));
      li.appendChild(el("span", kinds[sc.screen.kind] || sc.screen.kind, "kind"));
      const why = sc.screen.opens ? (sc.why_not_web || []) : (sc.screen.why_not || []);
      li.appendChild(el("span", why.length ? why.join(" / ") : summary(sc), why.length ? "why" : ""));
      if (sc.approval_fp) li.appendChild(el("span", "fp " + sc.approval_fp, "fp"));
      if (sc.screen.opens) li.addEventListener("click", () => show(sc));
      (sc.web_approvable ? ok : tui).appendChild(li);
    }
    $("ok-title").textContent = "承認できるもの " + nOK + " 件";
    $("tui-title").textContent = "TUI で承認してください " + nTUI + " 件";
    const others = data.not_your_turn || [];
    $("other-title").textContent = "承認しないもの (あなたの番ではない) " + others.length + " 件";
    $("other").textContent = others.join("・") + (data.more ? " ほか " + data.more + " 件" : "");
    updateApprove();
  }

  function pick(sc, on) {
    if (on) picked.set(sc.change, sc.id);
    else if (picked.get(sc.change) === sc.id) picked.delete(sc.change);
    reloadOthers();
  }
  let lastData = null;
  function reloadOthers() { if (lastData) render(lastData); }

  function updateApprove() {
    const b = $("approve");
    b.disabled = picked.size === 0;
    b.textContent = "選んだ " + picked.size + " 件を Touch ID で承認";
  }

  function dl(parent, key, value, ext) {
    if (value === undefined || value === null || value === "") return;
    parent.appendChild(el("dt", key));
    const dd = el("dd");
    if (typeof value === "string" && value.indexOf("\n") >= 0) dd.appendChild(el("pre", value));
    else dd.textContent = String(value);
    if (ext) dd.appendChild(el("span", " [GitHub から来た文]", "ext"));
    parent.appendChild(dd);
  }

  function show(sc) {
    current = sc;
    opened.add(sc.id);
    const s = sc.screen;
    $("detail-title").textContent = sc.head + " · " + (kinds[s.kind] || s.kind) + (sc.approval_fp ? "  fp " + sc.approval_fp : "");
    const body = $("detail-body");
    clear(body);
    const d = el("dl");
    dl(d, "宛先", s.repo + (s.pr_number ? " #" + s.pr_number : ""));
    if (s.push) {
      const p = s.push;
      dl(d, "push", p.remote + " " + p.head + " (head " + (p.head_oid || "").slice(0, 7) + ") → " + (p.base || ""));
      dl(d, "push 先", p.push_url + (p.estimated ? " (追跡しているブランチからの見積もり)" : ""));
      if (p.unreviewed) dl(d, "見ていないコミット", p.unreviewed + " 件");
      for (const c of p.commits || []) dl(d, "コミット", (c.oid || "").slice(0, 7) + " " + c.subject + (c.unreviewed ? " [見ていない]" : ""));
      for (const r of p.push_runs || []) dl(d, "push のときに動くもの", r.kind + " " + (r.name || r.path || "") + (r.in_repo ? " [リポジトリの中]" : "") + (r.usual ? " (ふつうの設定)" : ""));
    }
    for (const sd of s.sends || []) {
      // Each operation is named on its own line, with who wrote it from the store's
      // columns (never from the text), whether it is sent, and what it resolves.
      dl(d, "送るもの", sd.label + (sd.label_external ? "  [GitHub から来た名前]" : ""));
      if (sd.author || sd.author_kind) dl(d, "書き手", (sd.author || "?") + (sd.author_kind ? " (" + sd.author_kind + ")" : ""));
      if (sd.selected !== undefined && sd.selected !== null) dl(d, "送るか", sd.selected ? "送る" : "送らない");
      if (sd.can_send === false) dl(d, "送れない", sd.why || "送れません");
      else if (sd.why) dl(d, "わけ", sd.why);
      if (sd.resolve !== undefined && sd.resolve !== null) dl(d, "スレッドの解決", sd.resolve ? "する" : "しない");
      if (sd.text) {
        dl(d, "題", sd.text.title, sd.external);
        dl(d, "本文 (文字のまま、" + sd.text.bytes + " バイト)", sd.text.body + "\n", sd.external);
        for (const h of sd.text.hidden || []) dl(d, "GitHub のページに出ない部分", h);
      }
      if (sd.draft !== undefined && sd.draft !== null) dl(d, "draft", sd.draft ? "する" : "しない");
      if (sd.task_link) dl(d, "タスク", sd.task_link);
      for (const r of sd.reviewers || []) if (r.selected) dl(d, "レビュアー", "@" + r.name + " (" + r.source + ")");
      if (sd.event) dl(d, "判定", sd.event);
      if (sd.send_mode) dl(d, "送り方", sd.send_mode);
      if (sd.method) dl(d, "merge の方法", sd.method);
      if (sd.path) dl(d, "場所", sd.path + ":" + (sd.line || ""));
    }
    const g = s.github;
    if (g) {
      dl(d, "head ← base", (g.head || "") + " → " + (g.base || ""));
      dl(d, "head の oid", g.head_oid);
      dl(d, "GitHub の head", g.github_oid);
      dl(d, "判定", g.review_decision);
      dl(d, "CI", g.checks_state);
      dl(d, "落ちたもの", (g.failed_checks || []).join(", "));
      dl(d, "mergeable", g.mergeable);
      dl(d, "merge の状態", g.merge_state);
      dl(d, "承認した人", (g.approvers || []).join(", "));
      if (g.unshown) dl(d, "見せていないもの", g.unshown + " 件");
      if (g.pending_review) dl(d, "pending review", g.pending_review.comments + " 件");
    }
    for (const w of s.warnings || []) dl(d, "注意", w);
    for (const c of s.changed || []) dl(d, "前の承認から変わったもの", c);
    dl(d, "選び", "merge の方法・判定・送る返信・draft・レビュアーは TUI の初めの選びのままです。変えるなら TUI で承認してください");
    body.appendChild(d);
    const pickBox = $("detail-pick");
    pickBox.disabled = !sc.web_approvable;
    pickBox.checked = picked.get(sc.change) === sc.id;
    $("detail").hidden = false;
    reloadOthers();
  }

  async function load(refresh) {
    status(refresh ? "作り直しています…" : "読んでいます…");
    try {
      const data = refresh ? await post("/api/screens/refresh", {}) : await (async () => {
        const r = await fetch("/api/screens", { credentials: "same-origin" });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(j.error || ("失敗しました (" + r.status + ")"));
        return j;
      })();
      lastData = data;
      render(data);
      status("");
    } catch (e) { status(e.message, true); }
  }

  let pending = null;
  async function begin() {
    status("中身を確かめています…");
    let r;
    try { r = await post("/api/approve/begin", { screen_ids: Array.from(picked.values()) }); } catch (e) { status(e.message, true); return; }
    status("");
    pending = r;
    $("confirm-title").textContent = (r.items || []).length + " 件を承認します";
    $("confirm-merge").hidden = !r.merge;
    const list = $("confirm-list"), ex = $("confirm-excluded");
    clear(list); clear(ex);
    for (const it of r.items || []) list.appendChild(el("li", it.head + "  " + (kinds[it.kind] || it.kind) + "  fp " + it.approval_fp));
    const byID = new Map(screens.map((s) => [s.id, s]));
    for (const x of r.excluded || []) {
      const sc = byID.get(x.id);
      ex.appendChild(el("li", "外しました: " + (sc ? sc.head : x.id) + "  " + x.message, "ng"));
    }
    $("confirm-ok").disabled = !r.session;
    $("confirm").showModal();
  }

  // giveUp tells the server the begin r was cancelled: its challenge is dropped, and the
  // next press is not refused as too soon.
  function giveUp(r) {
    if (r && r.session) post("/api/approve/cancel", { session: r.session }).catch(() => {});
  }

  async function finish() {
    const r = pending;
    $("confirm").close();
    if (!r || !r.session) return;
    let cred;
    try {
      cred = await navigator.credentials.get({ publicKey: {
        challenge: b64urlToBuf(r.challenge), rpId: r.rp_id, timeout: 60000, userVerification: "required",
        allowCredentials: (r.allow_credentials || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
      } });
    } catch (e) { giveUp(r); status("本人確認ができませんでした。もう一度押してください", true); return; }
    if (!cred) { giveUp(r); status("本人確認ができませんでした。もう一度押してください", true); return; }
    status("承認しています…");
    let res;
    try {
      res = await post("/api/approve/finish", {
        session: r.session, credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(cred.response.clientDataJSON),
        authenticator_data: bufToB64url(cred.response.authenticatorData),
        signature: bufToB64url(cred.response.signature),
      });
    } catch (e) { status(e.message, true); return; }
    while (res && !res.done) {
      await new Promise((ok) => setTimeout(ok, 1000));
      const g = await fetch("/api/results/" + encodeURIComponent(r.session), { credentials: "same-origin" }).catch(() => null);
      if (!g || !g.ok) { status("結果を読めません。TUI で確かめてください", true); return; }
      res = await g.json().catch(() => null);
    }
    showResults(res ? res.results : []);
    picked.clear();
    load(false);
  }

  function showResults(rs) {
    const ul = $("results");
    clear(ul);
    for (const x of rs || []) {
      const mark = x.approved ? "✓ " : "✗ ";
      ul.appendChild(el("li", mark + x.head + "  " + (kinds[x.kind] || x.kind) + "  " + x.message, x.approved ? "ok" : "ng"));
    }
    $("results-box").hidden = false;
    status("");
  }

  document.addEventListener("DOMContentLoaded", () => {
    if (navigator.webdriver) status("自動操作されているブラウザです。承認には自分のブラウザを使ってください", true);
    $("refresh").addEventListener("click", () => load(true));
    $("approve").addEventListener("click", begin);
    $("confirm-cancel").addEventListener("click", () => { giveUp(pending); pending = null; $("confirm").close(); });
    // Esc closes the dialog without the button.
    $("confirm").addEventListener("cancel", () => { giveUp(pending); pending = null; });
    $("confirm-ok").addEventListener("click", finish);
    $("detail-close").addEventListener("click", () => { $("detail").hidden = true; current = null; });
    $("detail-pick").addEventListener("change", (ev) => { if (current) pick(current, ev.target.checked); });
    load(false);
  });
})();
