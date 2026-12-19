// asagao's connecting page (openspec/changes/web-passkey-approval design-web.md 3 章): the
// one-time token in the URL is used once, from this same origin, through POST
// /api/session, which binds the browser's session (or makes one); the page then moves
// to the token's path with location.replace, so that the token stays out of the history
// and the Referer. It draws with textContent only.
"use strict";

(function () {
  const ja = document.documentElement.lang !== "en";
  const words = {
    connecting: ja ? "つないでいます…" : "Connecting…",
    failed: ja ? "このリンクは使えません (使用済みか、期限切れです)。もう一度開き直してください"
      : "This link cannot be used (it was used or it expired). Open it again.",
  };
  const status = (text, bad) => { const s = document.getElementById("status"); s.textContent = text; s.className = bad ? "ng" : ""; };
  // only "/", "/a/<ID>" and "/l/<lane>" (Issue #303) are moved to
  const safePath = (p) => p === "/" || /^\/a\/[A-Za-z0-9_]{1,64}$/.test(p) || /^\/l\/[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(p);

  document.addEventListener("DOMContentLoaded", async () => {
    status(words.connecting);
    const token = new URLSearchParams(location.search).get("t") || "";
    const path = location.pathname;
    // the token leaves the address bar first
    history.replaceState(null, "", path);
    if (!safePath(path)) { status(words.failed, true); return; }
    let ok = false;
    try {
      const r = await fetch("/api/session", {
        method: "POST", credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token: token, path: path }),
      });
      ok = r.ok;
    } catch (e) { ok = false; }
    if (!ok) { status(words.failed, true); return; }
    location.replace(path);
  });
})();
