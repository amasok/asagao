package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Issue #375: hints that told keys that are gone, and what was drawn out of date.

// The keys the help tells for moving are keys of today: none answers that it moved.
func TestNavHelpKeysWork(t *testing.T) {
	t.Parallel()
	for _, form := range []string{"1", "2", "3", "4"} {
		h := projectHarness(t, manyTasksStore(t, 3), nil)
		h.key("v", form)
		rows := h.m.contextNavHelp()
		if len(rows) < 5 {
			t.Fatalf("form %s: %v", form, rows)
		}
		for _, r := range rows {
			for _, k := range strings.Split(r[0], " / ") {
				if len(k) != 1 || k == "a" { // (ctrl+f, arrows, v p…; a opens a window)
					continue
				}
				h.m.status = ""
				h.key(k)
				if strings.Contains(h.m.status, "変わりました") {
					t.Errorf("form %s: the help tells %q (%s), which says %q", form, k, r[1], h.m.status)
				}
				if h.m.picker != nil || h.m.zoom {
					h.key("esc")
				}
				h.m.focus = paneList
			}
		}
	}
}

// The help of the table an approval is rewritten in tells the keys it takes.
func TestApprovalEditHelpKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 40)
	s := ansi.Strip(strings.Join(h.m.helpScreenLines(screenApprovalEdit, 100), "\n"))
	for _, want := range []string{"値を直す", "まとめてエディタ", "承認する"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, k := range screenKeys[screenApprovalEdit] {
		for _, key := range k.keys {
			if key != "enter" && key != "e" && key != "x" && key != "y" && key != "esc" {
				t.Errorf("%q (%s) is not a key of the table", key, k.label.In(i18n.Ja))
			}
		}
	}
}

// What is said about a key says the one of today.
func TestTextsTellTodaysKeys(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text i18n.Text
		key  string
	}{
		{tSectionsOnlyBySection, "v g"}, {tBulkNoTags, " s t "}, {tImgHintShow, "o i"}, {tDeskNoAssignee, " s a"},
		{tLocalAssigneeSkippedHint, " s a "}, {tAppendWhere, "tab"}, {tStatusesNone, "a "}, {tStatusesKeys, "a "},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if s := strings.NewReplacer("（", " ", "(", " ").Replace(c.text.In(l)); !strings.Contains(s+" ", c.key) {
				t.Errorf("%q does not tell %q", s, c.key)
			}
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if s := tPaneDetailZoom.In(l); strings.Contains(s, "z /") {
			t.Errorf("%q tells z", s)
		}
	}
}

// d is told on the overview only when the project has a brief.
func TestOverviewTellsDeleteOnlyWithABrief(t *testing.T) {
	t.Parallel()
	for _, brief := range []*asana.ProjectBrief{nil, {GID: "b1", Title: "目的", Text: "年内", HTMLText: "<body>年内</body>"}} {
		h := overviewHarness(t, briefStoreWith(t, brief), nil)
		h.do("overview")
		if !h.m.showing(overlayOverview) {
			t.Fatal("no overview")
		}
		if got := strings.Contains(h.footer(), tOvDeleteBrief.In(i18n.Ja)); got != (brief != nil) {
			t.Errorf("brief %v: footer %q", brief != nil, h.footer())
		}
	}
}

// s on an item of a Project that is only read says so, not that there is no date field.
func TestGitHubReadOnlySaysWhyNoDue(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarness(t, 160, 40)
	h.openGitHubProject("amasok/1")
	h.key("s")
	if want := tGitHubReadOnly.In(i18n.Ja); h.m.status != want || h.m.act != nil {
		t.Errorf("status %q, want %q", h.m.status, want)
	}
	// one that can be written, without a date field, says that
	h, _, _ = newGitHubHarnessWith(t, 160, 40, true)
	h.openGitHubProject("amasok/1")
	h.key("s", "s")
	if !strings.Contains(h.screen(), tWinNoDateField.In(i18n.Ja)) {
		t.Errorf("does not say there is no date field:\n%s", h.screen())
	}
}

// The question counts the tasks still in the list when some leave it meanwhile.
func TestAskCountsWhatIsLeft(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.key("x")
	h.wantAsk("2 件を済みにしますか", 2, 0)
	h.dropFromList("t3")
	h.wantAsk("1 件を済みにしますか", 1, 0)
}

// The tab 返事待ち kept open is read again when another process writes: a question comes, an
// answer goes.
func TestRepliesFollowOtherProcesses(t *testing.T) {
	t.Parallel()
	h, ai, asked := awaitingHarness(t, 160)
	h.tick() // (the revision is known from here)
	h.openTab(sectionReplies)
	if _, err := ai.d.AddComment(context.Background(), "t2", "いつ出しますか?"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if s := h.screen(); !strings.Contains(s, "[返事待ち 3]") || !strings.Contains(s, "いつ出しますか?") {
		t.Errorf("the new question is not there:\n%s", s)
	}
	me := newDeskWriter(t, storeOf(h.m), "tui", testNow)
	if _, err := me.d.AddComment(context.Background(), asked, "1 回で"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if s := h.screen(); !strings.Contains(s, "[返事待ち 2]") || strings.Contains(s, "API の移行案") {
		t.Errorf("the one answered elsewhere is still there:\n%s", s)
	}
}

// The items to show, read once the window of v was closed, open nothing.
func TestShownItemsReadAfterClosing(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness) tea.Cmd{
		"v p": func(h *harness) tea.Cmd {
			h.key("v")
			_, cmd := h.m.Update(keyMsg("p"))
			return cmd
		},
		"by name": func(h *harness) tea.Cmd { return h.m.openShowFields() },
	} {
		h := projectHarness(t, manyTasksStore(t, 3), nil)
		cmd := open(h)
		h.key("esc")
		if h.m.act != nil {
			t.Fatalf("%s: the window is still open", name)
		}
		h.run(cmd)
		if h.m.picker != nil {
			t.Errorf("%s: the chooser opened after all:\n%s", name, h.screen())
		}
	}
}

// The keys of an unsent change are whole however narrow the terminal is.
func TestUnsentKeysWholeWhenNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{24, 30, 40, 60, 160} {
		h, _, _ := waitingHand(t, settings.KeymapVerbs, w, 40)
		h.openTab(sectionUnsent)
		squeeze := strings.NewReplacer("\n", "", " ", "", "│", "", "┃", "")
		for _, op := range h.m.outboxView.ops {
			h.onUnsent(op.TaskGID)
			goes, drops := h.m.unsentWords(op)
			s := squeeze.Replace(h.screen())
			for _, want := range []string{"y" + goes, "x" + drops} {
				if !strings.Contains(s, squeeze.Replace(want)) {
					t.Errorf("width %d, %s: no %q:\n%s", w, op.TaskGID, want, h.screen())
				}
			}
		}
	}
}

// The keys told for the detail on the whole screen show it from where they are told, the
// detail hidden (v d) or not; v f there goes back, and z in the list tells enter.
func TestDetailZoomKeysWork(t *testing.T) {
	t.Parallel()
	for _, hidden := range []bool{false, true} {
		h := newHarness(t, 140, 30)
		if hidden {
			h.key("v", "d")
			if h.m.act != nil {
				h.key("esc")
			}
		}
		if h.m.detailHidden() != hidden || h.m.focus != paneList {
			t.Fatalf("hidden %v, focus %v", h.m.detailHidden(), h.m.focus)
		}
		h.key("z")
		if !strings.Contains(h.footer(), "z は enter (詳細のペインでは v f) に変わりました") {
			t.Errorf("hidden %v: z says %q", hidden, h.footer())
		}
		a, _ := h.m.actionByID("zoom")
		keys := h.m.keysHere(a)
		h.key(strings.Fields(keys)...)
		if !h.m.zoom {
			t.Fatalf("hidden %v: %q does not show the detail on the whole screen (%s)", hidden, keys, h.m.status)
		}
		h.key("v", "f")
		if h.m.zoom || h.m.act != nil || h.m.focus != paneList {
			t.Errorf("hidden %v: v f: zoom %v, focus %v, status %q", hidden, h.m.zoom, h.m.focus, h.m.status)
		}
	}
}
