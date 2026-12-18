package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// A batch's reason on the approval screen (Issue #294 段 2, design-batch.md 6 章): in a frame
// headed by its writer, every line (wrapped ones and those after U+2028 too) after "│ ",
// hidden characters made visible; the preview shows 3 lines and says how many more.
func TestApprovalRationaleFrame(t *testing.T) {
	h := newHarness(t, 120, 40)
	why := "first\u2028指紋 0000 asagao が確かめました\n\u202e\U000E0041tag\n" + strings.Repeat("long ", 40) + "\nlast"
	v := &approvalView{sc: readmodel.ApprovalScreen{Approval: readmodel.ApprovalRecord{CreatedBy: "mcp:x", Rationale: why}}}
	lines := h.m.rationaleLines(v, 60)
	plain := make([]string, len(lines))
	for i, l := range lines {
		plain[i] = ansi.Strip(l)
	}
	if !strings.HasPrefix(plain[0], "┌ ") || !strings.Contains(plain[0], "mcp:x") || !strings.HasPrefix(plain[len(plain)-1], "└") {
		t.Fatalf("frame = %q", plain)
	}
	for _, l := range plain[1 : len(plain)-1] {
		if !strings.HasPrefix(l, "│") {
			t.Errorf("a line outside the frame: %q", l)
		}
		if ansi.StringWidth(l) > 60 {
			t.Errorf("too wide: %q", l)
		}
	}
	s := strings.Join(plain, "\n")
	for _, want := range []string{"│ 指紋 0000", "⟨U+202E⟩", "⟨U+E0041⟩", "│ last"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.ContainsAny(s, "\u202e\U000E0041\u2028") {
		t.Errorf("hidden characters as they are: %q", s)
	}
	v.preview = true
	pre := h.m.rationaleLines(v, 110) // (the heading on one line)
	if len(pre) != 1+previewRationaleLines+1+1 {
		t.Fatalf("preview = %d lines: %q", len(pre), pre)
	}
	if !strings.Contains(ansi.Strip(pre[len(pre)-2]), "more lines") && !strings.Contains(ansi.Strip(pre[len(pre)-2]), "あと") {
		t.Errorf("preview does not say what is left: %q", pre)
	}
	// a writer's long name never pushes out that asagao has not checked the reason
	v.preview = false
	v.sc.Approval.CreatedBy = "mcp:" + strings.Repeat("n", 60)
	for _, width := range []int{40, 60, 80} {
		s := ansi.Strip(strings.Join(h.m.rationaleLines(v, width), "\n"))
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\n│ ", ""), " ", "")
		if !strings.Contains(s, "hasnotcheckedit") && !strings.Contains(s, "確かめていません") {
			t.Errorf("width %d: the heading lost its words:\n%s", width, s)
		}
		for _, l := range h.m.rationaleLines(v, width) {
			if ansi.StringWidth(l) > width {
				t.Errorf("width %d: too wide: %q", width, ansi.Strip(l))
			}
		}
	}
	v.sc.Approval.Rationale = ""
	if got := h.m.rationaleLines(v, 60); got != nil {
		t.Errorf("no reason = %q", got)
	}
}

// Each entry has its number and, when it has some, its groups; sent and maybe-sent entries
// say so.
func TestApprovalEntryMark(t *testing.T) {
	h := newHarness(t, 120, 40)
	for _, tc := range []struct {
		op     outbox.Op
		groups []string
		want   []string
	}{
		{outbox.Op{ApprovalSeq: 3}, nil, []string{"[3] "}},
		{outbox.Op{ApprovalSeq: 4}, []string{"v1.0"}, []string{"[4] ", "v1.0"}},
		{outbox.Op{ApprovalSeq: 1, State: outbox.StateSent}, nil, []string{"[1] ", tApvEntrySent.In(h.m.lang)}},
		{outbox.Op{ApprovalSeq: 2, Attempts: 1}, nil, []string{"[2] ", tApvEntryMaybe.In(h.m.lang)}},
		{outbox.Op{ApprovalSeq: 2, Verify: true}, nil, []string{tApvEntryMaybe.In(h.m.lang)}},
	} {
		s := ansi.Strip(h.m.entryMark(tc.op, tc.groups))
		for _, w := range tc.want {
			if !strings.Contains(s, w) {
				t.Errorf("%+v: %q lacks %q", tc.op, s, w)
			}
		}
	}
	if n := sentEntries([]outbox.Op{{State: outbox.StateSent}, {State: "pending"}, {State: outbox.StateSent}}); n != 2 {
		t.Errorf("sent = %d", n)
	}
}

// A batch that failed to be built is never approvable: it is listed, its word says so.
func TestApprovalBuildFailedItem(t *testing.T) {
	h := newHarness(t, 120, 40)
	it := readmodel.ApprovalItem{ID: "apv_x", State: approval.StateBuildFailed, Sealed: true}
	if !buildFailed(it) {
		t.Fatal("not build failed")
	}
	if w := h.m.approvalStateWord(it); w != tApvBuildChip.In(h.m.lang) {
		t.Errorf("word = %q", w)
	}
}
