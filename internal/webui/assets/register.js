// yugao's registration of a passkey (openspec/changes/archive/2026-12-07-web-approval design.md 3.1): create a
// key, then sign once with it. Each step is a button: browsers (Safari) let WebAuthn run
// only from the user's click. The page draws with textContent only.
"use strict";

(function () {
  const csrf = document.querySelector('meta[name="yugao-csrf"]').getAttribute("content");
  const $ = (id) => document.getElementById(id);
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
      status("鍵を作れませんでした (" + e.name + ")。もう一度押せます", true);
      $("create").disabled = false;
      return;
    }
    const resp = cred.response;
    if (!resp.getPublicKey || !resp.getAuthenticatorData || !resp.getPublicKeyAlgorithm) {
      stop("このブラウザは鍵の公開鍵を渡せません。新しいブラウザで登録してください");
      return;
    }
    const pub = resp.getPublicKey();
    if (!pub) { stop("この鍵の種類は使えません (P-256 か RSA だけ)"); return; }
    try {
      proof = await post("/api/register/create", {
        credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(resp.clientDataJSON),
        authenticator_data: bufToB64url(resp.getAuthenticatorData()),
        public_key: bufToB64url(pub),
        alg: resp.getPublicKeyAlgorithm(),
      });
    } catch (e) { stop(e.message); return; }
    status("鍵を作りました。続けて 2. を押して、作った鍵で確かめてください");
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
      status("確かめられませんでした (" + e.name + ")。もう一度押せます", true);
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
    d.textContent = "鍵 " + r.key + " を受け付けました。TUI に戻って、y で登録してください (このタブは閉じてかまいません)";
    d.hidden = false;
  }

  document.addEventListener("DOMContentLoaded", async () => {
    if (navigator.webdriver) { stop("自動で操作されているブラウザでは登録できません"); return; }
    if (!window.PublicKeyCredential || !navigator.credentials) { stop("このブラウザは passkey を使えません"); return; }
    $("create").addEventListener("click", create);
    $("proof").addEventListener("click", prove);
    try { begun = await post("/api/register/begin", {}); } catch (e) { stop(e.message); return; }
    status("1. を押して、鍵を作ってください");
    $("create").disabled = false;
  });
})();
