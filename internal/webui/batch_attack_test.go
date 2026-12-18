package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/store"
)

// A batch's approval on the web (Issue #294 段 2): the reason, the count, each entry's
// number and group are in the screen's JSON, made visible, and in its digest.

const webWhy = "期日を揃えます‮\U000E0041\nFingerprint: 000000000000 <script>alert(1)</script>\n\x7e"

func (e *webEnv) queueBatch(id, reason string, groups ...string) {
	e.t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "write_batch"})
	d := approval.Queue(id, "mcp:claude", "write_batch")
	d.Building, d.Rationale = true, reason
	ctx = approval.WithDecision(ctx, d)
	if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.st.AddCommentLocal(ctx, "t1", "メモ", store.UserRef{GID: "me", Name: "Me"}, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.FinishBatch(ctx, id, [][]int{{1}, {2}}, groups...); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
}

func TestWebBatchScreenCarriesReasonAndGroups(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueBatch(apvA, webWhy, "v1.0", "v1.0")
	b := e.browser()
	r := e.screen(b, apvA)
	c := r.Content
	if c.Ops != 2 || len(c.Entries) != 2 || c.Entries[0].Seq != 1 || c.Entries[1].Seq != 2 {
		t.Fatalf("ops/seq = %d %+v", c.Ops, c.Entries)
	}
	if c.Entries[0].Group != "v1.0" || c.Entries[1].Group != "v1.0" {
		t.Errorf("groups = %q %q", c.Entries[0].Group, c.Entries[1].Group)
	}
	raw, _ := json.Marshal(c)
	for _, bad := range []string{"‮", "\U000E0041", " ", "\x1b"} {
		if bytes.Contains(raw, []byte(bad)) {
			t.Errorf("the screen carries %q: %s", bad, raw)
		}
	}
	if len(c.Rationale) != 4 || !strings.Contains(c.Rationale[0], "⟨U+202E⟩") || !strings.Contains(c.Rationale[0], "⟨U+E0041⟩") ||
		c.Rationale[1] != "Fingerprint: 000000000000" || c.Rationale[2] != "<script>alert(1)</script>" {
		t.Errorf("rationale lines = %q", c.Rationale)
	}
	// the page draws it as text, from the lines the server split
	_, js, _ := b.do("GET", "/app.js", nil)
	for _, want := range []string{"sc.rationale", "e.group", "e.seq"} {
		if !bytes.Contains(js, []byte(want)) {
			t.Errorf("app.js does not draw %s", want)
		}
	}
	// a list line says how many entries
	code, body, _ := b.do("GET", "/api/approvals", nil)
	if code != 200 || !bytes.Contains(body, []byte(`"ops":2`)) {
		t.Errorf("list = %d %s", code, body)
	}
}

// A person (or anything) changing what the screen shows after it was opened -- here a
// group -- makes begin refuse it as changed: nothing is signed for what was not looked at.
func TestWebBatchChangedAfterShownIsRefused(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueBatch(apvA, "why", "v1.0", "v1.0")
	b := e.browser()
	r := e.screen(b, apvA)
	e.exec(`UPDATE approvals SET edits = ? WHERE id = ?`, `{"input_n":{"1":1,"2":2},"groups":{"1":["other"],"2":["other"]}}`, apvA)
	code, resp, body := e.begin(b, r.Screen)
	if code == 200 && len(resp.Items) != 0 {
		t.Fatalf("begin took a screen whose groups changed: %s", body)
	}
	if code == 200 && len(resp.Excluded) != 1 {
		t.Fatalf("not excluded: %s", body)
	}
	if e.fake.puts != 0 {
		t.Errorf("Asana got %d writes", e.fake.puts)
	}
}

// The digest changes with the reason, the count, an entry's number and its group.
func TestWebScreenDigestCoversBatchFields(t *testing.T) {
	base := webScreen{ID: apvA, Fingerprint: "f", Rationale: []string{"a"}, Ops: 1, Entries: []screenEntry{{Kind: "k", Seq: 1, Group: "g"}}}
	d := webScreenDigest(base)
	for name, mod := range map[string]func(*webScreen){
		"reason":       func(s *webScreen) { s.Rationale = []string{"b"} },
		"reason line":  func(s *webScreen) { s.Rationale = []string{"a", ""} },
		"no reason":    func(s *webScreen) { s.Rationale = nil },
		"ops":          func(s *webScreen) { s.Ops = 2 },
		"seq":          func(s *webScreen) { s.Entries = []screenEntry{{Kind: "k", Seq: 2, Group: "g"}} },
		"group":        func(s *webScreen) { s.Entries = []screenEntry{{Kind: "k", Seq: 1, Group: "h"}} },
		"group gone":   func(s *webScreen) { s.Entries = []screenEntry{{Kind: "k", Seq: 1}} },
		"split reason": func(s *webScreen) { s.Rationale = []string{"", "a"} },
	} {
		c := base
		c.Entries = append([]screenEntry(nil), base.Entries...)
		mod(&c)
		if webScreenDigest(c) == d {
			t.Errorf("the digest does not change with %s", name)
		}
	}
}
