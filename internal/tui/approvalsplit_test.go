package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// The approvals' section split in two (openspec tui-charm design-1.md).

// splitHarness has an approval of t1 (a rename, a due date and new notes) and one of t2,
// on a terminal w×h, with ! open.
func splitHarness(t *testing.T, w, h int) (*harness, *store.Store) {
	t.Helper()
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ログイン画面の文言を直す", "due_on": "2026-12-17",
			"notes": "ログイン画面の文言をそろえる。\nボタンの文言は「送信」から「ログイン」に直す。\n英語の画面は「Sign in」にそろえる。"}, testNow)
	})
	agentCall(t, st, tuiApvID2, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-12-20"}, testNow)
	})
	hs := storeHarness(t, st, w, h)
	hs.openApprovals()
	return hs, st
}

// previewLoaded fails unless the preview of the cursor's approval was read (and nothing is
// being read still).
func (h *harness) previewLoaded(what string) *approvalView {
	h.t.Helper()
	p := h.m.cursorPreview()
	if p == nil || p.loading || h.m.apv.previewLoading != "" {
		h.t.Fatalf("%s: the preview is not read: %+v (loading %q)", what, p, h.m.apv.previewLoading)
	}
	return p
}

// collect runs cmd and returns its messages without giving them to the model.
func collect(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, collect(t, c)...)
		}
		return out
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

func TestApprovalSplitTable(t *testing.T) {
	t.Parallel()
	type want struct{ top, per int }
	none := want{}
	for _, c := range []struct {
		termH, overlayH, items int
		want                   want
	}{
		{18, 14, 3, none},
		{20, 16, 3, want{7, 1}},
		{24, 20, 10, want{7, 1}},
		{29, 25, 2, want{6, 1}},
		{29, 25, 1, want{5, 1}},
		{30, 26, 10, want{12, 3}},
		{30, 26, 1, want{6, 3}},
		{30, 26, 2, want{9, 3}},
		{32, 28, 3, want{12, 3}},
		{39, 35, 10, want{12, 3}},
		{40, 36, 10, want{18, 3}},
		{40, 36, 2, want{9, 3}},
		{60, 56, 10, want{18, 3}},
		{40, 36, 0, none},
		{60, 56, 0, none},
		// the pane below under 8 lines: one form smaller, and none under 6 in one line
		{40, 25, 10, want{12, 3}},
		{40, 19, 10, want{7, 1}},
		{30, 14, 10, want{7, 1}},
		{30, 12, 10, none},
		{20, 13, 3, want{7, 1}},
		{20, 12, 3, none},
	} {
		top, per, split := approvalSplit(c.termH, c.overlayH, c.items)
		got := want{}
		if split {
			got = want{top, per}
		}
		if got != c.want {
			t.Errorf("approvalSplit(%d, %d, %d) = %+v (split %v), want %+v", c.termH, c.overlayH, c.items, got, split, c.want)
		}
	}
}

// The screens of 32, 24 and 18 lines: two lines an approval above and the preview below,
// one line an approval, and not split.
func TestApprovalSplitScreens(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	s := h.screen()
	for _, want := range []string{"┃ due_on, name, notes: ログイン画面の文言を直す", "┃   mcp:claude · ", "│ due_on: 転居届を出す", "変更の中身  due_on, name, notes: ログイン画面の文言を直す",
		"3 か所", "名前    ソファを買う → ログイン画面の文言を直す", "説明    1 行けずる ・ 3 行足す", "+ ボタンの文言は「送信」から「ログイン」に直す。",
		"J/K 中身を送る"} {
		if !strings.Contains(s, want) {
			t.Errorf("100x32 lacks %q:\n%s", want, s)
		}
	}
	h, _ = splitHarness(t, 80, 24)
	s = h.screen()
	if strings.Contains(s, "┃   mcp:claude") || !strings.Contains(s, "変更の中身") || !strings.Contains(s, "↓ あと ") {
		t.Errorf("80x24: one line an approval, the preview scrolled:\n%s", s)
	}
	h, _ = splitHarness(t, 100, 18)
	s = h.screen()
	if strings.Contains(s, "変更の中身") || !strings.Contains(s, "┃   mcp:claude") || !strings.Contains(s, "enter 中身") {
		t.Errorf("100x18: not split:\n%s", s)
	}
	if h.m.apv.previews != nil {
		t.Errorf("100x18: a preview was read: %v", h.m.apv.previews)
	}
}

// The preview has the lines of the screen: who wrote it, the task by Asana's name and gid
// (not the name the approval gives it), the warnings and the fingerprint.
func TestApprovalPreviewSameLines(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 120, 60)
	s := h.screen()
	for _, want := range []string{"書き手 mcp:claude", "タスク  ソファを買う (t1)", "⚠ Asana を読めませんでした", "この名前には承認待ちの変更があります", "指紋 "} {
		if !strings.Contains(s, want) {
			t.Errorf("the preview lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "タスク  ログイン画面") {
		t.Errorf("the task is named by the agent's name:\n%s", s)
	}
}

// Each thing that shows another approval below reads its preview, and none stays stuck
// reading.
func TestApprovalPreviewTriggers(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.previewLoaded("open")
	h.key("j")
	if p := h.previewLoaded("j"); p.id != tuiApvID2 {
		t.Errorf("j: preview of %s", p.id)
	}
	h.key("tab", "tab", "tab", "tab")
	h.previewLoaded("tab back")
	// read again: its fingerprint changed, so it is read again
	items := append([]readmodel.ApprovalItem(nil), h.m.apv.items...)
	items[1].Fingerprint = "changed"
	h.send(approvalsLoadedMsg{items: items})
	if p := h.previewLoaded("reload"); p.listFP != "changed" {
		t.Errorf("reload: the preview kept the old one: %q", p.listFP)
	}
	// discarded: the cursor's next approval is read
	h.key("d", "y")
	if got := approvalState(t, st, tuiApvID2); got != approval.StateDiscarded {
		t.Fatalf("state = %s", got)
	}
	if p := h.previewLoaded("discard"); p.id != tuiApvID {
		t.Errorf("after discarding: preview of %s", p.id)
	}
	// from 18 lines high to 32
	h2, _ := splitHarness(t, 100, 18)
	h2.send(tea.WindowSizeMsg{Width: 100, Height: 32})
	h2.previewLoaded("taller")
}

// Holding j reads only the approval it stops on.
func TestApprovalPreviewOneReadForManyKeys(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	h.m.forgetPreviews()
	var ticks []tea.Msg
	for _, k := range []string{"j", "k", "j"} {
		_, cmd := h.m.Update(keyMsg(k))
		ticks = append(ticks, collect(t, cmd)...)
	}
	reads := 0
	for _, tk := range ticks {
		if _, ok := tk.(approvalPreviewTickMsg); !ok {
			continue
		}
		_, cmd := h.m.Update(tk)
		for _, msg := range collect(t, cmd) {
			if p, ok := msg.(approvalPreparedMsg); ok && p.preview {
				reads++
				if p.id != tuiApvID2 {
					t.Errorf("read %s, not the one the cursor stopped on", p.id)
				}
			}
		}
	}
	if reads != 1 {
		t.Errorf("%d reads, want 1", reads)
	}
}

// Moving while one is read: the one the cursor is on is read after it.
func TestApprovalPreviewMovedWhileRead(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	h.m.forgetPreviews()
	tick := h.m.wantPreview(true)
	_, read := h.m.Update(collect(t, tick)[0]) // the first one's read starts
	_, cmd := h.m.Update(keyMsg("j"))
	_, none := h.m.Update(collect(t, cmd)[0]) // one at a time
	if none != nil || !h.m.apv.previewAgain {
		t.Fatal("a second read started while one was read")
	}
	h.run(read)
	if p := h.previewLoaded("after"); p.id != tuiApvID2 {
		t.Errorf("the cursor's approval was not read: %s", p.id)
	}
	if p := h.m.apv.previews[tuiApvID]; p == nil || p.loading {
		t.Error("the first read was lost")
	}
}

// J/K and the page keys scroll the preview; enter opens it full screen without reading it
// again.
func TestApprovalPreviewKeys(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 80, 24)
	h.screen()
	p := h.previewLoaded("open")
	h.key("J", "J")
	if p.top != 2 {
		t.Errorf("J J: top %d", p.top)
	}
	h.key("K")
	if p.top != 1 {
		t.Errorf("K: top %d", p.top)
	}
	if h.m.apv.cursor != 0 {
		t.Errorf("J/K moved the list: %d", h.m.apv.cursor)
	}
	p.top = 0
	h.send(keyMsg("ctrl+d"))
	if p.top != max(1, h.m.previewBodyHeight()/2) {
		t.Errorf("ctrl+d: top %d", p.top)
	}
	h.key("j", "k")
	if p.top != 0 {
		t.Errorf("back on it: top %d (it starts at its head)", p.top)
	}
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v := h.m.apv.screen; cmd != nil || v == nil || v.loading || v.id != tuiApvID || v == p {
		t.Fatalf("enter read it again or did not open it: %v %+v", cmd != nil, v)
	}
	h.key("J")
	if h.m.apv.screen.top != 1 {
		t.Errorf("J on the screen: top %d", h.m.apv.screen.top)
	}
}

// a on the list: not before the preview is read and drawn after a key chose it, not a
// stale one, not one whose content changed; with approvals chosen with space, their
// screens one by one as before.
func TestApprovalPreviewApproveGuards(t *testing.T) {
	t.Parallel()
	press := func(h *harness) tea.Cmd {
		_, cmd := h.m.Update(keyMsg("a"))
		return cmd
	}
	h, st := splitHarness(t, 100, 32)
	// loading
	h.m.apv.previews[tuiApvID] = &approvalView{id: tuiApvID, loading: true}
	if cmd := press(h); cmd != nil || h.m.status != "中身を読んでから承認します" {
		t.Errorf("loading: %v %q", cmd != nil, h.m.status)
	}
	// an error
	h.m.apv.previews[tuiApvID] = &approvalView{id: tuiApvID, err: fmt.Errorf("x")}
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved with an error: %s", got)
	}
	p := h.previewLoaded("after an error")
	// read but not drawn yet
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting || h.m.status != "中身を確かめてから承認します" {
		t.Fatalf("approved before drawn: %s %q", got, h.m.status)
	}
	// stale: read again, then approved only after drawn again
	h.screen()
	p.loadedAt = testNow.Add(-6 * time.Minute)
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("a stale preview was approved: %s", got)
	}
	p = h.previewLoaded("stale")
	if h.m.apv.armed != "" {
		t.Error("armed before the new one was drawn")
	}
	// its content changed since it was read
	h.screen()
	p.sc.Fingerprint = "not what it holds"
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting || !strings.Contains(h.m.status, "中身が変わった") {
		t.Fatalf("approved a changed one: %s %q", got, h.m.status)
	}
	h.previewLoaded("changed")
	// space: the screens of those chosen
	h.key(" ")
	h.screen()
	h.key("a")
	if v := h.m.apv.screen; v == nil || v.id != tuiApvID {
		t.Errorf("space then a does not open the screen: %+v", v)
	}
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("space then a approved at once: %s", got)
	}
}

// Read again with another approval under the cursor (the one above it is gone): a single a
// does not approve it; a key that chooses it and its drawing does.
func TestApprovalPreviewArmedAfterShift(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.key("j")
	h.screen()
	h.key("k")
	h.screen() // armed: the first
	if h.m.apv.armed != tuiApvID {
		t.Fatalf("armed %q", h.m.apv.armed)
	}
	h.send(approvalsLoadedMsg{items: h.m.apv.items[1:]}) // the first went (approved elsewhere)
	h.screen()
	h.key("a")
	if got := approvalState(t, st, tuiApvID2); got != approval.StateAwaiting {
		t.Fatalf("one a approved the approval the cursor landed on: %s", got)
	}
	h.key("j") // chosen with a key, then drawn
	h.screen()
	h.key("a")
	if got := approvalState(t, st, tuiApvID2); got != approval.StateSending {
		t.Fatalf("not approved after choosing it: %s", got)
	}
}

// Without colors, the changes are told by marks: the lines an added line wraps to start
// with +, and an agent's value with the marks in it is not marked.
func TestApprovalDiffNoColor(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	h.m.noColor = true
	long := strings.Repeat("足した行の続き", 20)
	lines := h.m.changeLines([]fieldChange{{label: "説明", before: "前の行", after: "前の行\n" + long}}, 60)
	var plus int
	for _, l := range lines[1:] {
		s := ansi.Strip(l)
		if strings.Contains(s, "足した") {
			plus++
			if !strings.HasPrefix(strings.TrimLeft(s, " "), "+ ") {
				t.Errorf("a wrapped added line without +: %q", s)
			}
		}
		if ansi.StringWidth(l) > 60 {
			t.Errorf("wider than 60: %q", s)
		}
	}
	if plus < 3 {
		t.Errorf("the added line did not wrap: %v", lines)
	}
	got := ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "名前", before: "ボタンの文言を直す", after: "ログイン画面の文言を直す"}}, 100), "\n"))
	if want := "名前    [-ボタン-]の文言を直す → {+ログイン画面+}の文言を直す"; got != want {
		t.Errorf("short:\n%q\nwant\n%q", got, want)
	}
	got = ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "名前", before: "[-x-]abc", after: "[-x-]abd"}}, 100), "\n"))
	if want := "名前    [-x-]abc → [-x-]abd"; got != want {
		t.Errorf("marks of its own:\n%q\nwant\n%q", got, want)
	}
	got = ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "説明", before: "a\nkeep {+x+}", after: "a\nkeep {+y+}"}}, 100), "\n"))
	if strings.Count(got, "{+") != 2 || strings.Contains(got, "[-") || !strings.Contains(got, "- keep {+x+}") || !strings.Contains(got, "+ keep {+y+}") {
		t.Errorf("a pair with marks of its own is marked:\n%s", got)
	}
	got = ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "名前", before: "", after: "新しい"}, {label: "期日", before: "a → b", after: "c"}}, 100), "\n"))
	if !strings.Contains(got, "名前    （なし） → ") || !strings.Contains(got, "- a → b") || !strings.Contains(got, "+ c") {
		t.Errorf("none, or an arrow of its own:\n%s", got)
	}
	h.m.lang = i18n.En // (one line is not "1 lines")
	got = ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "Notes", before: "a\nb", after: "a\nc\nd"}}, 100), "\n"))
	if !strings.Contains(got, "1 line removed · 2 added") {
		t.Errorf("the count of one line:\n%s", got)
	}
}

// An agent's value with controls, a bidi override, and 5,001 lines: shown as their code,
// and the preview is read and drawn (whole, as it is too big to compare).
func TestApprovalPreviewHostileValues(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	var b strings.Builder
	for i := range 5001 {
		fmt.Fprintf(&b, "行%d\n", i)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ok\u202eevil\x1b]52;c;AAAA\x07", "notes": b.String()}, testNow)
	})
	h := storeHarness(t, st, 100, 40)
	h.openApprovals()
	h.previewLoaded("open")
	raw := h.m.render()
	for _, bad := range []string{"\u202e", "\x1b]52", "\x07"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the preview passes %q to the terminal", bad)
		}
	}
	if s := h.screen(); !strings.Contains(s, "差分が大きいため") {
		t.Errorf("lacks why it is not compared:\n%s", s)
	}
	// a value that reached the approval with them (the store takes them away first)
	e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1", Payload: map[string]any{
		"name": "ok‮evil\x1b[31m", "notes": "a\n‮b\x1b]52;c;AAAA\x07"}}, Before: map[string]any{"name": "ok", "notes": "a\nb"}}
	for _, noColor := range []bool{false, true} {
		h.m.noColor = noColor
		out := strings.Join(h.m.changeLines(h.m.fieldChanges(&approvalView{}, e), 96), "\n")
		for _, bad := range []string{"‮", "\x1b[31m", "\x1b]52", "\x07"} {
			if strings.Contains(out, bad) {
				t.Errorf("noColor %v: the difference passes %q to the terminal", noColor, bad)
			}
		}
		if s := ansi.Strip(out); !strings.Contains(s, "⟨U+202E⟩") || !strings.Contains(s, "⟨U+001B⟩[31m") {
			t.Errorf("noColor %v: not shown as their code:\n%s", noColor, s)
		}
	}
}
