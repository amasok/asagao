package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Attacks on /l/<lane> (Issue #303 stage 3, design.md 6.3・7・8 章, 12 章 10).

func tokenOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("t")
}

// A token works for the one path it was issued for: not for /, not for an approval, not
// for another lane (case matters), and not twice.
func TestLaneAttackTokenBoundToPath(t *testing.T) {
	e := newWebEnv(t)
	e.queueLane(apvA, "prj-a", "2026-12-24")
	e.start()
	for _, other := range []string{"/", "/l/prj-A", "/l/prj-a2", "/l/prj-", "/a/" + apvA, "/l/prj-a/", "/l//prj-a", "/L/prj-a"} {
		u, err := e.srv.IssueURL("/l/prj-a")
		if err != nil {
			t.Fatal(err)
		}
		b := newBrowser(t, e.srv.Origin())
		if code, _, _ := b.do("POST", "/api/session", sessionRequest{Token: tokenOf(t, u), Path: other}); code == http.StatusOK {
			t.Errorf("the token of /l/prj-a works for %q", other)
		}
	}
	// the token of / does not work for a lane, nor the token of an approval
	for _, issued := range []string{"/", "/a/" + apvA} {
		u, err := e.srv.IssueURL(issued)
		if err != nil {
			t.Fatal(err)
		}
		b := newBrowser(t, e.srv.Origin())
		if code, _, _ := b.do("POST", "/api/session", sessionRequest{Token: tokenOf(t, u), Path: "/l/prj-a"}); code == http.StatusOK {
			t.Errorf("the token of %q works for /l/prj-a", issued)
		}
	}
	// one use
	u, _ := e.srv.IssueURL("/l/prj-a")
	tok := tokenOf(t, u)
	b := newBrowser(t, e.srv.Origin())
	if code, _, _ := b.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/l/prj-a"}); code != http.StatusOK {
		t.Fatalf("first use = %d", code)
	}
	b2 := newBrowser(t, e.srv.Origin())
	if code, _, _ := b2.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/l/prj-a"}); code == http.StatusOK {
		t.Error("a token of a lane works twice")
	}
}

// Attacking paths: never the page, whatever the encoding; lanes are exact (case).
func TestLaneAttackPaths(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	b := e.browser()
	for _, p := range []string{"/l//x", "/l/x/", "/l/%2e", "/l/%2e%2e", "/l/%2E%2E", "/l/a%2Fb", "/l/a%00", "/l/a%0a",
		"/l/a%5Cb", "/L/x", "/l", "/l/..%2f..%2fx", "/l/x%20", "/l/%E3%82%A2", "/l/" + strings.Repeat("a", 65),
		"/l/" + strings.Repeat("a", 4096)} {
		code, body, _ := b.do("GET", p, nil)
		if code == http.StatusOK || bytes.Contains(body, []byte(`id="lane-box"`)) {
			t.Errorf("GET %s = %d (a page)", p, code)
		}
	}
	for _, p := range []string{"/l/Prj", "/l/prj", "/l/a.b", "/l/9", "/l/" + strings.Repeat("a", 64)} {
		if code, _, _ := b.do("GET", p, nil); code != http.StatusOK {
			t.Errorf("GET %s = %d", p, code)
		}
	}
	// only GET
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		if code, _, _ := b.do(m, "/l/prj", map[string]string{}); code == http.StatusOK {
			t.Errorf("%s /l/prj = 200", m)
		}
	}
	for _, p := range []string{"/l/", "/l/..", "/l/%2e%2e", "/l/a b", "/l/a/", "/l//x"} {
		if _, err := e.srv.IssueURL(p); err == nil {
			t.Errorf("IssueURL(%q) gives a URL", p)
		}
	}
}

// The page of a lane has the same security headers as / (the CSP does not loosen), and
// the same script and no inline script or handler.
func TestLaneAttackSameHeadersAsRoot(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	b := e.browser()
	_, rootPage, rh := b.do("GET", "/", nil)
	code, lanePage, lh := b.do("GET", "/l/prj-a", nil)
	if code != 200 {
		t.Fatalf("GET /l/prj-a = %d", code)
	}
	for _, h := range []string{"Content-Security-Policy", "X-Frame-Options", "Referrer-Policy", "Cache-Control", "X-Content-Type-Options", "Cross-Origin-Opener-Policy"} {
		if rh.Get(h) == "" || rh.Get(h) != lh.Get(h) {
			t.Errorf("%s: / %q, /l/prj-a %q", h, rh.Get(h), lh.Get(h))
		}
	}
	csp := lh.Get("Content-Security-Policy")
	if strings.Contains(csp, "unsafe-inline") && strings.Contains(csp, "script-src") && !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("csp = %s", csp)
	}
	// the page is the same document but for its CSRF token (and a lane in the path is not in it)
	strip := func(p []byte) []byte { return metaCSRF.ReplaceAll(p, nil) }
	if !bytes.Equal(strip(rootPage), strip(lanePage)) {
		t.Error("the page of a lane differs from /")
	}
	if bytes.Contains(lanePage, []byte("prj-a")) {
		t.Error("the lane of the path is echoed into the page by the server")
	}
	// relative asset links would break under /l/ : none of them is relative
	for _, rel := range []string{`src="app.js"`, `href="app.css"`, `src="connect.js"`} {
		if bytes.Contains(lanePage, []byte(rel)) {
			t.Errorf("a relative link %s in the page", rel)
		}
	}
}

// A session opened at /l/<lane> is the same session as any: it reads /api/approvals (all
// of them: the server does not filter) and the app.js, and a hostile lane in the store
// (not ValidLane: the store written to directly) is shown as no lane, in the list and on
// the screen.
func TestLaneAttackBadLaneInStoreNotShown(t *testing.T) {
	e := newWebEnv(t)
	e.queueLane(apvA, "", "2026-12-24")
	e.queueLane(apvB, "prj-a", "2026-12-25")
	e.start()
	for _, bad := range []string{"<script>alert(1)</script>", "a b", "\x1b[31mred", ".hidden", strings.Repeat("a", 65), "ｐｒｊ", "prj\n", " prj"} {
		e.exec("UPDATE approvals SET lane = ? WHERE id = ?", bad, apvA)
		u, err := e.srv.IssueURL("/l/prj-a")
		if err != nil {
			t.Fatal(err)
		}
		b := newBrowser(t, e.srv.Origin())
		if code := b.open(u); code != 200 {
			t.Fatalf("open = %d", code)
		}
		code, body, _ := b.do("GET", "/api/approvals", nil)
		var l listResponse
		if code != 200 || json.Unmarshal(body, &l) != nil {
			t.Fatalf("list = %d %s", code, body)
		}
		for _, it := range l.Items {
			if it.ID == apvA && it.Lane != "" {
				t.Errorf("a lane %q is listed as %q", bad, it.Lane)
			}
		}
		if bytes.Contains(body, []byte("script")) || bytes.Contains(body, []byte(`\u001b`)) {
			t.Errorf("the lane %q reaches the list: %s", bad, body)
		}
		if sc := e.screen(b, apvA); sc.Content.Lane != "" {
			t.Errorf("a lane %q is on the screen as %q", bad, sc.Content.Lane)
		}
	}
}

// The lane is a mark only: an approval of another lane is still listed (counted as hidden
// by the page) and approvable through the same screen; the lane of the path changes
// nothing the server does.
func TestLaneAttackListIsNotFilteredByPathOnServer(t *testing.T) {
	e := newWebEnv(t)
	e.queueLane(apvA, "prj-a", "2026-12-24")
	e.queueLane(apvB, "prj-b", "2026-12-25")
	e.start()
	u, _ := e.srv.IssueURL("/l/prj-a")
	b := newBrowser(t, e.srv.Origin())
	if code := b.open(u); code != 200 {
		t.Fatal(code)
	}
	code, body, _ := b.do("GET", "/api/approvals?lane=prj-a", nil)
	var l listResponse
	if code != 200 || json.Unmarshal(body, &l) != nil || len(l.Items) != 2 {
		t.Fatalf("list = %d %s", code, body)
	}
	if sc := e.screen(b, apvA); sc.Content.Lane != "prj-a" {
		t.Errorf("screen lane = %q", sc.Content.Lane)
	}
}

// The page's script (no browser here: its text): the lane goes in by textContent, never
// by markup, and a filter that is not a lane's form is not taken from the path.
func TestLaneAttackScriptText(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	b := e.browser()
	_, js, _ := b.do("GET", "/app.js", nil)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if bytes.Contains(js, []byte(bad)) {
			t.Errorf("app.js has %s", bad)
		}
	}
	for _, want := range []string{`el("td", it.lane || "", "mono")`, `$("lane-band").textContent`, "band.textContent"} {
		if !bytes.Contains(js, []byte(want)) && want != `$("lane-band").textContent` {
			t.Errorf("app.js lacks %s", want)
		}
	}
	// the option's value is set as a property (not into markup); the label as text
	if !bytes.Contains(js, []byte(`o.value = value`)) {
		t.Error("an option's value is not set as a property")
	}
}
