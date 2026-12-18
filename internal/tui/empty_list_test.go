package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func emptyText(h *harness) string {
	return ansi.Strip(strings.Join(h.m.emptyListLines(), "\n"))
}

// An empty list says why it is empty, with the key that undoes each narrowing, or the key
// that adds a task when nothing narrows it but the default filter; in either language
// (#215).
func TestEmptyListSaysWhyAndWhatToPress(t *testing.T) {
	type state struct {
		search, tag, field, saved, recent bool
		filter                            filterMode
	}
	for _, c := range []struct {
		name   string
		lang   i18n.Lang
		st     state
		want   []string
		unwant []string
	}{
		// a search shows the completed too under the default filter: nothing is hidden
		{"search ja", i18n.Ja, state{search: true}, []string{"該当するタスクはありません", "検索で絞っています (esc で解除)"}, []string{"追加", "完了済みを隠して"}},
		{"search en", i18n.En, state{search: true}, []string{"No matching tasks", "Narrowed by a search (esc to clear)"}, []string{"add a task", "hidden"}},
		{"saved ja", i18n.Ja, state{saved: true}, []string{"保存した検索を表示しています (space / で変更)"}, []string{"追加", "完了済みを隠して"}},
		{"saved en", i18n.En, state{saved: true}, []string{"Showing a saved search (space / to change)"}, []string{"add a task", "hidden"}},
		{"recent ja", i18n.Ja, state{recent: true}, []string{"a でタスクを追加"}, []string{"完了済みを隠して"}},
		{"recent en", i18n.En, state{recent: true}, []string{"a to add a task"}, []string{"hidden"}},
		{"tag ja", i18n.Ja, state{tag: true}, []string{"タグで絞っています (T で変更)"}, []string{"追加"}},
		{"tag en", i18n.En, state{tag: true}, []string{"Narrowed by a tag (T to change)"}, []string{"add a task"}},
		{"field ja", i18n.Ja, state{field: true}, []string{"フィールドで絞っています (space F で変更)"}, []string{"追加"}},
		{"field en", i18n.En, state{field: true}, []string{"Narrowed by a field (space F to change)"}, []string{"add a task"}},
		{"overdue ja", i18n.Ja, state{filter: filterOverdue}, []string{"「期限切れ」だけを表示しています (f で変更)"}, []string{"追加", "完了済みを隠して"}},
		{"overdue en", i18n.En, state{filter: filterOverdue}, []string{`Showing only "Overdue" (f to change)`}, []string{"add a task", "hidden"}},
		{"default ja", i18n.Ja, state{}, []string{"完了済みを隠しています (f で変更)", "a でタスクを追加"}, []string{"検索", "タグ"}},
		{"default en", i18n.En, state{}, []string{"Completed tasks are hidden (f to change)", "a to add a task"}, []string{"search", "tag"}},
		{"nothing ja", i18n.Ja, state{filter: filterAll}, []string{"該当するタスクはありません", "a でタスクを追加"}, []string{"変更", "解除"}},
		{"nothing en", i18n.En, state{filter: filterAll}, []string{"No matching tasks", "a to add a task"}, []string{"change", "clear"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, 140, 30)
			h.m.lang = c.lang
			if c.st.search {
				h.m.search.query = "zzz"
			}
			if c.st.tag {
				h.m.list.tagFilters = []namedGID{{gid: "tag1", name: "tag1"}}
			}
			if c.st.field {
				h.m.list.fieldFilters = []fieldFilter{{field: "f1", fieldName: "優先度", value: "高"}}
			}
			if c.st.saved {
				h.m.list.saved = &readmodel.SavedSearch{Name: "s"}
			}
			if c.st.recent {
				h.m.scopes[h.m.scopeCursor].kind = scopeRecent
			}
			h.m.list.filter = c.st.filter
			got := emptyText(h)
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, u := range c.unwant {
				if strings.Contains(got, u) {
					t.Errorf("unexpected %q in:\n%s", u, got)
				}
			}
			if c.lang == i18n.En && i18n.HasJapanese(got) {
				t.Errorf("Japanese in English:\n%s", got)
			}
		})
	}
}

// A search that finds nothing shows the reason on the screen, in the list and the timeline.
func TestEmptyListOnScreen(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.key("/", "z", "z", "q", "enter")
	if s := h.screen(); !strings.Contains(s, "検索で絞っています (esc で解除)") {
		t.Fatalf("list:\n%s", s)
	}
	h.key("esc")

	// the project's timeline, showing only the completed (none in the project)
	h.key("h", "j", "j", "j", "j", "j", "enter")
	h.m.mode = viewTimeline
	h.m.list.filter = filterCompleted
	h.run(h.m.loadTasks())
	h.m.list.rows = nil // (the project's empty sections are rows; a project without any shows none)
	if !h.m.timelineActive() {
		t.Fatalf("not an empty timeline: %v, %d rows", h.m.timelineActive(), len(h.m.list.rows))
	}
	if s := h.screen(); !strings.Contains(s, "「完了済み」だけを表示しています (f で変更)") {
		t.Fatalf("timeline:\n%s", s)
	}
}

// #230: a project whose sections hold no task under "Completed" says why, under the
// sections, in the list and in the timeline.
func TestEmptySectionsSayWhy(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.key("h", "j", "j", "j", "j", "j", "enter") // 新居プロジェクト: its sections 家具, 手続き
	h.m.list.filter = filterCompleted
	h.run(h.m.loadTasks())
	if len(h.m.list.rows) == 0 || !h.m.listOnlyHeaders() {
		t.Fatalf("not sections without a task: %d rows", len(h.m.list.rows))
	}
	const why = "「完了済み」だけを表示しています (f で変更)"
	if s := h.screen(); !strings.Contains(s, "▾ 家具") || !strings.Contains(s, why) {
		t.Fatalf("list:\n%s", s)
	}
	h.m.mode = viewTimeline
	if s := h.screen(); !h.m.timelineActive() || !strings.Contains(s, why) {
		t.Fatalf("timeline:\n%s", s)
	}
	h.m.mode = viewList
	h.m.list.filter = filterOpen
	h.run(h.m.loadTasks())
	if h.m.listOnlyHeaders() || strings.Contains(h.screen(), "該当するタスクはありません") {
		t.Errorf("the reason with tasks listed:\n%s", h.screen())
	}
}

// The keys are the ones bound ([keys]), and "add" is not offered where a task cannot be
// added; the inbox says only that nothing is there.
func TestEmptyListKeysFollowBindingsAndPlace(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.m.deps.KeyBindings = map[string][]string{"add_task": {"N"}, "filter": {"ctrl+f"}}
	h.m.list.filter = filterOpen
	got := emptyText(h)
	if !strings.Contains(got, "N でタスクを追加") || !strings.Contains(got, "ctrl+f で変更") {
		t.Errorf("bound keys:\n%s", got)
	}
	h.m.deps.KeyBindings = nil

	sc := &h.m.scopes[h.m.scopeCursor]
	kind := sc.kind
	sc.kind = scopeDeskActivity // no task is added here
	if got := emptyText(h); strings.Contains(got, "追加") {
		t.Errorf("add offered where it cannot be done:\n%s", got)
	}
	sc.kind = scopeInbox
	if got := emptyText(h); got != "該当するタスクはありません" {
		t.Errorf("inbox: %q", got)
	}
	sc.kind = kind
}
