// yugao's registration of a passkey (openspec/changes/archive/2026-12-07-web-approval design.md 3.1): create a
// key, then sign once with it. Each step is a button: browsers (Safari) let WebAuthn run
// only from the user's click. The page draws with textContent only.
"use strict";

(function () {
  const csrf = document.querySelector('meta[name="yugao-csrf"]').getAttribute("content");
  const $ = (id) => document.getElementById(id);
  // The page's words, a pair for each (openspec/changes/archive/2026-12-20-i18n/design.md 4.5): the
  // registration's language (begin's lang, the TUI's) picks one; until then the
  // browser's. The Go test reads these tables: one entry a line, the same keys in both, no
  // Japanese in en.
  const T = {
    ja: {
      title: "yugao · 鍵の登録",
      heading: "yugao · Web の承認の鍵を登録する",
      no_automation: "登録の間は、ブラウザの自動操作の拡張と remote debugging を止めてください。",
      no_reload: "このページを読み直したり、別のタブで開いたりすると、登録は取り消されます。",
      create: "1. 鍵を作る (Touch ID)",
      proof: "2. 作った鍵で確かめる (Touch ID)",
      failed: "失敗しました ({0})",
      create_failed: "鍵を作れませんでした ({0})。もう一度押せます",
      no_public_key: "このブラウザは鍵の公開鍵を渡せません。新しいブラウザで登録してください",
      bad_alg: "この鍵の種類は使えません (P-256 か RSA だけ)",
      created: "鍵を作りました。続けて 2. を押して、作った鍵で確かめてください",
      proof_failed: "確かめられませんでした ({0})。もう一度押せます",
      done: "鍵 {0} を受け付けました。TUI に戻って、y で登録してください (このタブは閉じてかまいません)",
      webdriver: "自動で操作されているブラウザでは登録できません",
      no_passkey: "このブラウザは passkey を使えません",
      press_create: "1. を押して、鍵を作ってください",
    },
    en: {
      title: "yugao · key registration",
      heading: "yugao · register a key for the web approval",
      no_automation: "While registering, turn off the browser's automation extensions and remote debugging.",
      no_reload: "Reading this page again, or opening it in another tab, calls the registration off.",
      create: "1. Create a key (Touch ID)",
      proof: "2. Check with the key created (Touch ID)",
      failed: "failed ({0})",
      create_failed: "could not create a key ({0}); you can press again",
      no_public_key: "this browser cannot hand over the key's public key; register with a newer browser",
      bad_alg: "this kind of key cannot be used (P-256 or RSA only)",
      created: "the key is created; press 2. next to check with it",
      proof_failed: "could not check ({0}); you can press again",
      done: "key {0} is received; go back to the TUI and press y to register it (this tab may be closed)",
      webdriver: "a browser driven automatically cannot register",
      no_passkey: "this browser cannot use passkeys",
      press_create: "press 1. to create a key",
    },
  };
  let W = T[/^ja\b/i.test(navigator.language || "") ? "ja" : "en"];
  const has = (o, k) => Object.prototype.hasOwnProperty.call(o, k);
  // t is the word of key with {0} put in (the value is not read as words).
  function t(key) {
    const args = Array.prototype.slice.call(arguments, 1);
    const s = has(W, key) ? W[key] : key;
    return s.replace(/\{(\d)\}/g, (m, i) => String(args[Number(i)]));
  }
  function drawFixed() {
    document.title = t("title");
    for (const e of document.querySelectorAll("[data-t]")) e.textContent = t(e.getAttribute("data-t"));
  }
  // setLang takes the registration's language and draws the page's fixed words in it.
  function setLang(l) {
    if (!has(T, l)) return;
    W = T[l];
    document.documentElement.lang = l;
    drawFixed();
  }
  let begun = null;
  let proof = null;

  function status(text, bad) { const s = $("status"); s.textContent = text || ""; s.className = bad ? "ng" : ""; }
  function stop(text) { status(text, true); $("create").disabled = true; $("proof").disabled = true; }

  async function post(path, body) {
    const r = await fetch(path, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-Yugao-CSRF": csrf },
      body: JSON.stringify(body),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || t("failed", r.status));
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

  async function create() {
    $("create").disabled = true;
    const b = begun;
    let cred;
    try {
      cred = await navigator.credentials.create({ publicKey: {
        challenge: b64urlToBuf(b.challenge),
        rp: { id: b.rp_id, name: "yugao" },
        user: { id: b64urlToBuf(b.user_id), name: "yugao", displayName: "yugao" },
        pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -257 }],
        authenticatorSelection: { userVerification: "required", residentKey: "preferred" },
        attestation: "none",
        timeout: b.timeout_ms,
        excludeCredentials: (b.exclude || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
      } });
    } catch (e) {
      status(t("create_failed", e.name), true);
      $("create").disabled = false;
      return;
    }
    const resp = cred.response;
    if (!resp.getPublicKey || !resp.getAuthenticatorData || !resp.getPublicKeyAlgorithm) {
      stop(t("no_public_key"));
      return;
    }
    const pub = resp.getPublicKey();
    if (!pub) { stop(t("bad_alg")); return; }
    try {
      proof = await post("/api/register/create", {
        credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(resp.clientDataJSON),
        authenticator_data: bufToB64url(resp.getAuthenticatorData()),
        public_key: bufToB64url(pub),
        alg: resp.getPublicKeyAlgorithm(),
      });
    } catch (e) { stop(e.message); return; }
    status(t("created"));
    $("proof").disabled = false;
  }

  async function prove() {
    $("proof").disabled = true;
    let cred;
    try {
      cred = await navigator.credentials.get({ publicKey: {
        challenge: b64urlToBuf(proof.challenge), rpId: begun.rp_id, timeout: begun.timeout_ms,
        userVerification: "required",
        allowCredentials: (proof.allow || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
      } });
    } catch (e) {
      status(t("proof_failed", e.name), true);
      $("proof").disabled = false;
      return;
    }
    let r;
    try {
      r = await post("/api/register/proof", {
        credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(cred.response.clientDataJSON),
        authenticator_data: bufToB64url(cred.response.authenticatorData),
        signature: bufToB64url(cred.response.signature),
      });
    } catch (e) { stop(e.message); return; }
    status("");
    const d = $("done");
    d.textContent = t("done", r.key);
    d.hidden = false;
  }

  document.addEventListener("DOMContentLoaded", async () => {
    drawFixed();
    if (navigator.webdriver) { stop(t("webdriver")); return; }
    if (!window.PublicKeyCredential || !navigator.credentials) { stop(t("no_passkey")); return; }
    $("create").addEventListener("click", create);
    $("proof").addEventListener("click", prove);
    try { begun = await post("/api/register/begin", {}); } catch (e) { stop(e.message); return; }
    setLang(begun.lang);
    status(t("press_create"));
    $("create").disabled = false;
  });
})();
