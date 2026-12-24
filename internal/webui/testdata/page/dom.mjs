// The part of a browser that assets/app.js uses, for page_test.go: a page made from
// index.html, its history, its fetch and its passkey, run with node's standard library
// only. What a user cannot press (hidden, disabled, in a closed dialog, behind an open one)
// cannot be pressed here either. What the page does not use is not here: a call of it fails.
import vm from "node:vm";

class Event {
  constructor(type, init) { this.type = type; this.stopped = false; Object.assign(this, init); }
  stopPropagation() { this.stopped = true; }
}

const voidTags = new Set(["meta", "link", "input", "br"]);
// The elements the page may make. A script, an image... would come from a text read as HTML.
const madeTags = new Set(["li", "span", "div", "p", "pre", "h3", "ul", "dl", "dt", "dd", "button", "input", "label", "select", "option"]);

export class Page {
  // opts: html, js, path (the page's path), state (its history.state).
  constructor(opts) {
    this.broken = []; // what the page must never do; a case with any fails
    this.requests = []; // {method, path, headers, credentials, body}
    this.routes = new Map(); // "POST /api/..." -> (body) => answer | promise of one
    this.timers = [];
    this.confirms = []; // the texts of window.confirm
    this.confirmAnswer = true;
    this.passkeys = []; // what navigator.credentials.get was asked
    this.passkey = async () => assertion();
    this.entries = [{ path: opts.path || "/", state: opts.state === undefined ? null : opts.state }];
    this.at = 0;
    this.windowListeners = new Map();
    this.root = this.#parse(opts.html);
    this.#run(opts.js);
  }

  // ---- the document ----

  #element(tag) {
    const page = this;
    const e = {
      tag, id: "", className: "", type: "", title: "", hidden: false, disabled: false, checked: false, selected: false,
      open: false, kids: [], parent: null, attrs: new Map(), listeners: new Map(), text: null, own: "",
      get children() { return this.kids.filter((k) => k.tag !== "#text"); },
      get firstChild() { return this.kids[0] || null; },
      get lastElementChild() { return this.children.at(-1) || null; },
      get textContent() { return this.tag === "#text" ? this.text : this.kids.map((k) => k.textContent).join(""); },
      set textContent(s) {
        for (const k of this.kids) k.parent = null;
        this.kids = [];
        if (String(s) !== "") this.appendChild(page.#textNode(String(s)));
      },
      get value() {
        if (this.tag !== "select") return this.own;
        const all = this.children;
        return (all.filter((o) => o.selected).at(-1) || all[0] || { value: "" }).value;
      },
      set value(v) {
        if (this.tag !== "select") { this.own = String(v); return; }
        for (const o of this.children) o.selected = o.value === v;
      },
      get classList() {
        const el = this;
        const now = () => el.className.split(" ").filter(Boolean);
        return {
          contains: (c) => now().includes(c),
          add: (c) => { el.className = [...new Set([...now(), c])].join(" "); },
          toggle: (c, on) => { el.className = [...now().filter((x) => x !== c), ...(on ? [c] : [])].join(" "); },
        };
      },
      appendChild(k) {
        if (k.parent) k.parent.removeChild(k);
        k.parent = this;
        this.kids.push(k);
        return k;
      },
      removeChild(k) {
        const i = this.kids.indexOf(k);
        if (i < 0) throw new Error("removeChild: not a child");
        this.kids.splice(i, 1);
        k.parent = null;
        return k;
      },
      getAttribute(n) { return this.attrs.has(n) ? this.attrs.get(n) : null; },
      addEventListener(type, f) { this.listeners.set(type, [...(this.listeners.get(type) || []), f]); },
      querySelectorAll(sel) { return page.#query(this, sel); },
      scrollIntoView() {},
      showModal() { this.open = true; },
      close() { this.open = false; },
    };
    for (const p of ["innerHTML", "outerHTML", "insertAdjacentHTML", "srcdoc"]) {
      const no = () => { this.broken.push("the page used " + p); throw new Error(p); };
      Object.defineProperty(e, p, { get: no, set: no });
    }
    return e;
  }

  #textNode(s) { const n = this.#element("#text"); n.text = s; return n; }

  #parse(html) {
    const root = this.#element("#document");
    const stack = [root];
    for (const m of html.matchAll(/<!DOCTYPE[^>]*>|<(\/?)([a-z][a-z0-9]*)((?:\s+[a-z-]+(?:="[^"]*")?)*)\s*>|([^<]+)|</gi)) {
      const [whole, end, tag, attrs, text] = m;
      if (whole === "<") throw new Error("index.html has a tag this parser does not read");
      if (text !== undefined) { stack.at(-1).appendChild(this.#textNode(text)); continue; }
      if (tag === undefined) continue;
      if (end) {
        if (stack.pop().tag !== tag) throw new Error("index.html: </" + tag + "> closes another tag");
        continue;
      }
      const e = this.#element(tag);
      for (const a of attrs.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) {
        e.attrs.set(a[1], a[2] || "");
        if (a[1] === "id" || a[1] === "type") e[a[1]] = a[2];
        if (a[1] === "class") e.className = a[2];
        if (a[1] === "hidden" || a[1] === "disabled") e[a[1]] = true;
      }
      stack.at(-1).appendChild(e);
      if (!voidTags.has(tag)) stack.push(e);
    }
    if (stack.length !== 1) throw new Error("index.html: a tag is not closed");
    return root;
  }

  all(e = this.root) { return e.children.flatMap((k) => [k, ...this.all(k)]); }

  // #query reads the selectors the page uses: [attr], meta[name="..."], .class tag, lists.
  #query(from, sel) {
    const tests = sel.split(",").map((s) => {
      const x = s.trim();
      let m = /^([a-z]*)\[([a-z-]+)(?:="([^"]*)")?\]$/.exec(x);
      if (m) return (e) => (!m[1] || e.tag === m[1]) && e.attrs.has(m[2]) && (m[3] === undefined || e.attrs.get(m[2]) === m[3]);
      m = /^\.([a-z-]+) ([a-z]+)$/.exec(x);
      if (!m) throw new Error("dom.mjs does not read the selector " + sel);
      return (e) => {
        if (e.tag !== m[2]) return false;
        for (let p = e.parent; p; p = p.parent) if (p.classList.contains(m[1])) return true;
        return false;
      };
    });
    return this.all(from).filter((e) => tests.some((f) => f(e)));
  }

  $(id) {
    const e = this.all().find((x) => x.id === id);
    if (!e) throw new Error("no element " + id);
    return e;
  }

  // ---- the window ----

  #run(js) {
    const page = this;
    const move = (state, path, add) => {
      if (!/^\/(?!\/)/.test(path)) page.broken.push("the page moved to " + path);
      const entry = { path, state: JSON.parse(JSON.stringify(state)) };
      if (add) { page.entries = [...page.entries.slice(0, page.at + 1), entry]; page.at++; } else page.entries[page.at] = entry;
    };
    const window = {
      Event,
      console,
      atob, btoa,
      location: { get pathname() { return page.path; } },
      history: {
        get state() { return page.entries[page.at].state; },
        pushState: (s, _, p) => move(s, p, true),
        replaceState: (s, _, p) => move(s, p, false),
      },
      navigator: {
        language: "ja", webdriver: false,
        credentials: { get: (o) => { page.passkeys.push(o.publicKey); return page.passkey(o.publicKey); } },
      },
      document: {
        title: "",
        documentElement: { lang: "" },
        getElementById: (id) => page.all().find((e) => e.id === id) || null,
        querySelector: (s) => page.#query(page.root, s)[0] || null,
        querySelectorAll: (s) => page.#query(page.root, s),
        createElement: (tag) => {
          if (!madeTags.has(tag)) page.broken.push("the page made <" + tag + ">");
          return page.#element(tag);
        },
        createTextNode: (s) => page.#textNode(String(s)),
        addEventListener: (type, f) => { if (type === "DOMContentLoaded") page.ready = f; },
        write: () => page.broken.push("the page used document.write"),
      },
      confirm: (text) => { page.confirms.push(text); return page.confirmAnswer; },
      setTimeout: (f) => { page.timers.push(f); },
      fetch: (path, init) => page.#fetch(path, init || {}),
      addEventListener: (type, f) => page.windowListeners.set(type, [...(page.windowListeners.get(type) || []), f]),
    };
    window.window = window;
    this.window = window;
    vm.runInContext(js, vm.createContext(window), { filename: "app.js" });
  }

  async #fetch(path, init) {
    const method = init.method || "GET";
    const q = { method, path, headers: { ...init.headers }, credentials: init.credentials,
      body: init.body === undefined ? null : JSON.parse(init.body) };
    this.requests.push(q);
    const route = this.routes.get(method + " " + path);
    if (!route) { this.broken.push("the page asked for " + method + " " + path); throw new Error("no route"); }
    const { status, body } = await route(q.body);
    return { ok: status >= 200 && status < 300, status, json: async () => {
      if (body === undefined) throw new SyntaxError("not JSON");
      return JSON.parse(JSON.stringify(body));
    } };
  }

  // on answers the page's requests: body is the answer, or a function that gives it.
  on(route, body, status = 200) {
    this.routes.set(route, async (q) => ({ status, body: typeof body === "function" ? await body(q) : body }));
  }

  // hold keeps the requests of route waiting; the function returned answers them.
  hold(route) {
    let answer;
    const held = new Promise((ok) => { answer = ok; });
    this.routes.set(route, () => held);
    return async (body, status = 200) => { answer({ status, body }); await settle(); };
  }

  sent(path) { return this.requests.filter((q) => q.path === path); }

  get path() { return this.entries[this.at].path; }

  // ---- the user ----

  async start() { this.ready(); await settle(); }

  // pressable is whether the user can press e now.
  pressable(e) {
    const modal = this.all().find((x) => x.tag === "dialog" && x.open);
    let inModal = false;
    if (e.disabled) return false;
    for (let p = e; p; p = p.parent) {
      if (p.hidden || (p.tag === "dialog" && !p.open)) return false;
      if (p === modal) inModal = true;
      if (!p.parent && p !== this.root) return false; // no longer in the page
    }
    return !modal || inModal;
  }

  // press presses e as a mouse does, without waiting; false when it cannot be pressed.
  press(e) {
    if (!this.pressable(e)) return false;
    if (e.tag === "input" && e.type === "checkbox") {
      e.checked = !e.checked;
      this.fire(e, "click");
      this.fire(e, "change");
    } else this.fire(e, "click");
    return true;
  }

  async click(e) {
    if (!this.press(e)) throw new Error("cannot press " + (e.id || e.textContent || e.tag));
    await settle();
  }

  async select(e, value) {
    if (!this.pressable(e)) throw new Error("cannot press " + e.id);
    if (!e.children.some((o) => o.value === value)) throw new Error(e.id + " has no option " + value);
    e.value = value;
    this.fire(e, "change");
    await settle();
  }

  fire(e, type) {
    const ev = new Event(type, { target: e });
    for (let p = e; p && !ev.stopped; p = p.parent) for (const f of p.listeners.get(type) || []) f(ev);
  }

  // esc closes the open dialog as the key does: cancel, then close.
  async esc() {
    const d = this.all().find((x) => x.tag === "dialog" && x.open);
    this.fire(d, "cancel");
    d.close();
    await settle();
  }

  // go is the browser's back (-1) and forward (1).
  async go(n) {
    if (!this.entries[this.at + n]) throw new Error("no entry of the history to go to");
    this.at += n;
    for (const f of this.windowListeners.get("popstate") || []) f(new Event("popstate", { state: this.entries[this.at].state }));
    await settle();
  }

  async runTimers() {
    for (const f of this.timers.splice(0)) f();
    await settle();
  }
}

// settle lets the page's promises go on until they wait for the test.
export async function settle() { for (let i = 0; i < 10; i++) await new Promise((ok) => setImmediate(ok)); }

// assertion is what a passkey gives: bytes whose base64 has +, / and = in it.
export function assertion() {
  const buf = (...b) => new Uint8Array(b).buffer;
  return { rawId: buf(251, 255), response: { clientDataJSON: buf(1), authenticatorData: buf(2, 3), signature: buf(255, 239, 190, 7) } };
}
