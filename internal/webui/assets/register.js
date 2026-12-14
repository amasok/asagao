// asagao's registration of a passkey (openspec/changes/web-passkey-approval design.md
// 3.1, copied from yugao's register.js): create a key, then sign once with it. Each step
// is a button: browsers (Safari) let WebAuthn run only from the user's click. The page
// draws with textContent only.
"use strict";

(function () {
  const ja = document.documentElement.lang !== "en";
  const W = ja ? {
    title: "asagao · web の承認に使う passkey を登録する",
    noDriving: "登録の間は、ブラウザの自動操作の拡張と remote debugging を止めてください。",
    noReload: "このページを読み直したり、別のタブで開いたりすると、登録は取り消されます。",
    create: "1. 鍵を作る (Touch ID)",
    proof: "2. 作った鍵で確かめる (Touch ID)",
    driven: "自動で操作されているブラウザでは登録できません",
    noPasskey: "このブラウザは passkey を使えません",
    pressCreate: "1. を押して、鍵を作ってください",
    createFailed: (n) => "鍵を作れませんでした (" + n + ")。もう一度押せます",
    noPublicKey: "このブラウザは鍵の公開鍵を渡せません。新しいブラウザで登録してください",
    badKind: "この鍵の種類は使えません (P-256 か RSA だけ)",
    created: "鍵を作りました。続けて 2. を押して、作った鍵で確かめてください",
    proofFailed: (n) => "確かめられませんでした (" + n + ")。もう一度押せます",
    done: (k) => "鍵 " + k + " を受け付けました。TUI に戻って、y で登録してください (このタブは閉じてかまいません)",
    failed: (s) => "失敗しました (" + s + ")",
  } : {
    title: "asagao · register a passkey for approving in the browser",
    noDriving: "While registering, turn off the browser's automation extensions and remote debugging.",
    noReload: "Reloading this page or opening it in another tab calls the registration off.",
    create: "1. Create a key (Touch ID)",
    proof: "2. Check with the new key (Touch ID)",
    driven: "A browser driven by automation cannot register",
    noPasskey: "This browser cannot use passkeys",
    pressCreate: "Press 1. to create a key",
    createFailed: (n) => "The key was not created (" + n + "). You can press it again",
    noPublicKey: "This browser does not give the key's public key. Register with a newer browser",
    badKind: "This kind of key cannot be used (P-256 or RSA only)",
    created: "The key was created. Now press 2. to check with it",
    proofFailed: (n) => "The check failed (" + n + "). You can press it again",
    done: (k) => "Key " + k + " was received. Go back to the TUI and press y to register it (you may close this tab)",
    failed: (s) => "Failed (" + s + ")",
  };
  const csrf = document.querySelector('meta[name="asagao-csrf"]').getAttribute("content");
  const $ = (id) => document.getElementById(id);
  let begun = null;
  let proof = null;

  function status(text, bad) { const s = $("status"); s.textContent = text || ""; s.className = bad ? "ng" : ""; }
  function stop(text) { status(text, true); $("create").disabled = true; $("proof").disabled = true; }

  async function post(path, body) {
    const r = await fetch(path, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-Asagao-CSRF": csrf },
      body: JSON.stringify(body),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(typeof j.error === "string" ? j.error : W.failed(r.status));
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
        rp: { id: b.rp_id, name: "asagao" },
        user: { id: b64urlToBuf(b.user_id), name: "asagao", displayName: "asagao" },
        pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -257 }],
        authenticatorSelection: { userVerification: "required", residentKey: "preferred" },
        attestation: "none",
        timeout: b.timeout_ms,
        excludeCredentials: (b.exclude || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
      } });
    } catch (e) {
      status(W.createFailed(e.name), true);
      $("create").disabled = false;
      return;
    }
    const resp = cred.response;
    if (!resp.getPublicKey || !resp.getAuthenticatorData || !resp.getPublicKeyAlgorithm) {
      stop(W.noPublicKey);
      return;
    }
    const pub = resp.getPublicKey();
    if (!pub) { stop(W.badKind); return; }
    try {
      proof = await post("/api/register/create", {
        credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(resp.clientDataJSON),
        authenticator_data: bufToB64url(resp.getAuthenticatorData()),
        public_key: bufToB64url(pub),
        alg: resp.getPublicKeyAlgorithm(),
      });
    } catch (e) { stop(e.message); return; }
    status(W.created);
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
      status(W.proofFailed(e.name), true);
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
    d.textContent = W.done(String(r.key));
    d.hidden = false;
  }

  document.addEventListener("DOMContentLoaded", async () => {
    document.querySelectorAll("[data-t]").forEach((el) => { el.textContent = W[el.getAttribute("data-t")]; });
    if (navigator.webdriver) { stop(W.driven); return; }
    if (!window.PublicKeyCredential || !navigator.credentials) { stop(W.noPasskey); return; }
    $("create").addEventListener("click", create);
    $("proof").addEventListener("click", prove);
    try { begun = await post("/api/register/begin", {}); } catch (e) { stop(e.message); return; }
    status(W.pressCreate);
    $("create").disabled = false;
  });
})();
