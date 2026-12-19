// yugao web: the page draws only with textContent (no HTML from text), and approves only
// what the server's begin returned (openspec/changes/archive/2026-12-07-web-approval design-web.md).
// Outside a repository, every registered repository is a section, opened when pressed
// (openspec/changes/archive/2026-12-15-web-anywhere design.md 6 章); /c/<scope>/<change> opens its section and
// its screen.
"use strict";

(function () {
  const csrf = document.querySelector('meta[name="yugao-csrf"]').getAttribute("content");
  const kinds = { publish_pr: "PR を出す", respond_pr: "返信を送る", merge_pr: "merge", review_pr: "レビューを送る", edit_pr: "題と本文の書き換え", link_pr: "PR を取り込む" };
  const $ = (id) => document.getElementById(id);
  let screens = [];
  let groups = [];
  const stateWords = { waiting: "承認待ち", excluded: "外した", changed: "中身が変わった", blocked: "開けない", sending: "送っている",
    sent: "送った", held: "保留", failed: "失敗", gone: "もう無い" };
  const fullReason = new Set(); // the groups whose rationale is shown whole
  const opened = new Set();
  const picked = new Map(); // scope + change -> screen id
  const knownRev = new Map(); // screen id -> the rev of its picks this page has drawn
  let current = null;
  let cross = false;
  // The statuses a section gets only when it is opened: pressing it opens it again (the
  // server checks everything again).
  const retryable = new Set(["held", "limit", "no_meta", "unreadable"]);
  // The screen the page's path names (/c/<owner>%2F<name>/<change>): cut as the server's
  // readmodel.ParseWebPath cuts it, from the escaped path.
  const target = parseWebPath(location.pathname);
  let targetShown = false;
  // The lane the list is narrowed to (#221, openspec/changes/archive/2026-12-19-approval-lane design-ui.md
  // 3.1): null for all, "" for those with no lane (the page's own, with no path), else a
  // lane. Read from the path /l/<lane>; on a screen's /c/ path, from the list it was
  // opened from (history.state; none when the screen was opened directly: all). A lane is
  // checked as the server's review.ValidLane checks it and drawn by textContent only.
  const laneRE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  function validLane(s) { return typeof s === "string" && laneRE.test(s); }
  function parseLanePath(p) { const m = /^\/l\/(.*)$/.exec(p || ""); return m && validLane(m[1]) ? m[1] : null; }
  function stateLane(st) {
    if (!st || typeof st !== "object") return null;
    return st.lane === "" || validLane(st.lane) ? st.lane : null;
  }
  function lanePathOf(l) { return l ? "/l/" + l : "/"; }
  let lane = target ? stateLane(history.state) : parseLanePath(location.pathname);
  function laneOK(l) { return lane === null || (l || "") === lane; }

  function parseWebPath(p) {
    const m = /^\/c\/([A-Za-z0-9][A-Za-z0-9-]{0,38})%2F([A-Za-z0-9._-]{1,100})\/(chg_[0-9A-HJKMNP-TV-Z]{26})$/.exec(p || "");
    if (!m) return null;
    const name = m[2];
    if (name === "." || name === ".." || name.toLowerCase().endsWith(".git")) return null;
    return { scope: m[1] + "/" + name, change: m[3] };
  }
  function pickKey(sc) { return (sc.scope || "").toLowerCase() + "\u0000" + sc.change; }
  function same(a, b) { return (a || "").toLowerCase() === (b || "").toLowerCase(); }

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
    if (!r.ok) {
      const err = new Error(j.error || ("失敗しました (" + r.status + ")"));
      err.status = r.status;
      throw err;
    }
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
    if (s.link) parts.push("PR #" + (s.pr_number || "?") + " (" + s.link.head + " → " + s.link.base + ") と結ぶ");
    if (s.push) parts.push("push " + (s.push.commits || []).length + " コミット → " + (s.push.base || ""));
    for (const sd of s.sends || []) parts.push(sd.label);
    return parts.slice(0, 4).join("・");
  }

  // renderSections draws the sections (the cross-repo web only): open ones ▼, closed ones ▶
  // (pressing opens them), those that cannot be opened ⊘ with why; those with no approval
  // waiting are counted on one line.
  function renderSections(data) {
    const box = $("sections-box"), ul = $("sections");
    clear(ul);
    box.hidden = !cross;
    if (!cross) return;
    const secs = data.sections || [];
    $("repo").textContent = "登録した " + (secs.length + (data.unscoped || 0)) + " のリポジトリ";
    let none = 0;
    for (const sec of secs) {
      if (sec.status === "ok" && !sec.open && !sec.approvals) { none++; continue; }
      const li = el("li");
      if (sec.status !== "ok" && retryable.has(sec.status)) {
        // Found when it was opened (another yugao web held it, the 20 were full...): it
        // may open now, so it can be pressed again.
        li.appendChild(el("span", "⊘ " + sec.scope));
        li.appendChild(el("span", "承認待ち " + sec.approvals));
        li.appendChild(el("span", (sec.reason || "開けません") + "  (押すともう一度開きます)", "why"));
        li.addEventListener("click", () => openSection(sec.scope));
      } else if (sec.status !== "ok") {
        li.className = "off";
        li.appendChild(el("span", "⊘ " + sec.scope));
        li.appendChild(el("span", "承認待ち " + sec.approvals));
        li.appendChild(el("span", sec.reason || "開けません", "why"));
      } else if (sec.open && lane !== null && !shownIn(sec.scope)) {
        // Narrowed to nothing in this section: folded to one line (design-ui.md 3.1).
        li.className = "off";
        li.appendChild(el("span", "(" + sec.scope + " は、この絞りでは 0 件です)"));
      } else if (sec.open) {
        li.appendChild(el("span", "▼ " + sec.scope));
        li.appendChild(el("span", "承認待ち " + sec.approvals));
      } else {
        li.appendChild(el("span", "▶ " + sec.scope));
        li.appendChild(el("span", "承認待ち " + sec.approvals + "  (押すと開きます)"));
        li.addEventListener("click", () => openSection(sec.scope));
      }
      ul.appendChild(li);
    }
    const tail = [];
    if (none) tail.push("承認待ちのないリポジトリ " + none);
    if (data.unscoped) tail.push("GitHub の名前のない登録 " + data.unscoped);
    if (data.note) tail.push(data.note);
    $("sections-more").textContent = tail.join("・");
  }

  // shownIn reports whether the narrowing leaves a screen or a group of the section scope.
  function shownIn(scope) {
    return screens.some((s) => same(s.scope, scope) && laneOK(s.lane)) || groups.some((g) => same(g.scope, scope) && laneOK(g.lane));
  }

  // renderLane draws the choice of the lane (when a screen or a group has one, or the list
  // is narrowed) with each lane's count, and, when narrowed, the band: the lane, how many
  // are shown and how many are not, and the way back to all (design-ui.md 3.1).
  function renderLane() {
    const counts = new Map();
    let none = 0;
    for (const s of screens) {
      if (s.lane) counts.set(s.lane, (counts.get(s.lane) || 0) + 1);
      else none++;
    }
    for (const g of groups) if (g.lane && !counts.has(g.lane)) counts.set(g.lane, 0);
    if (lane && !counts.has(lane)) counts.set(lane, 0);
    const box = $("lane-box");
    box.hidden = counts.size === 0 && lane === null;
    if (box.hidden) return;
    const shown = screens.filter((s) => laneOK(s.lane)).length;
    const band = $("lane-band");
    band.hidden = lane === null;
    band.textContent = lane === null ? "" : (lane === "" ? "レーンのない件で絞っています" : "レーン " + lane + " で絞っています") +
      " (" + shown + " 件) ・ ほかに " + (screens.length - shown) + " 件";
    const sel = $("lane-select");
    clear(sel);
    const opt = (text, value, on) => { const o = el("option", text); o.value = value; o.selected = on; sel.appendChild(o); };
    opt("(全部) " + screens.length + " 件", "*", lane === null);
    for (const l of Array.from(counts.keys()).sort()) opt(l + "  " + counts.get(l) + " 件", "l:" + l, lane === l);
    opt("(レーンなし) " + none + " 件", "-", lane === "");
    $("lane-all").hidden = lane === null;
  }

  // setLane narrows the list to l (null: all, "": no lane), the path pushed when push. What
  // was picked is let go and a challenge in progress dropped: what is approved is chosen
  // from what is shown (design-ui.md 3.1). While an approval runs the lane is not changed
  // (its controls are not pressable): the approval in progress is not let go of.
  function setLane(l, push) {
    if (approving) return;
    if (l !== null && l !== "" && !validLane(l)) return;
    if (l === lane) return;
    if (push) history.pushState({ lane: l }, "", lanePathOf(l));
    lane = l;
    picked.clear();
    // A screen open of another lane is closed: what is shown is what may be chosen.
    if (current && !laneOK(current.lane)) { $("detail").hidden = true; current = null; }
    if (pending && !approving) giveUp(pending);
    if (!approving) pending = null;
    if ($("confirm").open) $("confirm").close();
    reloadOthers();
  }

  // screenPath is sc's own path (/c/<owner>%2F<name>/<change>), null when it has none.
  function screenPath(sc) {
    const i = (sc.scope || "").indexOf("/");
    if (i < 0) return null;
    const p = "/c/" + sc.scope.slice(0, i) + "%2F" + sc.scope.slice(i + 1) + "/" + sc.change;
    return parseWebPath(p) ? p : null;
  }

  // closeDetail closes the screen, back to the list it was opened from (its lane): a new
  // entry of the history when the user closed it, else (the screen gone while the list
  // was read again, maybe from a back or forward) in place of the screen's.
  function closeDetail(byUser) {
    $("detail").hidden = true;
    current = null;
    if (!parseWebPath(location.pathname)) return;
    if (byUser) history.pushState({ lane: lane }, "", lanePathOf(lane));
    else history.replaceState({ lane: lane }, "", lanePathOf(lane));
  }

  async function openSection(scope) {
    status(scope + " を開いています…");
    try {
      const data = await post("/api/repos/open", { scope: scope });
      lastData = data;
      render(data);
      status("");
    } catch (e) { status(e.message, true); }
  }

  function render(data) {
    screens = data.screens || [];
    groups = data.groups || [];
    cross = !!data.cross;
    $("repo").textContent = data.repo || "";
    renderSections(data);
    $("read-at").textContent = data.read_at ? "読んだ時刻 " + new Date(data.read_at).toLocaleTimeString() : "";
    const ok = $("ok-list"), tui = $("tui-list");
    clear(ok); clear(tui);
    const live = new Set(screens.map((s) => s.id));
    // A screen whose picks changed elsewhere (another tab or process; not this page's own
    // pick) is to be opened and chosen again: what it sends now is not what the user saw.
    for (const sc of screens) {
      if (knownRev.has(sc.id) && knownRev.get(sc.id) !== sc.rev) {
        opened.delete(sc.id);
        if (current && current.id === sc.id) closeDetail(false);
        for (const [c, id] of Array.from(picked)) if (id === sc.id) picked.delete(c);
      }
      knownRev.set(sc.id, sc.rev);
    }
    for (const id of Array.from(knownRev.keys())) if (!live.has(id)) knownRev.delete(id);
    for (const [c, id] of Array.from(picked)) if (!live.has(id)) picked.delete(c);
    // A screen put in a group since it was picked is approved with its group only.
    const inGroup = new Set(screens.filter((s) => s.group_id).map((s) => s.id));
    for (const [c, id] of Array.from(picked)) if (inGroup.has(id)) picked.delete(c);
    // Only what is shown is approved: a screen whose lane is now another is let go.
    const shownIDs = new Set(screens.filter((s) => laneOK(s.lane)).map((s) => s.id));
    for (const [c, id] of Array.from(picked)) if (!shownIDs.has(id)) picked.delete(c);
    renderLane();
    renderGroups(data);
    let nOK = 0, nTUI = 0;
    for (const sc of screens) {
      // A screen that waits in an agent's group is approved with its group only: it is
      // drawn in the group, not among the screens to choose (#213 design-ui.md 2.1).
      if (sc.group_id || !laneOK(sc.lane)) continue;
      const li = el("li");
      if (target && same(sc.scope, target.scope) && sc.change === target.change) li.classList.add("target");
      if (sc.web_approvable) {
        const cb = el("input");
        cb.type = "checkbox";
        cb.disabled = !opened.has(sc.id);
        cb.checked = picked.get(pickKey(sc)) === sc.id;
        cb.title = cb.disabled ? "中身を開いてから選べます" : "";
        cb.addEventListener("click", (ev) => { ev.stopPropagation(); pick(sc, cb.checked); });
        li.appendChild(cb);
        nOK++;
      } else {
        li.classList.add("off");
        li.appendChild(el("span", "⊘"));
        nTUI++;
      }
      if (sc.scope) li.appendChild(el("span", sc.scope, "scope"));
      if (sc.lane) li.appendChild(el("span", sc.lane, "lane"));
      li.appendChild(el("span", sc.head));
      li.appendChild(el("span", kinds[sc.screen.kind] || sc.screen.kind, "kind"));
      const why = sc.screen.opens ? (sc.why_not_web || []) : (sc.screen.why_not || []);
      li.appendChild(el("span", why.length ? why.join(" / ") : summary(sc), why.length ? "why" : ""));
      if (sc.approval_fp) li.appendChild(el("span", "fp " + sc.approval_fp, "fp"));
      if (sc.screen.opens) li.addEventListener("click", () => show(sc, true));
      (sc.web_approvable ? ok : tui).appendChild(li);
    }
    $("ok-title").textContent = "承認できるもの " + nOK + " 件";
    $("tui-title").textContent = "TUI で承認してください " + nTUI + " 件";
    const others = data.not_your_turn || [];
    $("other-title").textContent = "承認しないもの (あなたの番ではない) " + others.length + " 件";
    $("other").textContent = others.join("・") + (data.more ? " ほか " + data.more + " 件" : "");
    updateApprove();
  }

  // The agents' groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups design-ui.md 2
  // 章): drawn first, each with its rationale (the agent's text, not checked: textContent
  // only, in a frame naming its writer), its items, and the buttons to exclude, restore,
  // approve the group and discard it.
  function groupKey(g) { return (g.scope || "").toLowerCase() + "\u0000" + g.id; }
  function screenOf(id) { return id ? screens.find((x) => x.id === id) : undefined; }

  function rationaleBox(g, whole) {
    const box = el("div", undefined, "rationale");
    box.appendChild(el("div", "承認してほしい理由 (" + g.created_by + " が書いた文。確かめていません)", "rationale-head"));
    const lines = String(g.rationale || "").split("\n");
    const shown = whole ? lines : lines.slice(0, 1);
    box.appendChild(el("pre", shown.map((l) => "│ " + l).join("\n")));
    return box;
  }

  function itemLabel(g, it) {
    const sc = screenOf(it.screen_id);
    return "[" + it.n + "] " + (it.head || (sc ? sc.head : it.change)) + "  " + (kinds[it.kind] || it.kind) +
      (it.group ? "  " + it.group : "");
  }

  function renderGroups(data) {
    groups = data.groups || [];
    const box = $("groups-box"), root = $("groups");
    clear(root);
    // A group is shown by its own lane (design-ui.md 3.1).
    const shownGroups = groups.filter((g) => laneOK(g.lane));
    box.hidden = shownGroups.length === 0;
    $("groups-title").textContent = "エージェントの組 " + shownGroups.length;
    for (const g of shownGroups) {
      const d = el("div", undefined, "group");
      d.appendChild(el("h3", "◆ 組 " + g.id + "  " + (g.scope ? g.scope + "  " : "") + (g.lane ? g.lane + "  " : "") + g.created_by + "  " +
        (g.created_at ? new Date(g.created_at).toLocaleString() : "") + "  " + (g.items || []).length + " 件"));
      if (g.rationale) {
        const whole = fullReason.has(groupKey(g));
        d.appendChild(rationaleBox(g, whole));
        if (String(g.rationale).indexOf("\n") >= 0) {
          const more = el("button", whole ? "1 行目だけにする" : "全文を見る");
          more.type = "button";
          more.addEventListener("click", () => {
            if (fullReason.has(groupKey(g))) fullReason.delete(groupKey(g)); else fullReason.add(groupKey(g));
            reloadOthers();
          });
          d.appendChild(more);
        }
      }
      const ul = el("ul", undefined, "screens");
      for (const it of g.items || []) {
        const li = el("li");
        li.appendChild(el("span", itemLabel(g, it)));
        li.appendChild(el("span", stateWords[it.state] || it.state, it.state === "waiting" ? "" : "why"));
        if (it.state === "waiting" || it.state === "changed" || it.state === "blocked") {
          li.appendChild(button("外す", () => exclude(g, it, true)));
        } else if (it.state === "excluded") {
          li.appendChild(button("戻す", () => exclude(g, it, false)));
        }
        const sc = screenOf(it.screen_id);
        if (sc && sc.screen.opens) li.appendChild(button("開く", () => show(sc, true)));
        ul.appendChild(li);
      }
      d.appendChild(ul);
      for (const n of g.notes || []) d.appendChild(el("p", n, "group-note"));
      const k = (g.approvable || []).length;
      const ok = button("この組を承認 (" + k + " 件)", () => begin(g));
      ok.disabled = approving || k === 0 || !g.web_approvable;
      const actions = el("div", undefined, "actions");
      if (g.why_not_web) actions.appendChild(el("span", g.why_not_web + "  ", "why"));
      actions.appendChild(ok);
      actions.appendChild(document.createTextNode(" "));
      actions.appendChild(button("組を捨てる", () => discard(g)));
      d.appendChild(actions);
      root.appendChild(d);
    }
  }

  function button(text, onClick) {
    const b = el("button", text);
    b.type = "button";
    b.addEventListener("click", (ev) => { ev.stopPropagation(); onClick(); });
    return b;
  }

  // exclude excludes (on) or restores an item and those of its label, after asking when
  // others go with it (design-ui.md 2.1). No passkey: it only narrows what is approved.
  async function exclude(g, it, on) {
    if (approving) return;
    const with_ = (g.items || []).filter((x) => x.n !== it.n && it.group && x.group === it.group &&
      (on ? x.state === "waiting" || x.state === "changed" || x.state === "blocked" : x.state === "excluded"));
    if (with_.length) {
      const names = with_.map((x) => "[" + x.n + "]").join(" ");
      if (!window.confirm(it.group + " の " + names + " も" + (on ? "外れます。外しますか" : "戻ります。戻しますか"))) return;
    }
    status(on ? "外しています…" : "戻しています…");
    try {
      const data = await post("/api/groups/exclude", { scope: g.scope || "", group: g.id, n: it.n, on: on, rev: g.rev });
      lastData = data;
      render(data);
      status("");
    } catch (e) {
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  // discard discards the group after listing what goes and what stays (design-ui.md 2.1).
  async function discard(g) {
    if (approving) return;
    const proposals = { edit_pr: "書き換えの案", link_pr: "取り込みの案", review_pr: "レビューの種類と送り方の案" };
    const gone = [], back = [];
    for (const it of g.items || []) {
      if (it.state === "waiting" && proposals[it.kind]) gone.push(itemLabel(g, it) + " の" + proposals[it.kind]);
      else if (it.state === "waiting" || it.state === "changed" || it.state === "excluded" || it.state === "blocked") back.push(itemLabel(g, it));
    }
    const text = "組 " + g.id + " を捨てます。\n" +
      (gone.length ? "\n捨てる案 (下書きは残します):\n" + gone.join("\n") + "\n" : "") +
      (back.length ? "\n単独の承認待ちに戻る件:\n" + back.join("\n") + "\n" : "") + "\n捨てますか";
    if (!window.confirm(text)) return;
    status("捨てています…");
    try {
      const data = await post("/api/groups/discard", { scope: g.scope || "", group: g.id, rev: g.rev });
      lastData = data;
      render(data);
      status("");
    } catch (e) {
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  // groupOfScreen is the group and item a screen waits in or changed in (waiting, changed),
  // the newest group first: an excluded item's screen shows no group (design-ui.md 1.4・2.2).
  function groupOfScreen(sc) {
    for (const g of groups) {
      for (const it of g.items || []) {
        if (it.screen_id === sc.id && (it.state === "waiting" || it.state === "changed")) return { g: g, it: it };
      }
    }
    return null;
  }

  // groupBand draws, on a screen of a group's item that waits or changed, the group and its
  // rationale whole (design-ui.md 2.2); on one that waits, the way to approve it is the
  // group's.
  function groupBand(sc) {
    const band = $("detail-group");
    clear(band);
    const found = groupOfScreen(sc);
    band.hidden = !found;
    if (!found) return;
    const g = found.g, it = found.it;
    band.appendChild(el("div", "◆ エージェントの組 " + g.id + " の件 [" + it.n + "]" + (it.group ? " " + it.group : "") + "  " +
      (stateWords[it.state] || it.state)));
    if (g.rationale) band.appendChild(rationaleBox(g, true));
    if (sc.group_id) {
      band.appendChild(button("組から承認する (一覧へ)", () => { closeDetail(true); $("groups-box").scrollIntoView(); }));
    }
  }

  function pick(sc, on) {
    if (on) picked.set(pickKey(sc), sc.id);
    else if (picked.get(pickKey(sc)) === sc.id) picked.delete(pickKey(sc));
    reloadOthers();
  }
  let lastData = null;
  function reloadOthers() { if (lastData) render(lastData); }

  function updateApprove() {
    const b = $("approve");
    b.disabled = picked.size === 0;
    const repos = new Set(Array.from(picked.keys()).map((k) => k.split("\u0000")[0]));
    b.textContent = "選んだ " + picked.size + " 件" + (cross && repos.size > 1 ? " (" + repos.size + " つのリポジトリ)" : "") + "を Touch ID で承認";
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

  // showEdit draws a rewrite of the pull request's title and body (edit_pr,
  // openspec/changes/archive/2026-12-15-pr-edit design-ui.md 2 章): the title before and after, the body's
  // lines from before to after (g.body_diff, each line by textContent), and the after's
  // body whole. What came from GitHub (the before, a field not changed) is marked.
  function showEdit(d, e, g) {
    const before = e.before || {}, after = e.after || {};
    dl(d, "直すとき", "案を直す・捨てるのは TUI の E で行います");
    if (e.set_title) {
      dl(d, "題 (前)", before.title, before.title_external);
      dl(d, "題 (後)", after.title, after.title_external);
    } else {
      dl(d, "題 (変えない)", before.title, before.title_external);
    }
    if (!e.set_body) {
      dl(d, "本文", "変えない");
      return;
    }
    d.appendChild(el("dt", "本文の差分 (前 → 後)"));
    const dd = el("dd");
    const pre = el("pre", undefined, "diff");
    for (const l of (g && g.body_diff) || []) {
      const mark = l.op === "+" ? "+ " : l.op === "-" ? "- " : "  ";
      const cls = l.op === "+" ? "add" : l.op === "-" ? "del" : "keep";
      pre.appendChild(el("span", mark + l.text, cls));
    }
    dd.appendChild(pre);
    d.appendChild(dd);
    dl(d, "書き換えた後の本文 (全文、文字のまま、" + after.bytes + " バイト)", after.body + "\n", after.body_external);
    if (e.inherited_markers) dl(d, "引き継ぐ yugao の印", e.inherited_markers + " つ");
    if (e.stale) dl(d, "注意", "案を作った後に GitHub で変わりました");
  }

  // showLink draws link_pr (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2 章): the pull
  // request as GitHub has it now, each value by textContent; the title and the author came
  // from GitHub.
  function showLink(d, l) {
    dl(d, "PR の題", l.title, true);
    dl(d, "ブランチ", l.head + " → " + l.base);
    dl(d, "head", (l.head_oid || "").slice(0, 7) + " (GitHub の今)");
    if (l.pushed) dl(d, "注意", "案の後に push されています (案 " + (l.proposed_oid || "").slice(0, 7) + ")");
    dl(d, "作った人", l.author + (l.author && l.author === l.viewer ? " (あなた)" : ""), true);
    dl(d, "案", l.proposed_by + "・" + (l.proposed_at ? new Date(l.proposed_at).toLocaleString() : ""));
    dl(d, "PR の node id", l.pr_node_id);
    dl(d, "送るもの", "GitHub には何も送りません。この変更と PR を結び (署名)、承認の後にすぐ取り込みます");
    dl(d, "直すとき", "案を捨てるのは TUI の B の画面の d で行います");
  }

  // The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 6
  // 章): the parts are made with the DOM, their words by textContent only. A change is sent
  // to the server (POST /api/screens/pick) and the screen it returns is drawn; nothing is
  // kept on the page but that screen.
  const eventWords = { COMMENT: "コメント (Comment)", REQUEST_CHANGES: "変更を求める (Request changes)", APPROVE: "承認 (Approve)" };
  const modeWords = { submit: "すぐ送る", pending: "下書きに積む" };
  let approving = false;

  function firstOf(s, key) {
    for (const sd of s.sends || []) if (sd[key] !== undefined && sd[key] !== null && sd[key] !== "") return sd[key];
    return undefined;
  }
  function eventOf(s) { return firstOf(s, "event"); }

  // expectOf is what the page shows a screen sends, as the server's begin item has it
  // (beginItem.withSends): the dialog is drawn from the server's, and a screen whose values
  // differ from these is not approved from it.
  function expectOf(sc) {
    const s = sc.screen;
    let sends = 0;
    const reviewers = [];
    for (const sd of s.sends || []) {
      if (sd.selected === undefined || sd.selected === null || sd.selected) sends++;
      for (const r of sd.reviewers || []) if (r.selected) reviewers.push(r.name);
    }
    const draft = firstOf(s, "draft");
    const task = s.choices && s.choices.task !== undefined && s.choices.task !== null ? s.choices.task : null;
    return { send_mode: firstOf(s, "send_mode") || "", method: firstOf(s, "method") || "", draft: draft === undefined ? null : draft,
      task: task, sends: sends, reviewers: reviewers, event: eventOf(s) || "" };
  }
  function sameAsPage(it, sc) {
    if (!sc || sc.rev !== it.rev) return false;
    const e = expectOf(sc);
    const v = (x) => (x === undefined ? null : x);
    if (it.event && it.event !== e.event) return false;
    return (it.send_mode || "") === e.send_mode && (it.method || "") === e.method && v(it.draft) === e.draft &&
      v(it.task) === e.task && it.sends === e.sends && JSON.stringify(it.reviewers || []) === JSON.stringify(e.reviewers);
  }

  function replaceScreen(nsc) {
    knownRev.set(nsc.id, nsc.rev); // this page's own pick
    screens = screens.map((x) => (x.id === nsc.id ? nsc : x));
    if (lastData) lastData.screens = (lastData.screens || []).map((x) => (x.id === nsc.id ? nsc : x));
  }

  async function choose(sc, p) {
    if (approving) return;
    // One pick at a time: the parts wait for the screen the server returns.
    for (const x of $("detail").querySelectorAll(".picks input, .picks select")) x.disabled = true;
    status("選びを当てています…");
    try {
      const r = await post("/api/screens/pick", { screen_id: sc.id, rev: sc.rev, pick: p });
      replaceScreen(r.screen);
      status("");
      if (current && current.id === sc.id) show(r.screen);
      else reloadOthers();
    } catch (e) {
      // Put back as the server has it: the screen drawn again, and the list read again
      // when the picks changed elsewhere.
      if (current && current.id === sc.id) show(sc);
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  function row(parent, title) {
    const p = el("div", undefined, "pick-row");
    p.appendChild(el("span", title, "pick-title"));
    parent.appendChild(p);
    return p;
  }
  function checkbox(parent, text, checked, disabled, onChange) {
    const lb = el("label");
    const cb = el("input");
    cb.type = "checkbox";
    cb.checked = !!checked;
    cb.disabled = approving || !!disabled;
    cb.addEventListener("change", () => onChange(cb.checked));
    lb.appendChild(cb);
    lb.appendChild(el("span", " " + text));
    parent.appendChild(lb);
    return cb;
  }

  function picksBox(sc) {
    const s = sc.screen, c = s.choices;
    const box = el("div", undefined, "picks");
    box.appendChild(el("h3", "選び (この画面の中だけ。保存しません)"));
    const userPicked = new Set(sc.picked || []);
    const agentMark = (what, v, p) => (p && v === p && !userPicked.has(what) ? "  [agent の案]" : "");
    if ((c.send_modes || []).length) {
      const r = row(box, "送り方");
      const now = firstOf(s, "send_mode");
      const name = "mode-" + sc.id;
      for (const m of c.send_modes) {
        const lb = el("label");
        const rb = el("input");
        rb.type = "radio";
        rb.name = name;
        rb.checked = m === now;
        rb.disabled = approving;
        rb.addEventListener("change", () => { if (rb.checked) choose(sc, { what: "send_mode", value: m }); });
        lb.appendChild(rb);
        lb.appendChild(el("span", " " + (modeWords[m] || m)));
        r.appendChild(lb);
      }
      r.appendChild(el("span", agentMark("send_mode", now, firstOf(s, "proposed_send_mode")), "ext"));
    }
    if ((c.events || []).length) {
      const r = row(box, "種類");
      const now = eventOf(s);
      const sel = el("select");
      sel.disabled = approving;
      for (const ev of c.events) {
        const o = el("option", eventWords[ev] || ev);
        o.value = ev;
        o.selected = ev === now;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => choose(sc, { what: "event", value: sel.value }));
      r.appendChild(sel);
      r.appendChild(el("span", agentMark("event", now, firstOf(s, "proposed_event")), "ext"));
      if (now === "APPROVE") box.appendChild(el("p", "承認 (Approve) として送ります。送ったら取り消せません", "warn-note"));
    }
    if ((c.methods || []).length) {
      const r = row(box, "merge の方法");
      const sel = el("select");
      sel.disabled = approving;
      const now = firstOf(s, "method");
      for (const m of c.methods) {
        const o = el("option", m);
        o.value = m;
        o.selected = m === now;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => choose(sc, { what: "method", value: sel.value }));
      r.appendChild(sel);
    }
    if (c.draft !== undefined && c.draft !== null) {
      checkbox(row(box, "draft"), "draft で出す", firstOf(s, "draft"), false, (on) => choose(sc, { what: "draft", on: on }));
    }
    if (c.task !== undefined && c.task !== null) {
      checkbox(row(box, "タスク"), "Asana のリンクを本文の末尾に付ける", c.task, false, (on) => choose(sc, { what: "task", on: on }));
    }
    if ((c.items || []).length) {
      const r = row(box, "送るもの");
      const list = el("div", undefined, "pick-items");
      for (const it of c.items) {
        const sd = (s.sends || [])[it.send] || {};
        const line = el("div");
        const on = sd.selected === undefined || sd.selected === null || !!sd.selected;
        checkbox(line, sd.label || it.key, on, !on && !it.can_pick, (v) => choose(sc, { what: "item", key: it.key, on: v }));
        if (!it.can_pick && !on) line.appendChild(el("span", "  " + (sd.why || "送れません"), "why"));
        if (it.key.indexOf("reply:") === 0) {
          checkbox(line, "解決も", !!sd.resolve, !sd.resolve && !it.can_resolve, (v) => choose(sc, { what: "resolve", key: it.key, on: v }));
        }
        list.appendChild(line);
      }
      r.appendChild(list);
    }
    if ((c.reviewers || []).length) {
      const r = row(box, "レビュアー");
      const list = el("div", undefined, "pick-items");
      for (const rv of c.reviewers) {
        const line = el("div");
        checkbox(line, rv.name + " (" + rv.source + ")", rv.selected, !rv.selected && !rv.can_pick,
          (v) => choose(sc, { what: "reviewer", key: rv.key, on: v }));
        if (rv.why) line.appendChild(el("span", "  " + rv.why, "why"));
        list.appendChild(line);
      }
      list.appendChild(el("div", "名前で足すのは TUI の + で行います", "ext"));
      r.appendChild(list);
    }
    box.appendChild(el("p", "本文を直すのは TUI で行います。選びを変えても GitHub は読み直しません (承認の直前に読み直します)", "ext"));
    return box;
  }

  // show draws sc's screen; pressed (byUser) from the list, the path becomes the screen's
  // own, the list it came from kept in history.state (design-ui.md 3.1). Drawn again (a
  // pick, the list read again, an approval) it leaves the path as it is.
  function show(sc, byUser) {
    current = sc;
    opened.add(sc.id);
    const own = screenPath(sc);
    if (byUser && own && location.pathname !== own) history.pushState({ lane: lane }, "", own);
    const s = sc.screen;
    // APPROVE picked: the screen's frame in the warning's colour (as the TUI's note).
    $("detail").classList.toggle("warn", eventOf(s) === "APPROVE");
    $("detail-title").textContent = (sc.scope ? sc.scope + "  " : "") + sc.head + " · " + (kinds[s.kind] || s.kind) +
      (sc.lane ? "  レーン " + sc.lane : "") + (sc.approval_fp ? "  fp " + sc.approval_fp : "");
    groupBand(sc);
    const body = $("detail-body");
    clear(body);
    const d = el("dl");
    dl(d, "宛先", s.repo + (s.pr_number ? " #" + s.pr_number : ""));
    if (s.link) {
      showLink(d, s.link);
      for (const w of s.warnings || []) dl(d, "注意", w);
      body.appendChild(d);
      const box = $("detail-pick");
      box.disabled = !sc.web_approvable || !!sc.group_id || !laneOK(sc.lane);
      box.checked = picked.get(pickKey(sc)) === sc.id;
      $("detail").hidden = false;
      reloadOthers();
      return;
    }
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
      // An agent's proposal (#168): marked where the first choice is it; an APPROVE one is
      // never the first choice. The writer is the store's column, the reason the agent's
      // text (data, by textContent only).
      // A value the user picked (sc.picked) is theirs: not marked even when the same.
      const userPicked = new Set(sc.picked || []);
      const mark = (v, p, what) => v + (p && v === p && !userPicked.has(what) ? "  [agent の案]" : "");
      if (sd.event) dl(d, "判定", mark(sd.event, sd.proposed_event, "event"));
      if (sd.send_mode) dl(d, "送り方", mark(sd.send_mode, sd.proposed_send_mode, "send_mode"));
      if (sd.proposed_event === "APPROVE" && sd.event !== "APPROVE") {
        dl(d, "agent の案", "agent (" + (sd.proposed_by || "?") + ") は承認を勧めています。承認するなら、上の種類で自分で選んでください");
      }
      if (sd.proposed_reason) dl(d, "agent の案の理由 (" + (sd.proposed_by || "?") + ")", sd.proposed_reason + "\n");
      if (sd.method) dl(d, "merge の方法", sd.method);
      if (sd.path) dl(d, "場所", sd.path + ":" + (sd.line || ""));
      if (sd.edit) showEdit(d, sd.edit, s.github);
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
      dl(d, "PR の node id", g.pr_node_id);
      if (g.read_at) dl(d, "GitHub を読んだ時刻", new Date(g.read_at).toLocaleString());
    }
    for (const w of s.warnings || []) dl(d, "注意", w);
    for (const c of s.changed || []) dl(d, "前の承認から変わったもの", c);
    if (s.choices) body.appendChild(picksBox(sc));
    body.appendChild(d);
    const pickBox = $("detail-pick");
    pickBox.disabled = !sc.web_approvable || !!sc.group_id || !laneOK(sc.lane);
    pickBox.checked = picked.get(pickKey(sc)) === sc.id;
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
      // The screen open is drawn as the server has it now (its picks, or gone).
      if (current) {
        const n = screens.find((x) => x.id === current.id);
        if (n) show(n);
        else closeDetail(false);
      }
      status("");
      await toTarget(data);
    } catch (e) { status(e.message, true); }
  }

  // toTarget opens, once, the section and the screen the page's path names.
  async function toTarget(data) {
    if (!target || targetShown) return;
    targetShown = true;
    if (data.cross) {
      const sec = (data.sections || []).find((x) => same(x.scope, target.scope));
      if (!sec) { status(target.scope + " は登録にありません", true); return; }
      if (sec.status !== "ok" && !retryable.has(sec.status)) { status(sec.scope + ": " + (sec.reason || "開けません"), true); return; }
      if (!sec.open) {
        await openSection(sec.scope);
        data = lastData;
      }
    }
    const sc = screens.find((x) => (!data.cross || same(x.scope, target.scope)) && x.change === target.change);
    if (sc && sc.screen.opens) showOwn(sc);
    else if (!sc) status("その画面は一覧にありません (承認したか、閉じた変更です)", true);
  }

  // showOwn draws the screen of the page's own /c/ path. The list it came from may now be
  // of another lane than the screen (its lane changed since): then the list is all.
  function showOwn(sc) {
    if (!laneOK(sc.lane)) {
      lane = null;
      history.replaceState({ lane: null }, "", location.pathname);
      reloadOthers();
    }
    show(sc, false);
  }

  let pending = null;
  // begin begins the approval of the screens picked, or of group g's items (its
  // approval's, all or none: design-approve.md 2.3).
  async function begin(g) {
    if (g instanceof Event) g = null;
    status("中身を確かめています…");
    let r;
    // Each screen with the rev of its picks the page draws: one whose picks changed
    // elsewhere is left out by the server (design-web.md 3 章の 2).
    const byID = new Map(screens.map((s) => [s.id, s]));
    const ids = g ? (g.items || []).filter((it) => (g.approvable || []).indexOf(it.n) >= 0).map((it) => it.screen_id)
      : Array.from(picked.values());
    const chosen = ids.map((id) => ({ id: id, rev: byID.has(id) ? byID.get(id).rev : -1 }));
    const req = g ? { screens: chosen, group: g.id, rev: g.rev } : { screens: chosen };
    try { r = await post("/api/approve/begin", req); } catch (e) {
      const msg = e.message;
      if (g && e.status === 409) await load(false);
      status(msg, true);
      return;
    }
    status("");
    pending = r;
    $("confirm-title").textContent = (r.group ? "組 " + r.group + " の " : "次の ") + (r.items || []).length + " 件を承認します";
    $("confirm-group").hidden = !r.group;
    $("confirm-group").textContent = r.group ? "組の件をまとめて承認します。1 件でも断られたら、どれも承認しません" : "";
    $("confirm-merge").hidden = !r.merge;
    $("confirm-repos").hidden = !(r.repos > 1);
    $("confirm-repos").textContent = r.repos + " つのリポジトリにまたがります";
    const list = $("confirm-list"), ex = $("confirm-excluded");
    clear(list); clear(ex);
    let differs = false;
    for (const it of r.items || []) {
      // What is sent comes from the begin's answer (the screen made again with the picks
      // put on it), never from the page (#168 design-web.md 6 章).
      const prop = new Set(it.proposed || []);
      const rv = [];
      if (it.event) rv.push("判定 " + (eventWords[it.event] || it.event) + (prop.has("event") ? " [agent の案]" : ""));
      if (it.send_mode) rv.push("送り方 " + (modeWords[it.send_mode] || it.send_mode) + (prop.has("send_mode") ? " [agent の案]" : ""));
      if (it.method) rv.push("方法 " + it.method);
      if (it.draft !== undefined && it.draft !== null) rv.push("draft " + (it.draft ? "する" : "しない"));
      if (it.task !== undefined && it.task !== null) rv.push("Asana のリンク " + (it.task ? "付ける" : "付けない"));
      rv.push("送るもの " + it.sends + " 件");
      if ((it.reviewers || []).length) rv.push("頼む人 " + it.reviewers.join(", "));
      const li = el("li", (it.scope ? it.scope + "  " : "") + it.head + "  " + (kinds[it.kind] || it.kind) + "  " + rv.join("  ") +
        "  fp " + it.approval_fp);
      if ((it.points || []).length) {
        const pts = el("ul", undefined, "points");
        for (const p of it.points) pts.appendChild(el("li", p));
        li.appendChild(pts);
      }
      if (it.event === "APPROVE") li.appendChild(el("div", "承認 (Approve) として送ります。送ったら取り消せません", "warn-note"));
      if (!sameAsPage(it, byID.get(it.id))) {
        differs = true;
        li.className = "ng";
        li.appendChild(el("div", "ページの表示と違います。見直してください"));
      }
      list.appendChild(li);
    }
    for (const x of r.excluded || []) {
      const sc = byID.get(x.id);
      ex.appendChild(el("li", "外しました: " + (sc ? (sc.scope ? sc.scope + " " : "") + sc.head : x.id) + "  " + x.message, "ng"));
    }
    $("confirm-ok").disabled = !r.session || differs;
    $("confirm").showModal();
    // A screen left out (its picks changed elsewhere, or its content) is drawn again as the
    // server has it.
    if ((r.excluded || []).length || differs) load(false);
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
    setApproving(true);
    try { await approveWith(r, cred); } finally { setApproving(false); }
  }

  // setApproving makes the picks' parts and the lane's not pressable while an approval
  // runs.
  function setApproving(on) {
    approving = on;
    $("lane-select").disabled = on;
    $("lane-all").disabled = on;
    if (current && !$("detail").hidden) show(current);
  }

  async function approveWith(r, cred) {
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
      ul.appendChild(el("li", mark + (x.scope ? x.scope + "  " : "") + x.head + "  " + (kinds[x.kind] || x.kind) + "  " + x.message,
        x.approved ? "ok" : "ng"));
    }
    $("results-box").hidden = false;
    status("");
  }

  document.addEventListener("DOMContentLoaded", () => {
    if (navigator.webdriver) status("自動操作されているブラウザです。承認には自分のブラウザを使ってください", true);
    // Reading the list again makes every screen again: the picks go back to the first
    // values, so the user is asked first (design-web.md 3 章).
    $("refresh").addEventListener("click", () => {
      if (screens.some((x) => x.rev > 0) && !window.confirm("選びは初めに戻ります。作り直しますか")) return;
      load(true);
    });
    $("approve").addEventListener("click", () => begin(null));
    $("confirm-cancel").addEventListener("click", () => { giveUp(pending); pending = null; $("confirm").close(); });
    // Esc closes the dialog without the button.
    $("confirm").addEventListener("cancel", () => { giveUp(pending); pending = null; });
    $("confirm-ok").addEventListener("click", finish);
    $("detail-close").addEventListener("click", () => closeDetail(true));
    $("lane-select").addEventListener("change", (ev) => {
      const v = ev.target.value;
      setLane(v === "*" ? null : v === "-" ? "" : v.startsWith("l:") ? v.slice(2) : lane, true);
    });
    $("lane-all").addEventListener("click", () => setLane(null, true));
    // Back and forward: the lane of the path (or of the list a screen came from), and the
    // screen of a /c/ path when it is in the list.
    window.addEventListener("popstate", (ev) => {
      // While an approval runs the page stays as it is: its path is put back.
      if (approving) {
        // Moved to an entry of the same path, it is replaced: not one more pushed (#224).
        const back = (current && screenPath(current)) || lanePathOf(lane);
        if (location.pathname === back) history.replaceState({ lane: lane }, "", back);
        else history.pushState({ lane: lane }, "", back);
        return;
      }
      const t = parseWebPath(location.pathname);
      const fromPath = parseLanePath(location.pathname);
      setLane(t ? stateLane(ev.state) : fromPath !== null ? fromPath : stateLane(ev.state) === "" ? "" : null, false);
      const sc = t ? screens.find((x) => same(x.scope, t.scope) && x.change === t.change) : null;
      if (sc && sc.screen.opens) showOwn(sc);
      else { $("detail").hidden = true; current = null; }
    });
    $("detail-pick").addEventListener("change", (ev) => { if (current) pick(current, ev.target.checked); });
    load(false);
  });
})();
