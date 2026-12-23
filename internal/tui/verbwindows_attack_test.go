package tui

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the windows of the verbs' second stage (Issue #326): another writer while
// something is open, answers too early, a screen too low, hostile names, rebound keys.

func (h *harness) reload() {
	h.t.Helper()
	h.run(h.m.loadScopes())
	h.run(h.m.loadList())
}

// A local task sent to Asana by another writer while a window or a question about it is
// open: the answer changes and deletes nothing of what is being sent.
func TestAttackSentWhileAsking(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		marked       bool
		open, answer []string
	}{
		"s s":           {open: []string{"s", "s"}, answer: []string{"down", "enter"}},
		"s a":           {open: []string{"s", "a"}, answer: []string{"down", "enter"}},
		"m m":           {open: []string{"m", "m"}, answer: []string{"down", "enter"}},
		"d":             {open: []string{"d"}, answer: []string{"down", "enter"}},
		"marked x":      {marked: true, open: []string{"x"}, answer: []string{"enter"}},
		"marked s":      {marked: true, open: []string{"s", "s", "down", "enter"}, answer: []string{"enter"}},
		"marked d":      {marked: true, open: []string{"d"}, answer: []string{"down", "enter"}},
		"marked d seen": {marked: true, open: []string{"d"}, answer: []string{"down", "enter"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := verbStore(t)
			h := verbsOver(t, st, Deps{})
			h.openTask("テストを足す")
			a, b := h.gidOf("テストを足す"), h.gidOf("文書を直す")
			if c.marked {
				h.markRows(a, b)
			}
			h.key(c.open...)
			other := newDeskWriter(t, st, desk.ByCLI, boardNow)
			if _, err := other.d.Send(context.Background(), app.DeskSendInput{GID: a, Project: "web"}, nil); err != nil {
				t.Fatal(err)
			}
			before := h.queued()
			if name == "marked d seen" {
				h.reload()
			}
			h.key(c.answer...)
			for _, q := range h.queued() {
				if !slices.Contains(before, q) && strings.Contains(q, a) {
					t.Errorf("queued %q after the send; status %q", q, h.m.status)
				}
			}
			if !h.deskHas(a) {
				t.Errorf("the task being sent is deleted; status %q", h.m.status)
			}
		})
	}
}

// A subtask added while the question is open: the delete, which would take more, is not
// made (Asana's and a local one).
func TestAttackSubtaskAddedWhileAskingDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := verbStore(t)
	h := verbsOver(t, st, Deps{})
	h.markRows("top", "form")
	h.key("d")
	sub := asana.Task{GID: "late", Name: "あとから足した", Parent: &asana.Ref{GID: "top"}, CreatedAt: boardNow, ModifiedAt: boardNow}
	if err := st.UpsertTasks(ctx, []asana.Task{sub}); err != nil {
		t.Fatal(err)
	}
	h.answerDelete()
	h.wantQueued("Asana", "delete_task form")

	st = verbStore(t)
	h = verbsOver(t, st, Deps{})
	h.openTask("テストを足す")
	a, b := h.gidOf("テストを足す"), h.gidOf("文書を直す")
	h.markRows(a, b)
	h.key("d")
	newDeskWriter(t, st, desk.ByCLI, boardNow).task(desk.NewTask{ParentGID: a, Name: "あとから足した"})
	h.answerDelete()
	if !h.deskHas(a) {
		t.Error("deleted with a subtask that was not asked about")
	}
	if h.deskHas(b) {
		t.Error("the other one is not deleted")
	}
	if !h.m.list.marked[a] {
		t.Errorf("the mark of what was not deleted is gone: %v", h.m.list.marked)
	}
}

// The m and o windows of a local project in the sidebar: when the project goes away while
// open, their keys never act on another one.
func TestAttackSidebarWindowKeepsItsProject(t *testing.T) {
	t.Parallel()
	for _, keys := range [][2]string{{"m", "u"}, {"o", "g"}} {
		st := verbStore(t)
		f := &fakeCopy{name: "pbcopy"}
		h := verbsOver(t, st, Deps{CopyText: f.copy})
		h.openDeskProject("作業メモ")
		h.m.focus = paneSidebar
		gone := h.m.currentScope().project
		h.key(keys[0])
		if h.m.act == nil {
			t.Fatalf("%s: no window; status %q", keys[0], h.m.status)
		}
		if _, err := newDeskWriter(t, st, desk.ByCLI, boardNow).d.DeleteProject(context.Background(), gone); err != nil {
			t.Fatal(err)
		}
		h.reload()
		if h.m.act != nil || h.m.status != tWinProjectGone.In(i18n.Ja) {
			t.Errorf("%s: its window is still open; status %q", keys[0], h.m.status)
		}
		h.key(keys[1])
		if len(f.got) > 0 || h.m.picker != nil {
			t.Errorf("%s %s: acted on another project: copied %q, chooser %v", keys[0], keys[1], f.got, h.m.picker != nil)
		}
		h.wantQueued(keys[0] + " " + keys[1])
	}
}

// Every confirmation drops an answer given in its first 0.4 seconds.
func TestAttackConfirmationsSettle(t *testing.T) {
	t.Parallel()
	ids := func(h *harness) []string {
		out := h.queued()
		for _, r := range h.m.list.all {
			if r.task != nil {
				out = append(out, r.task.GID)
			}
		}
		return out
	}
	cases := map[string]struct {
		setup func(h *harness)
		open  []string
		pick  int // the cursor to put on the answer that does it (0: enter does)
	}{
		"marked x":  {setup: (*harness).markThree, open: []string{"x"}},
		"marked s":  {setup: (*harness).markThree, open: []string{"s", "s", "down", "enter"}},
		"marked d":  {setup: (*harness).markThree, open: []string{"d"}, pick: 1},
		"heading x": {setup: func(h *harness) { h.key("[") }, open: []string{"x"}},
		"local d":   {setup: func(h *harness) { h.openTask("テストを足す") }, open: []string{"d"}, pick: 1},
		"send":      {setup: func(h *harness) { h.openTask("API の移行案") }, open: []string{"m", "u", "enter"}, pick: 1},
		"sidebar d": {setup: func(h *harness) { h.openDeskProject("ブログ下書き"); h.m.focus = paneSidebar }, open: []string{"d"}, pick: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			now := boardNow
			h := verbsOver(t, verbStore(t), Deps{Now: func() time.Time { return now }})
			c.setup(h)
			now = now.Add(time.Second)
			before := ids(h)
			scopes := len(h.m.scopes)
			h.key(c.open...)
			asked := h.m.confirming()
			if asked == nil {
				t.Fatalf("nothing asked; status %q\n%s", h.m.status, h.screen())
			}
			if c.pick > 0 {
				h.m.picker.cursor = c.pick
			}
			now = now.Add(399 * time.Millisecond)
			h.key("enter", "y", "Y")
			h.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			if h.m.confirming() != asked {
				t.Errorf("answered before 0.4 s; status %q", h.m.status)
			}
			if got := ids(h); !slices.Equal(got, before) || len(h.m.scopes) != scopes {
				t.Errorf("changed before 0.4 s: %v -> %v", before, got)
			}
		})
	}
}

// At no size is a confirmation that was opened answerable while nothing of its question is
// on the screen: it is dropped, or the question's title shows.
func TestAttackConfirmationsOnSmallScreens(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup func(h *harness)
		open  []string
		title string
	}{
		"marked x":  {setup: (*harness).markThree, open: []string{"x"}, title: "3 件"},
		"marked s":  {setup: (*harness).markThree, open: []string{"s", "s", "down", "enter"}, title: "期日"},
		"marked d":  {setup: (*harness).markThree, open: []string{"d"}, title: "3 件"},
		"heading x": {setup: func(h *harness) { h.key("[") }, open: []string{"x"}, title: "3 件"},
		"d":         {setup: func(h *harness) {}, open: []string{"d"}, title: "削除"},
		"send": {setup: func(h *harness) { h.openTask("API の移行案") },
			open: []string{"m", "u", "enter"}, title: "Asana に上げ"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := verbStore(t)
			for _, w := range []int{40, 60} {
				for ht := 3; ht <= 14; ht++ {
					h := verbsOver(t, st, Deps{})
					c.setup(h)
					h.send(tea.WindowSizeMsg{Width: w, Height: ht})
					h.key(c.open...)
					if h.m.confirming() == nil {
						continue
					}
					if s := h.screen(); !strings.Contains(s, c.title) {
						t.Errorf("%dx%d: answerable without the question:\n%s", w, ht, s)
					}
				}
			}
		})
	}
}

// Names with escapes, newlines and direction overrides never reach the screen or the
// clipboard raw, through any window, question or the right pane.
func TestAttackHostileNamesInWindows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bad := "悪\x1b]52;c;aGk=\x07\n\u202e\u2066名"
	st := verbStore(t)
	f := &fakeCopy{name: "pbcopy"}
	h := verbsOver(t, st, Deps{CopyText: f.copy})
	level := asana.CustomField{GID: "cf-level", Name: bad, ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "high", Name: bad, Color: "red"}}}
	team := asana.CustomField{GID: "cf-team", Name: bad, ResourceSubtype: store.CFText}
	if err := st.ReplaceProjectCustomFields(ctx, "web", []asana.CustomFieldSetting{{CustomField: level}, {CustomField: team}}); err != nil {
		t.Fatal(err)
	}
	level.EnumValue, team.TextValue = &asana.EnumOption{GID: "high", Name: bad, Color: "red"}, &bad
	in := []asana.Membership{{Project: &asana.Ref{GID: "web", Name: bad}, Section: &asana.Ref{GID: "doing", Name: bad}}}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "login", Name: bad, DueOn: "2026-12-22", Assignee: &asana.Ref{GID: "sato", Name: bad},
		PermalinkURL: "https://app.asana.com/0/web/login", Tags: []asana.Ref{{GID: "tag1", Name: bad}}, Memberships: in,
		CustomFields: []asana.CustomField{level, team}, CreatedAt: boardNow, ModifiedAt: boardNow}}); err != nil {
		t.Fatal(err)
	}
	hostileNames(t, st, bad)
	me := newDeskWriter(t, st, "mcp:claude", boardNow)
	p := me.project(oneLineBad)
	me.task(desk.NewTask{ProjectGID: p, Name: oneLineBad})

	h.reload()
	check := func(what string) {
		t.Helper()
		s := h.m.render()
		for _, r := range []string{"\x1b]52", "\x07", "\u202e", "\u2066"} {
			if strings.Contains(s, r) {
				t.Errorf("%s: raw %q on the screen", what, r)
			}
		}
		// (41: a section's name with a newline is drawn as it is in the list's heading, as
		// before this stage; the windows add no line)
		if n := len(strings.Split(s, "\n")); n > 41 {
			t.Errorf("%s: %d lines", what, n)
		}
	}
	web := func() {
		t.Helper()
		clear(h.m.list.marked)
		h.openScopeOf("web")
	}
	run := func(what string, keys ...string) {
		t.Helper()
		web()
		h.m.selectInList("login")
		h.key(keys...)
		check(what)
		h.key("esc", "esc", "esc", "esc")
	}
	run("s", "s")
	run("s 1", "s", "1")
	run("s 2", "s", "2")
	run("s 2 tab", "s", "2", "tab")
	run("s t", "s", "t")
	run("s a", "s", "a")
	run("m", "m")
	run("m m", "m", "m")
	run("m p", "m", "p")
	run("o", "o")
	run("d", "d")
	run("heading", "[")
	run("heading x", "[", "x")
	run("heading d", "[", "d")
	run("heading e", "[", "e")
	run("heading m", "[", "m")
	run("marked", "V")
	for what, keys := range map[string][]string{"marked x": {"x"}, "marked s": {"s", "s", "down", "enter"}, "marked s 1": {"s", "1", "enter"}, "marked d": {"d"}, "marked o": {"o"}} {
		web()
		h.markRows("login", "top")
		h.key(keys...)
		if h.m.act == nil && h.m.bulkAsk == nil && h.m.picker == nil {
			t.Errorf("%s: nothing open; status %q", what, h.m.status)
		}
		check(what)
		h.key("esc", "esc", "esc")
	}
	web()
	h.markRows("login", "top")
	f.got = nil
	h.key("o", "l")
	for _, got := range f.got {
		if strings.ContainsAny(got, "\x1b\x07\u202e\u2066") || strings.Count(got, "\n") != 1 {
			t.Errorf("o l copies %q", got)
		}
	}
	if len(f.got) == 0 {
		t.Errorf("o l copied nothing; status %q", h.m.status)
	}
	for what, keys := range map[string][]string{"local d": {"d"}, "local m u": {"m", "u"}, "local m u send": {"m", "u", "enter"}, "local s": {"s"}} {
		clear(h.m.list.marked)
		h.openDeskProject(h.localProjectName(p))
		h.key(keys...)
		check(what)
		h.key("esc", "esc", "esc")
	}
}

const oneLineBad = "悪\x1b]52;c;aGk=\x07\u202e\u2066名"

func (h *harness) localProjectName(gid string) string {
	h.t.Helper()
	for _, s := range h.m.scopes {
		if s.project == gid {
			return s.name
		}
	}
	h.t.Fatalf("no scope %s", gid)
	return ""
}

// Keys given to s, m, o, d, [ ] and @ by [keys] work in both keymaps, and a key taken from
// a verb by another action never does the verb.
func TestAttackReboundVerbs(t *testing.T) {
	t.Parallel()
	b := map[string][]string{"change": {"&"}, "move_to": {"^"}, "open_out": {"$"}, "delete_task": {"%"}, "group_prev": {"{"}, "group_next": {"}"}}
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h := verbsOn(t, verbStore(t), i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now, KeyBindings: b})
		for key, kind := range map[string]windowKind{"&": windowSet, "^": windowMove, "$": windowOut} {
			h.key(key)
			if h.m.act == nil || h.m.act.kind != kind {
				t.Errorf("%s: %s opens no window; status %q", keymap, key, h.m.status)
			}
			h.key("esc")
		}
		h.key("&", "s", "down", "enter")
		h.wantQueued(keymap+": & s", "update_task login")
		h.markRows("top", "form")
		h.key("&", "s", "down", "enter")
		if h.m.bulkAsk == nil {
			t.Fatalf("%s: marked & s not asked; status %q", keymap, h.m.status)
		}
		h.screen()
		h.key("y")
		h.wantQueued(keymap+": marked & s", "update_task login", "update_task top", "update_task form")
	}
	h := verbsOn(t, verbStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now,
		KeyBindings: map[string][]string{"complete": {"d"}, "view": {"s"}}})
	h.key("s")
	if h.m.act != nil {
		t.Error("s opens the fields though bound to view")
	}
	if h.m.picker != nil {
		h.key("esc")
	}
	h.key("d")
	h.wantQueued("d bound to complete", "update_task login")
}

// Each row of the windows acts on the task they were opened on, though the cursor of the
// list is on another one by then.
func TestAttackRowsKeepTheTask(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{
		{"s", "l"}, {"s", "s", "down", "enter"}, {"s", "a", "down", "enter"}, {"s", "t", "down", "enter"},
		{"s", "b", "enter"}, {"s", "w", "enter"}, {"s", "k", "down", "enter"}, {"s", "1", "down", "enter"},
		{"m", "m", "down", "enter"}, {"m", "o", "enter"}, {"o", "u"}, {"o", "g"},
	} {
		name := strings.Join(keys, " ")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &fakeCopy{name: "pbcopy"}
			h := verbsOver(t, verbStore(t), Deps{CopyText: f.copy})
			h.key(keys[0])
			h.m.selectInList("top") // (as a reload may)
			h.run(h.m.loadList())
			h.m.selectInList("top")
			h.key(keys[1:]...)
			for _, op := range h.ops() {
				if op.TaskGID != "login" {
					t.Errorf("queued %s %s", op.Kind, op.TaskGID)
				}
			}
			for _, got := range f.got {
				if strings.Contains(got, "top") {
					t.Errorf("copied %q", got)
				}
			}
			if keys[0] == "s" && len(h.ops()) == 0 && h.m.picker == nil && keys[1] == "l" {
				t.Errorf("nothing done; status %q", h.m.status)
			}
		})
	}
}

// With marks, the verbs are about the marked tasks though the cursor is on a heading:
// never about the section.
func TestAttackMarksComeBeforeTheHeading(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"x", "d", "e", "m"} {
		h := verbsOver(t, verbStore(t), Deps{})
		h.markRows("top", "form")
		h.key("[")
		if h.m.headingRow() == nil {
			t.Fatal("no heading")
		}
		h.key(key)
		switch {
		case key == "x" && (h.m.bulkAsk == nil || len(h.m.bulkAsk.tasks) != 2):
			t.Errorf("x: not the two marked; status %q", h.m.status)
		case key == "d" && (h.m.picker == nil || h.m.picker.kind != pickBulkDelete):
			t.Errorf("d: not the two marked; status %q", h.m.status)
		case key == "e" && h.m.prompt.mode == promptRenameSection:
			t.Error("e renames the section")
		case key == "m" && (h.m.secMove != nil || h.m.act == nil || len(h.m.act.tasks) != 2):
			t.Errorf("m: not the two marked; status %q", h.m.status)
		}
		h.wantQueued(key)
	}
}

// Random keys over every view: no panic, and nothing of the desk's in the outbox.
func TestAttackRandomKeys(t *testing.T) {
	t.Parallel()
	keys := []string{"s", "m", "d", "x", "V", "*", "o", "a", "e", "[", "]", "j", "k", "j", "k", "h", "l", "enter", "enter",
		"esc", "esc", "q", "up", "down", "tab", "/", "1", "s", "m", "d", "x", "@", "w", "f", "space", "b", "g", "i", "u", "p", "y", "n"}
	views := map[string]func(h *harness){
		"list":     func(h *harness) {},
		"my tasks": (*harness).openMyTasks,
		"local":    func(h *harness) { h.openDeskProject("作業メモ") },
		"refs":     func(h *harness) { h.openDeskProject("ブログ下書き") },
		"github":   func(h *harness) { h.openGitHubProject("acme/1") },
		"sidebar":  func(h *harness) { h.m.focus = paneSidebar },
		"calendar": (*harness).openCalendar,
		"board":    func(h *harness) { h.m.mode = viewBoard },
		"timeline": func(h *harness) { h.m.mode = viewTimeline; h.run(h.m.loadList()) },
		"detail":   func(h *harness) { h.key("enter") },
		"search":   func(h *harness) { h.key("/"); h.typeText("画面"); h.key("enter") },
		"inbox": func(h *harness) {
			for i, s := range h.m.scopes {
				if s.kind == scopeInbox {
					h.run(h.m.moveScope(i - h.m.scopeCursor))
					h.m.focus = paneList
				}
			}
		},
	}
	for name, open := range views {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(4) {
				r := rand.New(rand.NewPCG(seed, 326))
				h := verbsOver(t, verbStore(t), Deps{CopyText: (&fakeCopy{name: "pbcopy"}).copy})
				open(h)
				var pressed []string
				func() {
					defer func() {
						if p := recover(); p != nil {
							t.Fatalf("seed %d: panic %v after %q", seed, p, pressed)
						}
					}()
					for i := range 250 {
						k := keys[r.IntN(len(keys))]
						pressed = append(pressed, k)
						h.key(k)
						if i%10 == 0 {
							h.screen()
						}
						if i%37 == 0 {
							h.reload()
						}
						if i%71 == 70 {
							h.send(tea.WindowSizeMsg{Width: 20 + r.IntN(150), Height: 3 + r.IntN(40)})
						}
					}
				}()
				for _, op := range h.ops() {
					if strings.HasPrefix(op.TaskGID, "desk:") && op.Kind != outbox.KindCreateTask && op.Kind != outbox.KindAddComment {
						t.Errorf("seed %d: %s %s queued; keys %q", seed, op.Kind, op.TaskGID, pressed)
					}
				}
			}
		})
	}
}
