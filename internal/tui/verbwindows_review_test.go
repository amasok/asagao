package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// What the review of the verbs' second stage found (Issue #326).

// A question that cannot be read whole is not asked: only the names give way.
func TestVerbQuestionReadable(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 160} {
		for ht := 8; ht <= 24; ht++ {
			at := fmt.Sprintf("%dx%d", w, ht)
			h := verbsOver(t, verbStore(t), Deps{})
			h.markThree()
			h.send(tea.WindowSizeMsg{Width: w, Height: ht})
			h.key("d")
			if h.m.confirming() == nil {
				if ht >= 20 || !strings.Contains(h.m.status, "低すぎ") {
					t.Errorf("%s: d does not ask: %q", at, h.m.status)
				}
			} else if s := h.screen(); !strings.Contains(s, "サブタスク") || !strings.Contains(s, "Asana の") {
				t.Errorf("%s: d asks without what goes and where\n%s", at, s)
			}

			h = verbsOver(t, verbStore(t), Deps{})
			h.openTask("API の移行案")
			h.send(tea.WindowSizeMsg{Width: w, Height: ht})
			h.key("m", "u", "enter")
			if h.m.confirming() == nil {
				if ht >= 24 {
					t.Errorf("%s: m u does not ask: %q", at, h.m.status)
				}
			} else if s := h.screen(); !strings.Contains(s, "サブタスク 3") || !strings.Contains(s, "残るもの") {
				t.Errorf("%s: m u asks without what is sent\n%s", at, s)
			}
		}
	}
}

// On a terminal of the usual size every question of the verbs is asked.
func TestVerbQuestionsAtUsualSize(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for what, open := range map[string]func(h *harness){
			"send a task":   func(h *harness) { h.openTask("API の移行案"); h.key("m", "u", "enter") },
			"copy to local": func(h *harness) { h.key("m", "l") },
			"send a project": func(h *harness) { // (with every line it can have; it is read online)
				c := deskChoice{local: "p", localName: strings.Repeat("長い名前", 20), links: 3, linksFound: 2, includeLinks: true,
					sendDeps: app.DeskSendDeps{Assignee: app.AssigneeNotSent, DependenciesSent: make([]app.DeskPreviewDep, 1), DependenciesKept: make([]app.DeskPreviewDep, 1)}}
				h.send(deskTeamsMsg{c: c, team: readmodel.TeamView{GID: "t", Name: "開発"}, tasks: 9, comments: 5})
			},
			"complete":   func(h *harness) { h.markThree(); h.key("x") },
			"delete":     func(h *harness) { h.markThree(); h.key("d") },
			"delete one": func(h *harness) { h.key("d") },
		} {
			h := verbsOn(t, verbStore(t), lang, settings.KeymapVerbs, 80, 24, Deps{Now: (&clock{at: boardNow}).now})
			open(h)
			if h.m.confirming() == nil {
				t.Errorf("%s (%v) is not asked: %q\n%s", what, lang, h.m.status, h.screen())
			}
		}
	}
}

// A question open is taken back when the terminal gets too low for it.
func TestVerbQuestionShrunk(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"x", "d"} {
		h := verbsOver(t, verbStore(t), Deps{})
		h.markThree()
		h.key(k)
		if h.m.confirming() == nil {
			t.Fatalf("%s does not ask", k)
		}
		h.send(tea.WindowSizeMsg{Width: 40, Height: 5})
		if h.m.confirming() != nil || !strings.Contains(h.m.status, "低すぎ") {
			t.Errorf("%s: still asks at 40x5 (%q)", k, h.m.status)
		}
		h.key("down", "enter", "enter")
		h.wantQueued(k + " after the terminal shrank")
	}
}

// What a row reads for its chooser opens nothing once the window is closed.
func TestVerbChooserAfterEsc(t *testing.T) {
	t.Parallel()
	for _, keys := range [][2]string{{"m", "p"}, {"s", "a"}, {"s", "t"}, {"s", "w"}, {"m", "o"}} {
		h := verbsOver(t, verbStore(t), Deps{})
		if keys == [2]string{"m", "p"} {
			h.openTask("テストを足す")
			h.markRows(h.gidOf("テストを足す"), h.gidOf("文書を直す"))
		}
		h.key(keys[0])
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: rune(keys[1][0]), Text: keys[1]})
		late := cmd != nil && h.m.picker == nil && h.m.act != nil
		h.key("esc")
		if late {
			h.key("esc")
			h.run(cmd)
		} else if keys[0] == "m" && keys[1] == "p" {
			t.Fatal("m p reads nothing")
		}
		if late && (h.m.picker != nil || h.m.act != nil) {
			t.Errorf("%v: a chooser opens after esc", keys)
		}
	}
	// still open: it asks about both
	h := verbsOver(t, verbStore(t), Deps{})
	h.openTask("テストを足す")
	h.markRows(h.gidOf("テストを足す"), h.gidOf("文書を直す"))
	h.key("m", "p")
	h.choose("⌂ ブログ下書き")
	if h.m.bulkAsk == nil || len(h.m.bulkAsk.tasks) != 2 {
		t.Errorf("m p on two marked does not ask: %q", h.m.status)
	}
}

// A task listed twice (by itself and opened under its parent) is one marked task.
func TestVerbMarkedTwiceListed(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	en := asana.Task{GID: "en", Name: "英語の画面", Parent: &asana.Ref{GID: "login"}, CreatedAt: boardNow, ModifiedAt: boardNow,
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "web", Name: "Web サイト改修"}, Section: &asana.Ref{GID: "doing"}}}}
	if err := st.UpsertTasks(context.Background(), []asana.Task{en}); err != nil {
		t.Fatal(err)
	}
	h := verbsOver(t, st, Deps{})
	h.m.list.expanded = map[string]bool{"login": true}
	h.run(h.m.loadList())
	h.wantRows("en", 2)
	h.key("[") // (the section of login)
	seen := map[string]int{}
	for _, task := range h.m.headingTasks() {
		seen[task.GID]++
	}
	if seen["en"] != 1 {
		t.Errorf("the heading's tasks: %v", seen)
	}
	h.markRows("en")
	if n := len(h.m.markedTasks()); n != 1 {
		t.Errorf("%d marked tasks", n)
	}
	h.key("d")
	h.answerDelete()
	h.wantQueued("d on one listed twice", "delete_task en")
}

func (h *harness) wantRows(gid string, want int) {
	h.t.Helper()
	n := 0
	for _, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == gid {
			n++
		}
	}
	if n != want {
		h.t.Fatalf("%d rows of %s, want %d", n, gid, want)
	}
}

// A reference that is also open under its parent never becomes Asana's delete when another
// process takes it off.
func TestVerbDeleteReferenceAlsoOpened(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	h := verbsOver(t, st, Deps{})
	me := newDeskWriter(t, st, desk.ByCLI, boardNow)
	h.openDeskProject("ブログ下書き")
	project := h.m.currentScope().project
	if _, err := me.d.LinkTasks(context.Background(), []string{"login", "en"}, project, ""); err != nil {
		t.Fatal(err)
	}
	h.m.list.expanded = map[string]bool{"login": true}
	h.run(h.m.loadList())
	h.wantRows("en", 2)
	h.markRows("en")
	if _, _, err := me.d.UnlinkTasks(context.Background(), []string{"en"}, project); err != nil {
		t.Fatal(err)
	}
	h.key("d")
	if h.m.picker != nil {
		t.Errorf("asks to delete it: %q", h.m.picker.body)
		h.answerDelete()
	}
	h.wantQueued("d on a reference taken off")
}

// A name with a newline or an escape does not break the frame of the windows and what they
// open.
func TestVerbWindowsFrameHostile(t *testing.T) {
	t.Parallel()
	st, ctx := verbStore(t), context.Background()
	bad := "あ\x1b[31m\n\x07い\r\t\v\u2028う"
	hostileNames(t, st, bad)
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "tag1", Name: bad, Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	for _, keys := range [][]string{{"s"}, {"s", "m"}, {"s", "a"}, {"s", "t"}, {"s", "w"}, {"m"}, {"m", "m"}, {"o"}} {
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
		h.key(keys...)
		if h.m.act == nil && h.m.picker == nil {
			t.Errorf("%v opens nothing: %q", keys, h.m.status)
			continue
		}
		var box string
		high := h.m.bodyHeight()
		blank := strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", 160)+"\n", high), "\n")
		if h.m.picker != nil {
			box = h.m.renderPickerOver(blank, h.m.windowSize(actWidth, high), high)
		} else {
			box = h.m.renderAct(blank, high)
		}
		if strings.Contains(box, "\x07") {
			t.Errorf("%v: a control character", keys)
		}
		for _, line := range strings.Split(ansi.Strip(box), "\n") {
			s := strings.TrimSpace(line)
			if s != "" && !slices.ContainsFunc([]string{"│", "╯", "╮", "┘", "┐"}, func(e string) bool { return strings.HasSuffix(s, e) }) {
				t.Errorf("%v: the frame is broken: %q", keys, line)
			}
		}
	}
}

// A verb that needs a task says so on a heading.
func TestVerbOnHeadingSaysWhy(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"s", "c", "o"} { // (@ asks about the project: askverbs_test.go)
		h := verbsOver(t, verbStore(t), Deps{})
		h.key("[")
		h.m.status = ""
		h.key(k)
		if h.m.status != "このキーはタスクの上で使います" {
			t.Errorf("%s on a heading: %q", k, h.m.status)
		}
	}
}
