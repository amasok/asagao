package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/ui/format"
)

// queueLane queues the task's due date as approval id, of lane (Issue #303).
func (e *webEnv) queueLane(id, lane, due string) {
	e.t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(id, "mcp:claude", "update_task").WithLane(lane))
	if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": due}, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
}

// 受け入れ条件 10 (design.md 12 章, 6.3・7 章): the URL of /l/<lane> opens the list page,
// works for that path only, and the list and the screen carry the lane.
func TestWebLaneList(t *testing.T) {
	e := newWebEnv(t)
	e.queueLane(apvA, "prj-a", "2026-12-24")
	e.queueLane(apvB, "", "2026-12-25")
	e.start()
	u, err := e.srv.IssueURL("/l/prj-a")
	if err != nil || !strings.Contains(u, "/l/prj-a?t=") {
		t.Fatalf("IssueURL = %q, %v", u, err)
	}
	// the token works for its path only
	other := newBrowser(t, e.srv.Origin())
	pu, _ := url.Parse(u)
	code, _, _ := other.do("POST", "/api/session", sessionRequest{Token: pu.Query().Get("t"), Path: "/l/prj-b"})
	if code == http.StatusOK {
		t.Fatal("the token of /l/prj-a works for /l/prj-b")
	}
	u, _ = e.srv.IssueURL("/l/prj-a")
	b := newBrowser(t, e.srv.Origin())
	if code := b.open(u); code != 200 {
		t.Fatalf("open = %d", code)
	}
	code, page, _ := b.do("GET", "/l/prj-a", nil)
	if code != 200 || !bytes.Contains(page, []byte(`id="lane-box"`)) || !bytes.Contains(page, []byte(`id="lane-all"`)) {
		t.Fatalf("the page of a lane = %d %s", code, page)
	}
	code, body, _ := b.do("GET", "/api/approvals", nil)
	var l listResponse
	if code != 200 || json.Unmarshal(body, &l) != nil || len(l.Items) != 2 {
		t.Fatalf("list = %d %s", code, body)
	}
	lanes := map[string]string{}
	for _, it := range l.Items {
		lanes[it.ID] = it.Lane
	}
	if lanes[apvA] != "prj-a" || lanes[apvB] != "" {
		t.Errorf("lanes = %v (the server lists all, with their lanes)", lanes)
	}
	if !bytes.Contains(body, []byte(`"lane":""`)) {
		t.Errorf("an approval with no lane has no lane key: %s", body)
	}
	sc := e.screen(b, apvA)
	if sc.Content.Lane != "prj-a" {
		t.Errorf("the screen's lane = %q", sc.Content.Lane)
	}
	// what each changes is named as the screens do, not by asagao's own word (due_on)
	for _, s := range []string{l.Items[0].Summary, l.Items[1].Summary, sc.Content.Summary} {
		if !strings.HasPrefix(s, format.FieldLabel(e.srv.lang, "due_on")+": ") {
			t.Errorf("summary = %q", s)
		}
	}
}

// Paths that are not a lane's are no page: no URL, no index.html.
func TestWebLaneBadPaths(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	b := e.browser()
	for _, p := range []string{"/l/", "/l/.", "/l/..", "/l/-x", "/l/.x", "/l/a b", "/l/a/b", "/l/%2e%2e",
		"/l/" + strings.Repeat("a", 65), "/l/<script>", "/l/ｐｒｊ", "/l/prj/"} {
		if _, err := e.srv.IssueURL(p); err == nil {
			t.Errorf("IssueURL(%q) gives a URL", p)
		}
	}
	for _, p := range []string{"/l/", "/l/-x", "/l/a%20b", "/l/%3Cscript%3E", "/l/" + strings.Repeat("a", 65)} {
		if code, _, _ := b.do("GET", p, nil); code == http.StatusOK {
			t.Errorf("GET %s = %d", p, code)
		}
	}
	if code, _, _ := b.do("GET", "/l/"+strings.Repeat("a", 64), nil); code != http.StatusOK {
		t.Errorf("GET of a 64-letter lane = %d", code)
	}
}

// The page lets go of what was chosen when the filter changes, draws lanes as text, and
// reads the lane from the path in the lane's form only (design.md 7・8 章).
func TestWebLanePageScript(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	b := e.browser()
	_, js, _ := b.do("GET", "/app.js", nil)
	set := regexp.MustCompile(`(?s)function setLane\(l\) \{.*?\n  \}`).Find(js)
	if set == nil || !bytes.Contains(set, []byte("picked.clear()")) {
		t.Errorf("setLane does not let go of what was chosen: %s", set)
	}
	if !bytes.Contains(js, []byte(`/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/`)) {
		t.Error("the page does not read the lane in its form")
	}
	if bytes.Contains(js, []byte("innerHTML")) || bytes.Contains(js, []byte("outerHTML")) {
		t.Error("app.js draws HTML from text")
	}
	show := regexp.MustCompile(`(?s)function showList\(push\) \{.*?\n  \}`).Find(js)
	if show == nil || !bytes.Contains(show, []byte("if (!shown(it)) picked.delete(it.id)")) {
		t.Errorf("the list keeps chosen what its filter hides: %s", show)
	}
	// the connecting page moves to /l/<lane> (the URL of web open --lane goes through it)
	_, cjs, _ := b.do("GET", "/connect.js", nil)
	safe := regexp.MustCompile(`const safePath = .*`).Find(cjs)
	if !bytes.Contains(safe, []byte(`/^\/l\/[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/`)) {
		t.Errorf("connect.js does not move to /l/<lane>: %s", safe)
	}
}
