package tui

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// brokenLine is what the names of these tests have on a line of their own.
const brokenLine = "ZZFAKE"

// breakNames gives every name in st (of the tasks and what is local, or of everything else)
// a second line, as the store may hold from before, or from Asana and GitHub.
func breakNames(t *testing.T, st *store.Store, tasks bool) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE '%fts%'
		AND (p.name = 'name' OR p.name LIKE '%\_name' ESCAPE '\' OR p.name IN ('title', 'display_name', 'brief_title'))`)
	if err != nil {
		t.Fatal(err)
	}
	var cols [][2]string
	for rows.Next() {
		var c [2]string
		if err := rows.Scan(&c[0], &c[1]); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	broken := map[string]bool{}
	for _, c := range cols {
		if (c[0] == "tasks" || strings.HasPrefix(c[0], "desk_")) != tasks {
			continue
		}
		// (a column with a constraint of its own keeps its names)
		r, err := db.Exec("UPDATE " + c[0] + " SET " + c[1] + " = " + c[1] + " || char(10) || '" + brokenLine + "' WHERE " + c[1] + " <> '' AND " +
			c[1] + " NOT LIKE '%" + brokenLine + "'")
		if err == nil {
			if n, _ := r.RowsAffected(); n > 0 {
				broken[c[0]] = true
			}
		}
	}
	want := []string{"projects", "sections", "users", "tags"}
	if tasks {
		want = []string{"tasks"}
	} else if _, err := db.Exec(`UPDATE custom_fields SET enum_options = replace(enum_options, '","color"', '\n` + brokenLine + `","color"')`); err != nil {
		t.Fatal(err)
	}
	for _, table := range want {
		if !broken[table] {
			t.Fatalf("no name of %s was given a line break", table)
		}
	}
}

var cellEdge = regexp.MustCompile(`[│┃╭╮╰╯]`)

// brokenRow is a row of screen made up by the second line of a name ("": none). A name
// wrapped where it did not fit is not one.
func brokenRow(screen string) string {
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		for j, cell := range cellEdge.Split(line, -1) {
			if !strings.HasPrefix(strings.TrimSpace(cell), brokenLine) {
				continue
			}
			if i > 0 {
				if above := cellEdge.Split(lines[i-1], -1); j < len(above) && len(above[j])-len(strings.TrimRight(above[j], " ")) <= len(brokenLine)+2 && strings.TrimSpace(above[j]) != "" {
					continue // (wrapped)
				}
				return lines[i-1] + "\n" + line
			}
			return line
		}
	}
	return ""
}

func checkOneLineNames(t *testing.T, h *harness, height int) {
	t.Helper()
	screen := h.screen()
	if n := strings.Count(screen, "\n") + 1; n != height {
		t.Errorf("%d lines on a terminal of %d\n%s", n, height, screen)
	}
	bodyH := h.m.bodyHeight()
	if n := lipgloss.Height(h.m.renderScreen(bodyH, h.m.headerHeight())); n > bodyH {
		t.Errorf("the screen is %d lines, with room for %d\n%s", n, bodyH, screen)
	}
	if row := brokenRow(screen); row != "" {
		t.Errorf("a name made a row of its own:\n%s\nin\n%s", row, screen)
	}
}

// Names with line breaks (of tasks, projects, sections, tags, people, fields, choices)
// make no row of their own on any screen, and nothing goes off the terminal.
func TestNamesStayOnOneLine(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, keymap, name string, open func(h *harness), w int) {
		t.Parallel()
		h := openBoardIn(t, keymap, name, func(h *harness) {
			breakNames(t, storeOf(h.m), false)
			h.run(h.m.reloadAsana())
			open(h)
			breakNames(t, storeOf(h.m), true)
			h.run(h.m.reloadAsana())
		}, i18n.Ja, w, 40)
		checkOneLineNames(t, h, 40)
	}
	for name, open := range boardScreens() {
		if name == "5-2-send" { // (it chooses a project by its name)
			continue
		}
		for size, w := range map[string]int{"wide": 160, "narrow": 80} {
			t.Run("verbs/"+name+"/"+size, func(t *testing.T) { check(t, settings.KeymapVerbs, name, open, w) })
		}
	}
	mode := func(v viewMode) func(h *harness) {
		return func(h *harness) { h.m.mode = v; h.run(h.m.loadTasks()) }
	}
	for name, open := range map[string]func(h *harness){
		"list": func(*harness) {}, "my tasks": func(h *harness) { h.openMyTasks() },
		"board": mode(viewBoard), "timeline": mode(viewTimeline),
		"sidebar": func(h *harness) { h.m.focus = paneSidebar }, "detail": func(h *harness) { h.key("enter") },
		"zoom": func(h *harness) { h.key("enter", "z") }, "group": func(h *harness) { h.key("|") },
		"tags": func(h *harness) { h.key("#") }, "tag": func(h *harness) { h.key("#", "down", "enter") },
		"move": func(h *harness) { h.key("m") }, "assign": func(h *harness) { h.key("a") }, "bulk": func(h *harness) { h.key("*", "x") },
		"due": func(h *harness) { h.key("d") }, "outbox": func(h *harness) { h.key("!") }, "overview": func(h *harness) { h.key("O") },
		"people": func(h *harness) { h.key("@") }, "delete": func(h *harness) { h.key("D") }, "comment": func(h *harness) { h.key("c") },
	} {
		for size, w := range map[string]int{"wide": 160, "narrow": 80} {
			t.Run("classic/"+name+"/"+size, func(t *testing.T) { check(t, settings.KeymapClassic, "2-1-"+name, open, w) })
		}
	}
}

// A local section named over many lines does not push the question of a bulk change off
// the terminal.
func TestBulkQuestionStaysOnScreen(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		st := verbStore(t)
		ai := newDeskWriter(t, st, "mcp:claude", boardNow.Add(-time.Hour))
		memo := ai.project("計画")
		s := ai.section(memo, "やること"+strings.Repeat("\n", 60)+brokenLine)
		a := ai.task(desk.NewTask{ProjectGID: memo, SectionGID: s, Name: "一"})
		ai.task(desk.NewTask{ProjectGID: memo, SectionGID: s, Name: "二"})
		h := verbsOn(t, st, i18n.Ja, keymap, 100, 30, Deps{})
		h.openDeskProject("計画")
		h.m.selectInList(a)
		checkOneLineNames(t, h, 30)
		if keymap == settings.KeymapVerbs {
			h.key("M", "x")
		} else {
			h.key("*", "x")
		}
		h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
		checkOneLineNames(t, h, 30)
		if keymap == settings.KeymapClassic && (h.m.bulkAsk == nil || !strings.Contains(h.screen(), "(y/n)")) {
			t.Errorf("the question is not on the screen (asked: %v)\n%s", h.m.bulkAsk != nil, h.screen())
		}
	}
}

func TestLineName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"ふつうの  名前 │ 全角　": "ふつうの  名前 │ 全角　", // (as it is)
		"a\nb":           "a b", "a\r\n\n  b\tc\n": "a b c", "\n│ ☑ x": "☑ x", "": "",
	} {
		if got := lineName(in); got != want {
			t.Errorf("lineName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ansi.Strip(flat("a\r\nb\nc\rd")); got != "a b c d" {
		t.Errorf("flat: %q", got)
	}
}
