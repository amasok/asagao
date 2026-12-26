package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The keys by verb (Issue #326, openspec tui-verbs): the keys, the space window, the help
// and the write windows.

func verbsJa(t *testing.T, w, h int) *harness {
	t.Helper()
	return verbsHarness(t, i18n.Ja, settings.KeymapVerbs, w, h, Deps{})
}

// --- the keys ---

// No two actions that may be offered together have a key in common (but those that share one
// on purpose), no two of a group of the space window, and no two commands of a screen.
func TestVerbKeysUnique(t *testing.T) {
	t.Parallel()
	acts := (&Model{}).actions()
	for i, a := range acts {
		for _, b := range acts[i+1:] {
			if a.ctx&b.ctx == 0 || a.needInbox != b.needInbox || sharesKeys(a.id, b.id) {
				continue
			}
			for _, k := range a.shortcut {
				if slices.Contains(b.shortcut, k) {
					t.Errorf("%s and %s are both %q", a.id, b.id, k)
				}
			}
		}
	}
	for s := range screenEnd {
		by := map[string]string{}
		for _, k := range screenKeys[s] {
			keys := k.keys
			for _, set := range ScreenSettings() { // (all that [keys] may give it)
				if set.ID == k.setting {
					if !slices.Equal(k.keys, []string{set.Key}) {
						t.Errorf("screen %d: %s has %q, %s says %q", s, k.command, k.keys, set.ID, set.Key)
					}
					keys = set.Usable
				}
			}
			for _, key := range keys {
				if by[key] != "" && by[key] != k.command { // (two lines may tell what one command does)
					t.Errorf("screen %d: %s and %s are both %q", s, by[key], k.command, key)
				}
				by[key] = k.command
			}
		}
	}
	// the space window: a group's keys, and those that work on its first page
	first := map[string]string{"/": "find"}
	for _, g := range verbGroups {
		if g.key != "" {
			first[g.key] = g.id
		}
	}
	seen := map[string]string{}
	deletes := []string{"delete_task", "delete_anchored", "delete_local_project"} // (one at a time: ready)
	for _, a := range acts {
		if a.key == "" || slices.Contains(deletes[1:], a.id) {
			continue
		}
		in := a.group + " " + a.key
		if seen[in] != "" {
			t.Errorf("space %s: %s and %s", in, seen[in], a.id)
		}
		seen[in] = a.id
		if a.group == groupOther {
			if first[a.key] != "" {
				t.Errorf("space %s: %s and %s", a.key, first[a.key], a.id)
			}
			first[a.key] = a.id
		}
	}
}

// keeps are the actions whose key is the one they had before v0.20.0.
var keeps = []string{"complete", "collapse", "collapse_all", "expand_all", "mark", "mark_all", "open_arrived"}

// Every action has a place, its own (verbHomes) or the one it keeps, and is reached there:
// by a key, in the space window, in a window, or by its name.
func TestEveryOldKeyHasAHome(t *testing.T) {
	t.Parallel()
	for _, a := range (&Model{}).actions() {
		h, home := verbHomeOf(a.id)
		if home == slices.Contains(keeps, a.id) {
			t.Errorf("%s: in verbHomes %v, keeps %v: want one of them", a.id, home, !home)
		}
		if len(a.shortcut) == 0 && a.key == "" && h.path == "" && a.id != "new_project" { // (a in the sidebar)
			t.Errorf("%s: no key reaches it", a.id)
		}
		for _, k := range a.before.direct {
			if !slices.Contains(a.shortcut, k) && h.wentTo(i18n.Ja) == "" {
				t.Errorf("%s: %q does nothing and does not say where it went", a.id, k)
			}
		}
	}
	// the screens' commands have a key
	for s, keys := range screenKeys {
		for _, k := range keys {
			if len(k.keys) == 0 && k.moved == "" {
				t.Errorf("screen %d: %s has no key", s, k.command)
			}
		}
	}
}

// A key that moved does nothing and says where it went.
func TestMovedKeysSayWhere(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	for key, want := range map[string]string{
		"S": "S は a のあと tab に変わりました", "C": "C は c のあと ctrl+e に変わりました",
		"y": "y は o u に変わりました", "i": "i は o i に変わりました", "~": "~ は m l に変わりました",
		"J": "J は V に変わりました", "K": "K は V に変わりました", "E": "E は 見出しの上の e",
		"ctrl+v": "ctrl+v は 見出しの上の V", ")": "( ) は [ ] に変わりました", "(": "( ) は [ ] に変わりました",
	} {
		h.key(key)
		if h.m.writing() || !strings.Contains(h.footer(), want) {
			t.Errorf("%s: writing %v, footer %q", key, h.m.writing(), h.footer())
		}
	}
}

// [keys] over verbs: what the user wrote wins (the seven settings of design.md 3.1).
func TestVerbsUserKeysWin(t *testing.T) {
	t.Parallel()
	// key → the action it does, with the binding
	for _, c := range []struct {
		id, key string
		loses   string // the action whose default key it was
	}{
		{"move", "M", ""}, {"assignee", "@", "ask_agent"}, {"complete", "d", "delete_task"}, {"tag_filter", "T", ""}, {"view", "w", ""},
		{"add_subtask", "S", ""}, {"copy_link", "a", "add_task"}, {"complete", "c", "comment"},
	} {
		b := map[string][]string{c.id: {c.key}}
		h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{KeyBindings: b})
		var on []string
		for _, a := range h.m.available() {
			if slices.Contains(a.shortcut, c.key) {
				on = append(on, a.id)
			}
		}
		if !slices.Equal(on, []string{c.id}) {
			t.Errorf("%s = %q: the key does %v", c.id, c.key, on)
		}
		lost := LostKeys(i18n.Ja, b)
		if c.loses == "" {
			if len(lost) != 0 {
				t.Errorf("%s = %q: says %q", c.id, c.key, lost)
			}
			continue
		}
		n := 1
		if c.key == "d" { // (delete_anchored too, in 進み具合)
			n = 2
		}
		if len(lost) != n || !strings.Contains(lost[0], "「"+c.key+"」は "+c.id) || !strings.Contains(lost[0], "space /") {
			t.Errorf("%s = %q: says %q", c.id, c.key, lost)
		}
		if m := New(context.Background(), onStore(storeOf(h.m), Deps{Keymap: settings.KeymapVerbs, KeyBindings: b, Lang: i18n.Ja})); !strings.Contains(m.status, lost[0]) {
			t.Errorf("%s = %q: at the start %q", c.id, c.key, m.status)
		}
		// it is found by its name still
		h.key(" ", "/")
		for _, r := range (h.m.actionNames())[c.loses][0] {
			h.key(string(r))
		}
		if rows := h.m.moreRows(); len(rows) == 0 || rows[0].act == nil {
			t.Errorf("%s is not found by name: %+v", c.loses, rows)
		}
	}
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{KeyBindings: map[string][]string{"add_subtask": {"S"}}})
	h.key("S")
	if ls := h.addLines(); !strings.Contains(ls[0], "[サブタスク]") {
		t.Errorf("add_subtask = S: %q", ls)
	}
	h = verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{KeyBindings: map[string][]string{"inbox_read": {"R"}, "filter": {"F"}}})
	h.key("F")
	if h.m.act == nil || h.m.act.filter == nil {
		t.Error("filter = F: no window")
	}
}

// Every action can be bound, to a key any default uses, and the action does it.
func TestAnyBindingStarts(t *testing.T) {
	t.Parallel()
	for _, id := range ActionIDs() {
		for _, key := range []string{"a", "space", "?", "@", "ctrl+e"} {
			b := map[string][]string{id: {key}}
			m := &Model{deps: Deps{KeyBindings: b}}
			acts := m.withBindings(m.actions())
			if i := slices.IndexFunc(acts, func(a action) bool { return a.id == id }); i < 0 || !slices.Equal(acts[i].shortcut, []string{key}) {
				t.Fatalf("%s = %q", id, key)
			}
			KeyConflicts(i18n.En, b)
			LostKeys(i18n.En, b)
		}
	}
}

// oldKeys are the actions of the set of keys that went away in v0.22.0 (classic), with the
// direct keys and the key of the space menu each had there, by the group of the menu it was
// in. The list does not change: it is what someone who comes from an older version may
// still press, look up in the docs, or have in [keys].
var oldKeys = map[string][]struct{ id, direct, menu string }{groupTask: {
	{"add_task", "a", "a"}, {"add_subtask", "S", "s"}, {"complete", "x", "x"}, {"edit", "e", "e"}, {"due", "", "d"},
	{"assignee", "@", "u"}, {"tags", "", "t"}, {"manage_tags", "", "y"}, {"move", "m", "m"}, {"edit_fields", "", "$"},
	{"append_field", "+", ""}, {"comment", "c", "c"}, {"comment_editor", "C", "C"}, {"like", "", "L"}, {"followers", "", "w"},
	{"projects", "", "P"}, {"duplicate", "", "D"}, {"set_parent", "", "p"}, {"delete_task", "", "Z"}, {"local_thread", ";", ";"},
	{"send_to_asana", "~", "^"}, {"copy_to_local", "~", "^"}, {"ask_agent", "", "."}, {"time", "", "h"}, {"attach", "", "A"},
	{"images", "i", "i"}, {"browser", "o", "o"}, {"copy_link", "y", ":"},
}, groupView: {
	{"filter", "f", "f"}, {"tag_filter", "T", "T"}, {"search_asana", "", "g"}, {"saved_search", "", "/"}, {"field_filter", "", "F"},
	{"assignee_filter", "", "%"}, {"view", "v", "v"}, {"zoom", "z", "z"}, {"views", "`", "`"}, {"group_by", "|", "|"},
	{"board_cards", "'", "'"}, {"list_lines", "'", "'"}, {"card_fields", `"`, `"`}, {"collapse", "-", "-"}, {"collapse_all", "_", "_"},
	{"expand_all", "+ =", "+"}, {"sidebar", "b", "b"}, {"wider", ">", ">"}, {"narrower", "<", "<"}, {"hide_detail", `\ ¥`, `\`},
	{"list_zoom", "Z", ""}, {"mark", "V", "V"}, {"mark_down", "J shift+down", ""}, {"mark_up", "K shift+up", ""}, {"mark_group", "ctrl+v", "&"},
	{"mark_all", "*", "*"}, {"inbox_read", "R", "R"}, {"inbox_read_all", "", "Y"},
}, groupProject: {
	{"rename_section", "E", "E"}, {"new_section", "", "n"}, {"section_up", "", "K"}, {"section_down", "", "J"}, {"delete_section", "", "H"},
	{"new_project", "", "N"}, {"delete_local_project", "", "Z"}, {"task_from_template", "", "G"},
	{"project_from_template", "", "B"}, {"duplicate_project", "", "S"}, {"overview", "", "O"}, {"statuses", "", "U"}, {"write_status", "", "W"},
	{"project_fields", "", "#"}, {"members", "", "M"}, {"goals", "", "Q"}, {"portfolios", "", "l"}, {"archive", "", "X"},
}, groupOther: {
	{"delete_anchored", "", "Z"}, {"sync", "r", "r"}, {"reset", "", "I"}, {"outbox", "!", "!"}, {"open_arrived", "ctrl+o", ""}, {"agent_chats", "", ","}, {"help", "", "?"}, {"quit", "", "q"},
}}

// Everything the old keys did is still an action: found by its name in the space window
// (and by a key, unless "space /" is said to be the way), its old direct key works still or
// says where it went, and [keys] takes its name with any key it had.
func TestOldActionsAreStillThere(t *testing.T) {
	t.Parallel()
	byName := map[string]string{} // id → how asagao keys says it is reached
	for _, k := range DefaultKeys() {
		byName[k.ID] = k.Keys
	}
	h := verbsJa(t, 160, 40)
	h.space()
	h.key("/")
	found := len(h.m.moreRows()) // (every action, with nothing typed)
	if n := len(ActionIDs()); found != n {
		t.Errorf("the space window finds %d of %d actions", found, n)
	}
	for _, old := range slices.Concat(oldKeys[groupTask], oldKeys[groupView], oldKeys[groupProject], oldKeys[groupOther]) {
		if byName[old.id] == "" {
			t.Errorf("%s: no way to it", old.id)
			continue
		}
		a, _ := h.m.actionByID(old.id)
		home, moved := verbHomeOf(old.id)
		for _, key := range strings.Fields(old.direct) {
			if !slices.Contains(a.shortcut, key) && (!moved || home.wentTo(i18n.Ja) == "") {
				t.Errorf("%s: %q does nothing and does not say where it went", old.id, key)
			}
		}
		for _, key := range append(strings.Fields(old.direct), old.menu) {
			if key == "" {
				continue
			}
			b := map[string][]string{old.id: {key}}
			m := New(context.Background(), onStore(storeOf(h.m), Deps{Keymap: settings.KeymapClassic, KeyBindings: b, Lang: i18n.Ja}))
			if got, _ := m.actionByID(old.id); !slices.Equal(got.shortcut, []string{key}) || !strings.Contains(m.status, tClassicGone.In(i18n.Ja)) {
				t.Errorf("[keys] %s = %q: its keys %q, said %q", old.id, key, got.shortcut, m.status)
			}
		}
	}
}

// In verbs, esc goes left pane by pane, and stays on the list when the sidebar is hidden.
func TestVerbsEscGoesLeft(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("enter")
	if h.m.focus != paneDetail {
		t.Fatalf("enter: %v", h.m.focus)
	}
	h.key("esc")
	if h.m.focus != paneList {
		t.Fatalf("esc: %v", h.m.focus)
	}
	h.key("esc")
	if h.m.focus != paneSidebar {
		t.Fatalf("esc on the list: %v", h.m.focus)
	}
	h.key("esc")
	if h.m.focus != paneSidebar {
		t.Fatalf("esc on the sidebar: %v", h.m.focus)
	}
	h.key("enter", "v", "b", "esc") // (the sidebar hidden)
	if h.m.hideSidebar {
		h.key("esc")
		if h.m.focus != paneList {
			t.Errorf("esc with the sidebar hidden: %v", h.m.focus)
		}
	} else {
		t.Error("v b did not hide the sidebar")
	}
}

// --- the add window ---

// Two tasks in a row without closing it; each is shown behind and chosen.
func TestVerbsAddTwoInARow(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	for i, name := range []string{"一つ目", "二つ目"} {
		h.typeText(name + " 明日 @佐藤 #文言")
		h.key("enter")
		if !h.m.writing() || h.m.prompt.input.Value() != "" {
			t.Fatalf("%s: writing %v, left %q", name, h.m.writing(), h.m.prompt.input.Value())
		}
		got := h.m.selectedTask()
		if got == nil || got.Name != name || got.DueOn != "2026-12-23" || got.Assignee == nil || got.Assignee.GID != "sato" {
			t.Fatalf("%s: selected %+v", name, got)
		}
		if n := h.countOf(outbox.KindCreateTask); n != i+1 {
			t.Errorf("%s: %d tasks queued", name, n)
		}
		if ms := got.Memberships; len(ms) != 1 || ms[0].SectionGID != "doing" {
			t.Errorf("%s: in %+v", name, ms)
		}
	}
	h.key("enter", "enter", "enter") // (nothing typed)
	if n := h.countOf(outbox.KindCreateTask); n != 2 || !h.m.writing() {
		t.Errorf("enter on nothing: %d tasks, writing %v", n, h.m.writing())
	}
	h.key("esc")
	if h.m.writing() {
		t.Error("esc on nothing typed did not close it")
	}
}

func (h *harness) countOf(kind outbox.Kind) int { return len(h.opsOf(kind)) }

// enter pressed again before the first answer came makes one task.
func TestVerbsAddEnterTwiceMakesOne(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	h.typeText("一度だけ")
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	_, first := h.m.Update(enter)
	_, second := h.m.Update(enter)
	h.run(first)
	h.run(second)
	if n := h.countOf(outbox.KindCreateTask); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// tab goes round the three places; what is typed stays; ⌂ and a subtask are made there.
func TestVerbsAddTabs(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	h.typeText("一つ")
	for _, want := range []string{"[サブタスク]", "[⌂ ローカル]", "[タスク]"} {
		h.key("tab")
		if ls := h.addLines(); !strings.Contains(ls[0], want) || h.m.prompt.input.Value() != "一つ" {
			t.Fatalf("want %s: %q, typed %q", want, ls, h.m.prompt.input.Value())
		}
	}
	h.key("tab", "enter")
	if ops := h.ops(); len(ops) != 1 || ops[0].Kind != outbox.KindCreateTask || ops[0].Payload["parent"] != "login" {
		t.Fatalf("a subtask: %+v", ops)
	}
	ops := len(h.ops())
	h.key("tab")
	h.typeText("ここだけの話 明日 @佐藤 #文言")
	h.key("enter")
	if len(h.ops()) != ops {
		t.Errorf("a local task was queued for Asana: %+v", h.ops())
	}
	ts, err := storeOf(h.m).DeskTasks(context.Background(), readmodel.TaskFilter{ProjectGID: "web"})
	if err != nil || len(ts) != 1 || !strings.HasPrefix(ts[0].Name, "ここだけの話") {
		t.Errorf("desk %+v, %v", ts, err)
	}
	// opened again, it starts on タスク
	h.key("esc", "a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]") {
		t.Errorf("again: %q", ls)
	}
}

// The rows below say what is read of the line, and what cannot be read.
func TestVerbsAddPreview(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	h.typeText("直す 明日 @佐藤 #文言")
	for _, want := range []string{"置く場所  Web サイト改修 › 作業中", "期日      明日 12/23 (水)", "担当      佐藤 花子", "タグ      #文言"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	h.key("esc", "esc", "a")
	h.typeText("直す @だれか")
	if s := h.screen(); !strings.Contains(s, "担当      「@だれか」") && !strings.Contains(s, "担当      「だれか」") {
		t.Errorf("an unknown name:\n%s", s)
	}
}

// A paste with newlines is one name, and does not add it.
func TestVerbsPasteDoesNotSend(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a")
	h.send(tea.PasteMsg{Content: "一行目\n二行目\n"})
	if v := h.m.prompt.input.Value(); !h.m.writing() || strings.Contains(v, "\n") || !strings.HasPrefix(v, "一行目") || len(h.ops()) != 0 {
		t.Errorf("add: writing %v, %q, %d ops", h.m.writing(), v, len(h.ops()))
	}
	h.key("esc", "esc", "c")
	h.send(tea.PasteMsg{Content: "一行目\n二行目\n"})
	if v := h.m.prompt.area.Value(); !h.m.writing() || !strings.HasPrefix(v, "一行目\n二行目") || len(h.ops()) != 0 {
		t.Errorf("comment: writing %v, %q, %d ops", h.m.writing(), v, len(h.ops()))
	}
}

// A task that could not be made comes back to the line it was typed on.
func TestVerbsAddErrorKeepsWhatWasTyped(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("a", "tab", "tab")
	long := strings.Repeat("長", 1025) // (longer than a local task's name can be)
	h.send(tea.PasteMsg{Content: long})
	h.key("enter")
	if h.m.prompt.input.Value() != long || h.m.status == "" || len(h.ops()) != 0 {
		t.Errorf("not made, and %d letters typed (status %q)", len([]rune(h.m.prompt.input.Value())), h.m.status)
	}
	// it is typed in the window of a local task, that is open on Asana's side when the
	// answer comes: it does not go back there
	h.key("esc", "esc", "a")
	h.m.keepTyped(writeDoneMsg{err: context.Canceled, typed: "ここだけ", typedIn: h.m.prompt.id, typedLocal: true})
	if h.m.prompt.input.Value() != "" || !strings.Contains(h.m.status, "ここだけ") {
		t.Errorf("a local line went to Asana's tab: %q (status %q)", h.m.prompt.input.Value(), h.m.status)
	}
}

// ctrl+e opens the editor with what is typed; saved, it is made; as it was, it is not.
func TestVerbsAddInEditor(t *testing.T) {
	t.Parallel()
	edit := func(s string) string { return s }
	var seen string
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{RunEditor: func(path string, done func(error) tea.Msg) tea.Cmd {
		return fakeEditor(t, func(s string) string { seen = s; return edit(s) })(path, done)
	}})
	h.key("a")
	h.typeText("直す 明日 @佐藤 #文言")
	h.send(ctrl('e'))
	for _, want := range []string{"直す", "2026-12-23", "作業中"} {
		if !strings.Contains(seen, want) {
			t.Errorf("the file lacks %q:\n%s", want, seen)
		}
	}
	if len(h.ops()) != 0 || h.m.prompt.input.Value() != "直す 明日 @佐藤 #文言" {
		t.Fatalf("closed as it was: %d ops, typed %q", len(h.ops()), h.m.prompt.input.Value())
	}
	edit = func(s string) string { return strings.Replace(s, "直す", "書き直す", 1) + "\n説明の一行\n" }
	h.send(ctrl('e'))
	got := h.m.selectedTask()
	if got == nil || got.Name != "書き直す" || got.DueOn != "2026-12-23" || h.countOf(outbox.KindCreateTask) != 1 {
		t.Fatalf("saved: %+v, ops %+v, status %q", got, h.ops(), h.m.status)
	}
	if r, err := storeOf(h.m).GetTask(context.Background(), got.GID); err != nil || !strings.Contains(r.Notes, "説明の一行") || len(r.Tags) != 1 {
		t.Errorf("task %+v, %v", r, err)
	}
}

// --- the comment window ---

// enter sends, shift+enter and ctrl+j break the line, esc asks once more.
func TestVerbsComment(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("c")
	h.typeText("一行目")
	h.send(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	h.typeText("二行目")
	h.send(ctrl('j'))
	h.typeText("三行目")
	if v := h.m.prompt.area.Value(); v != "一行目\n二行目\n三行目" || len(h.ops()) != 0 {
		t.Fatalf("typed %q, %d ops", v, len(h.ops()))
	}
	h.key("esc")
	if !h.m.writing() || !strings.Contains(h.screen(), "もう一度 esc で捨てます") {
		t.Fatalf("the first esc: writing %v\n%s", h.m.writing(), h.screen())
	}
	h.key("え") // (typing goes on)
	h.key("esc")
	if !h.m.writing() {
		t.Fatal("esc after typing again closed it")
	}
	h.key("esc")
	if h.m.writing() || len(h.ops()) != 0 {
		t.Fatalf("two esc: writing %v, %d ops", h.m.writing(), len(h.ops()))
	}
	h.key("c")
	h.typeText("送ります")
	h.key("enter")
	if h.m.writing() || h.countOf(outbox.KindAddComment) != 1 {
		t.Errorf("enter: writing %v, ops %+v", h.m.writing(), h.ops())
	}
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "↑ コメント 1 件は、つながったら送ります") {
		t.Errorf("nothing says it waits:\n%s", s)
	}
}

// tab puts the comment in the local notes: nothing goes to Asana.
func TestVerbsCommentLocal(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("c", "tab")
	h.typeText("ここだけの @佐藤")
	if s := h.screen(); !strings.Contains(s, "[⌂ ローカルに置く]") || !strings.Contains(s, "だれにも通知しません") || len(h.m.candidates()) != 0 {
		t.Errorf("local:\n%s", s)
	}
	h.key("enter")
	a, err := storeOf(h.m).DeskAnchored(context.Background(), "login", 10)
	if err != nil || len(a.Comments) != 1 || len(h.ops()) != 0 {
		t.Errorf("anchored %+v, %v, ops %+v", a, err, h.ops())
	}
	h.key("c")
	if s := h.screen(); !strings.Contains(s, "[Asana に送る]") {
		t.Errorf("the choice was remembered:\n%s", s)
	}
}

// @ and letters offer people; enter puts the one chosen, and does not send.
func TestVerbsCommentMention(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("c")
	h.typeText("お願いします @")
	if len(h.m.candidates()) != 0 {
		t.Error("candidates before a letter")
	}
	h.typeText("鈴")
	if cs := h.m.candidates(); len(cs) != 1 || !strings.Contains(h.screen(), "鈴木 一郎") {
		t.Fatalf("candidates %+v", cs)
	}
	h.key("enter")
	if v := h.m.prompt.area.Value(); !h.m.writing() || !strings.Contains(v, "[@鈴木 一郎](asana:user:suzuki)") || strings.Contains(v, "@鈴[") {
		t.Fatalf("put %q", v)
	}
	h.typeText("a@b")
	if len(h.m.candidates()) != 0 {
		t.Error("an address offers people")
	}
	h.typeText(" @佐")
	h.key("esc")
	if !h.m.writing() || len(h.m.candidates()) != 0 {
		t.Error("esc did not take only the candidates off")
	}
}

// --- the windows ---

// At every size: the screen is as high and as wide as the terminal, and the window is on
// it, with what sends it.
func TestVerbsWindowSizes(t *testing.T) {
	t.Parallel()
	open := map[string]struct {
		keys []string
		want string
	}{
		"add": {[]string{"a"}, "[タスク]"}, "comment": {[]string{"c"}, "[Asana に送る]"},
		"space": {[]string{" "}, "ほかの操作"}, "help": {[]string{"?"}, "[この画面]"}, "all keys": {[]string{"?", "tab"}, "[すべてのキー]"},
		"find": {[]string{" ", "/"}, "ほかの操作"},
	}
	for name, o := range open {
		for _, w := range []int{160, 90, 50} {
			for _, height := range []int{40, 20, 12} {
				h := verbsJa(t, 160, 40)
				h.send(tea.WindowSizeMsg{Width: w, Height: height})
				h.key(o.keys...)
				s := h.screen()
				if !strings.Contains(s, o.want) {
					t.Errorf("%s %dx%d: no %q\n%s", name, w, height, o.want, s)
				}
				lines := strings.Split(s, "\n")
				if len(lines) != height {
					t.Errorf("%s %dx%d: %d lines", name, w, height, len(lines))
				}
				for _, l := range lines {
					if ansi.StringWidth(l) > w {
						t.Errorf("%s %dx%d: %d wide: %q", name, w, height, ansi.StringWidth(l), l)
					}
				}
				if !strings.Contains(h.footer(), "esc") {
					t.Errorf("%s %dx%d: the footer does not say esc: %q", name, w, height, h.footer())
				}
			}
		}
	}
}

// The footer of verbs has at most six hints, four when it is narrow, and always ?.
func TestVerbsFooterHints(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for w, most := range map[int]int{160: 6, 90: 4, 60: 4} {
			h := verbsHarness(t, l, settings.KeymapVerbs, w, 30, Deps{})
			for _, focus := range []func(){func() {}, func() { h.key("enter") }, func() { h.key("esc", "esc") }} {
				focus()
				hints := h.m.verbHints()
				if len(hints) > most || hints[len(hints)-1][0] != "?" || hints[len(hints)-2][0] != "space" {
					t.Errorf("%v %d: %q", l, w, hints)
				}
				if f := h.footer(); !strings.Contains(f, "?") || ansi.StringWidth(f) > w {
					t.Errorf("%v %d: footer %q", l, w, f)
				}
			}
		}
	}
}

// space opens the four groups; t then d duplicates, esc goes back a step, / finds by a name
// in either language.
func TestVerbsSpaceWindow(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key(" ")
	for _, want := range []string{"t  タスク", "p  プロジェクト", "g  行き先", "そのほか", "d  複製する"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	h.key("t")
	if h.m.win.group != groupTask || strings.Contains(h.screen(), "行き先") {
		t.Fatalf("t: %+v\n%s", h.m.win, h.screen())
	}
	h.key("esc")
	if h.m.win.group != "" || !h.m.showing(overlayMenu) {
		t.Fatalf("esc: %+v", h.m.win)
	}
	h.key("t", "d")
	if h.m.showing(overlayMenu) || (h.m.prompt.mode != promptDuplicate && h.m.picker == nil) {
		t.Errorf("space t d: prompt %v, overlay %v", h.m.prompt.mode, h.m.overlay)
	}
	h.key("esc", "esc")
	for _, name := range []string{"複製", "duplicate"} {
		h.m.closePrompt()
		h.m.picker = nil
		h.key(" ", "/")
		h.typeText(name)
		if rows := h.m.moreRows(); len(rows) == 0 || rows[0].act == nil {
			t.Errorf("/%s: %+v", name, rows)
		}
		h.key("esc", "esc", "esc")
	}
	if h.m.overlay != overlayNone {
		t.Errorf("esc left %v open", h.m.overlay)
	}
}

// y right after a confirmation opened is dropped (0.4 seconds).
func TestVerbsConfirmSettles(t *testing.T) {
	t.Parallel()
	now := boardNow
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: func() time.Time { return now }})
	h.key("d")
	asked := h.m.confirming()
	if asked == nil {
		t.Fatal("nothing asked")
	}
	now = now.Add(100 * time.Millisecond)
	h.m.Update(keyEnter()) // (h.key lets the time pass first)
	if h.m.confirming() != asked {
		t.Error("enter after 0.1s answered it")
	}
	now = now.Add(400 * time.Millisecond)
	h.key("enter")
	if h.m.confirming() == asked {
		t.Error("enter after 0.5s did nothing")
	}
}

// --- the help ---

// The tabs, a search over every key in either language, and where the settings are.
func TestVerbsHelp(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.key("?")
	s := h.screen()
	for _, want := range []string{"ヘルプ  Web サイト改修 ・ リスト", "[この画面]", "する", "見る", "頼む・決める", "足す  enter で続けて", "移動: j k 上下"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	h.key("tab", "/")
	h.typeText("duplicate")
	if s := h.screen(); !strings.Contains(s, "複製") || strings.Contains(s, "サブタスクを追加") {
		t.Errorf("/duplicate:\n%s", s)
	}
	h.key("esc", "esc", "tab")
	if s := h.screen(); !strings.Contains(s, "[印と色]") {
		t.Errorf("the marks:\n%s", s)
	}
	h.key("esc", " ", "k")
	if s := h.screen(); !strings.Contains(s, "設定ファイル: /tmp/asagao/config.toml") || !strings.Contains(s, `[keys] complete = "D"`) || strings.Contains(s, "keymap") {
		t.Errorf("space k:\n%s", s)
	}
}

// No name is cut in the help and the space window, however narrow and in either language.
func TestVerbsWindowsCutNothing(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{160, 90, 60} {
			h := verbsHarness(t, l, settings.KeymapVerbs, w, 40, Deps{})
			body := func() string {
				if h.m.showing(overlayMenu) {
					ls, _ := h.m.moreLines(w - 4)
					return strings.Join(ls, "\n")
				}
				return strings.Join(h.m.helpBody(w-4), "\n")
			}
			for _, keys := range [][]string{{" "}, {" ", "k"}, {"?"}, {"?", "tab", "tab"}} {
				h.key(keys...)
				for line := range strings.SplitSeq(body(), "\n") {
					if strings.Contains(line, "…") || ansi.StringWidth(line) > w-4 {
						t.Errorf("%v %d %v: %d wide: %q", l, w, keys, ansi.StringWidth(line), ansi.Strip(line))
					}
				}
				h.key("esc")
			}
		}
	}
}

// Offline, the header says when the last sync was.
func TestVerbsHeaderSaysLastSync(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.m.syncState.last = time.Date(2026, 12, 22, 14, 20, 0, 0, time.Local)
	if head, _, _ := strings.Cut(h.screen(), "\n"); !strings.Contains(head, "○ オフライン  最後の同期 14:20") {
		t.Errorf("header %q", head)
	}
}

// Every mark the screens draw is told in the help.
func TestHelpTellsEveryMark(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, w := range markWords {
		if seen[w.mark] {
			t.Errorf("%s is told twice", w.mark)
		}
		seen[w.mark] = true
	}
	if len(seen) < 20 {
		t.Errorf("only %d marks: %v", len(seen), slices.Collect(maps.Keys(seen)))
	}
}

// --- where it starts ---

// Where --project, --task and asagao open land (board 9-5), and what arrives while a window
// is written in waits.
func TestVerbsStartsAt(t *testing.T) {
	t.Parallel()
	st := boardStore(t)
	for start, want := range map[StartAt]string{{}: " login 1", {Project: "Web サイト改修"}: "web login 1", {Task: "phone"}: "web phone 2"} {
		d := onStore(st, Deps{Now: func() time.Time { return boardNow }, Keymap: settings.KeymapVerbs, Start: start})
		h := &harness{t: t, m: New(context.Background(), d)}
		h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
		h.run(h.m.Init())
		if got := fmt.Sprint(h.m.currentProject(), " ", h.selected(), " ", h.m.focus); got != want {
			t.Errorf("%+v: %q, want %q", start, got, want)
		}
	}
	for name, keys := range map[string][]string{"a": {"a"}, "c": {"c"}, "find": {" ", "/"}} {
		h := verbsJa(t, 160, 40)
		h.key(keys...)
		if !h.m.composing() {
			t.Errorf("%s is not being written", name)
		}
	}
}

// A name from Asana with control characters or a newline does not break the windows.
func TestVerbsWindowsHostileNames(t *testing.T) {
	t.Parallel()
	st := boardStore(t)
	bad := "あ\x1b[31m\n\x07" + strings.Repeat("長", 200)
	hostileNames(t, st, bad)
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
	const high = 40
	for _, keys := range [][]string{{"a"}, {"c"}, {" "}} {
		h.key(keys...)
		s := h.m.render()
		if strings.Contains(s, "\x1b[31m\n") || strings.Contains(s, "\x07") || len(strings.Split(s, "\n")) != high {
			t.Errorf("%v: %d lines\n%s", keys, len(strings.Split(s, "\n")), s)
		}
		if ls := h.addLines(); keys[0] == "a" && !strings.Contains(ls[1], "› あ[31m 長") { // (one line, no escape)
			t.Errorf("the place: %q", ls[1])
		}
		h.key("esc", "esc", "enter") // (the sidebar, and the list again)
	}
}

// hostileNames renames the section of login and a person to name.
func hostileNames(t *testing.T, st *store.Store, name string) {
	t.Helper()
	ctx := context.Background()
	if err := st.ReplaceSections(ctx, "web", []asana.Section{{GID: "doing", Name: name}, {GID: "todo", Name: "未着手"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUsers(ctx, []asana.User{{GID: "yamada", Name: name}}); err != nil {
		t.Fatal(err)
	}
}
