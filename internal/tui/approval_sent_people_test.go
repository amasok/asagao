package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/charmbracelet/x/ansi"
)

// The screen of an approval sent names the assignee by the cached name with the gid, as
// the screen before approving does, for the value approved and the one read back; a gid
// the cache does not have stays a gid, and the other fields are as they were (#443).
func TestApprovalSentNamesPeople(t *testing.T) {
	h := newHarness(t, 120, 40)
	v := &approvalView{
		kind:   apvDone,
		people: map[string]string{"1200000000000001": "佐藤 花子", "w1": "わが家"},
		results: []readmodel.ApprovalResult{
			{Seq: 1, After: map[string]any{"assignee": "1200000000000001", "due_on": "2026-12-24"},
				Readback: map[string]any{"assignee": "1200000000000001", "due_on": "2026-12-24"}},
			{Seq: 2, After: map[string]any{"assignee": "1200000000000001", "workspace": "w1"},
				Readback: map[string]any{"assignee": "1200000000000009", "workspace": "w1"}, Mismatch: true},
			{Seq: 3, After: map[string]any{"assignee": nil}, Readback: map[string]any{"assignee": nil}},
			{Seq: 4, After: map[string]any{"assignee": "1200000000000001"}},
		},
	}
	s := ansi.Strip(strings.Join(h.m.sentLines(v, 100), "\n"))
	for _, want := range []string{
		"  後: 佐藤 花子 (1200000000000001)\n  読み直した値: 佐藤 花子 (1200000000000001)",
		"  読み直した値: 1200000000000009\n", // not cached: the gid alone
		"  後: わが家 (w1)\n  読み直した値: わが家 (w1)",
		"  後: 2026-12-24\n  読み直した値: 2026-12-24",
		"  後: （なし）\n  読み直した値: （なし）",
		"  後: 佐藤 花子 (1200000000000001)\n  読み直した値: （なし）", // not read back
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "後: 1200000000000001") {
		t.Errorf("the assignee approved is shown by gid alone:\n%s", s)
	}
}

// The screen and the row of an approval sent name what it changed as the screen before
// approving does, and a value of several lines is under its head, each line further in.
func TestApprovalSentWords(t *testing.T) {
	h := newHarness(t, 120, 40)
	rec := readmodel.ApprovalRecord{Summary: "notes: トップページの文言"}
	long := strings.Repeat("長い一行の説明です。", 8)
	v := &approvalView{kind: apvDone, sc: readmodel.ApprovalScreen{Approval: rec}, results: []readmodel.ApprovalResult{
		{Seq: 1, After: map[string]any{"notes": "一行目\n二行目\n\n四行目"}, Readback: map[string]any{"notes": "一行目\n二行目"}, Mismatch: true},
		{Seq: 2, After: map[string]any{"notes": long}, Readback: map[string]any{"notes": "短い"}},
	}}
	lines := h.m.sentLines(v, 60)
	s := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(s, "\n説明: トップページの文言\n") || strings.Contains(s, "notes") {
		t.Errorf("the summary is in asagao's own words:\n%s", s)
	}
	for _, want := range []string{"  後:\n    一行目\n    二行目\n    \n    四行目\n  読み直した値:\n    一行目\n    二行目\n", "  後:\n    長い一行", "  読み直した値: 短い"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 60 {
			t.Errorf("wider than the pane: %q", l)
		}
		if p := ansi.Strip(l); strings.Contains(p, "行目") && !strings.HasPrefix(p, "    ") {
			t.Errorf("not further in: %q", p)
		}
	}
	if got := h.m.approvalName(readmodel.ApprovalItem{Summary: "add_comment: ログイン"}); got != "コメントを足す: ログイン" {
		t.Errorf("the row says %q", got)
	}
}

// The names read for the screen of an approval sent include the one read back, which may
// be another than any the entries name (Asana, or someone, changed it after it was sent).
func TestApprovalSentNamesReadBackPerson(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertUsers(ctx, []model.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Carol"}}); err != nil {
		t.Fatal(err)
	}
	h := storeHarness(t, st, 140, 40)
	sc := readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{{
		Op: outbox.Op{Kind: outbox.KindUpdateTask, ApprovalSeq: 1, TaskGID: "t1", Payload: map[string]any{"assignee": "u2"}}}}}
	results := []readmodel.ApprovalResult{{Seq: 1, After: map[string]any{"assignee": "u2"}, Readback: map[string]any{"assignee": "u3"}, Mismatch: true}}
	v := &approvalView{kind: apvDone, sc: sc, results: results, people: h.m.approvals().SentNames(ctx, sc, results)}
	s := ansi.Strip(strings.Join(h.m.sentLines(v, 100), "\n"))
	if want := "  後: Partner (u2)\n  読み直した値: Carol (u3)"; !strings.Contains(s, want) {
		t.Errorf("the screen lacks %q:\n%s", want, s)
	}
}

// A name with control characters or line breaks stays on one line and visible on the
// screen of an approval sent.
func TestApprovalSentPeopleNamesStayOneLine(t *testing.T) {
	h := newHarness(t, 120, 40)
	v := &approvalView{kind: apvDone, people: map[string]string{"u1": "a\nb\x1b[31m"},
		results: []readmodel.ApprovalResult{{Seq: 1, After: map[string]any{"assignee": "u1"}, Readback: map[string]any{"assignee": "u1"}}}}
	lines := h.m.sentLines(v, 100)
	s := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(s, "  後: a⏎b") || strings.Contains(s, "a\nb") || strings.Contains(strings.Join(lines, ""), "\x1b[31m") {
		t.Errorf("the name's line break is not shown as ⏎, or its escape is kept:\n%q", lines)
	}
}

// The warning that Asana's value changed after the entry was queued names the assignee by
// name too, on both sides (the base is in the names read for the screen).
func TestApprovalChangedSinceQueuedNamesPeople(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertUsers(ctx, []model.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Carol"}}); err != nil {
		t.Fatal(err)
	}
	h := storeHarness(t, st, 140, 40)
	e := readmodel.ApprovalEntry{
		Op: outbox.Op{Kind: outbox.KindUpdateTask, ApprovalSeq: 1, TaskGID: "t1",
			Payload: map[string]any{"assignee": "me", "due_on": "2026-12-24"},
			Base:    map[string]any{"assignee": "u2", "due_on": "2026-11-20"}},
		Before:     map[string]any{"assignee": "u3", "due_on": "2026-11-21"},
		BeforeRead: true,
	}
	sc := readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{e}}
	v := &approvalView{sc: sc, people: h.m.approvals().Names(ctx, sc)}
	got := ansi.Strip(strings.Join(h.m.changedSinceQueued(v, e), "\n"))
	for _, want := range []string{"(担当者: Partner (u2) → Carol (u3))", "(期日: 2026-11-20 → 2026-11-21)"} {
		if !strings.Contains(got, want) {
			t.Errorf("the warning lacks %q:\n%s", want, got)
		}
	}
	// the one the base cleared, or the cache does not have: as before
	e.Op.Base["assignee"], e.Before["assignee"] = nil, "u9"
	got = ansi.Strip(strings.Join(h.m.changedSinceQueued(v, e), "\n"))
	if !strings.Contains(got, "(担当者: （なし） → u9)") {
		t.Errorf("no assignee and one not cached are not shown as before:\n%s", got)
	}
}
