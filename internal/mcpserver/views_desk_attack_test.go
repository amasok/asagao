package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// deskViewsServer is viewsServer plus a local project 調査メモ with an open task due in 2
// days, an open one due in 30 days, a completed one due in 2 days and one without a date,
// and a local project 上げる sent to Asana.
func deskViewsServer(t *testing.T) (s *Server, path, memo, sent string) {
	t.Helper()
	s, path, st := deskViewsServerStore(t)
	memo, sent = seedDeskViews(t, st)
	return s, path, memo, sent
}

func deskViewsServerStore(t *testing.T) (*Server, string, *store.Store) {
	t.Helper()
	st := seedViews(t)
	path := filepath.Join(t.TempDir(), "views.toml")
	return &Server{app: wire.AgentUseCases(st), Views: config.ViewFile{Path: path},
		BackupDir: filepath.Join(filepath.Dir(path), "backups")}, path, st
}

func seedDeskViews(t *testing.T, st *store.Store) (memo, sent string) {
	t.Helper()
	ctx := context.Background()
	now := testNow // the server's clock
	day := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	var err error
	if memo, err = st.DeskCreateProject(ctx, desk.NewProject{Name: "調査メモ"}, desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	if sent, err = st.DeskCreateProject(ctx, desk.NewProject{Name: "上げる"}, desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	for _, nt := range []desk.NewTask{
		{ProjectGID: memo, Name: "今週の用事", DueOn: day(2)},
		{ProjectGID: memo, Name: "来月の用事", DueOn: day(30)},
		{ProjectGID: memo, Name: "済んだ用事", DueOn: day(2), Completed: true},
		{ProjectGID: memo, Name: "日付なしの用事"},
	} {
		if _, err := st.DeskCreateTask(ctx, nt, desk.ByTUI, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeskProjectSent(ctx, sent, "5555", desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	return memo, sent
}

func fileOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// Design.md 9 章 5, 3, 3b, 4 through MCP: save_view, list_tasks {view}, list_views and
// delete_view of a local project.
func TestDeskViewToolsEndToEnd(t *testing.T) {
	s, path, st := deskViewsServerStore(t)
	memo, sent := seedDeskViews(t, st)
	cs := connectEn(t, s)
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "調査メモ", "name": "今週", "mode": "calendar",
		"status": "due_week", "columns": []string{" Due "}, "where": "local"}, &saved)
	if saved.View.Project != memo || len(saved.View.Columns) != 1 || saved.View.Columns[0] != "due" || saved.View.Where != "local" {
		t.Fatalf("saved %+v", saved.View)
	}
	// (where local is kept: a local project's view may show its references too, Issue #313)
	if b := fileOf(t, path); !strings.Contains(b, "where") || strings.Contains(b, "Due") || !strings.Contains(b, memo) {
		t.Fatalf("views.toml:\n%s", b)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": memo, "name": "なし", "columns": []string{"none"}}, &saved)

	for _, proj := range []string{"調査メモ", memo} {
		var tasks TasksOutput
		mustCall(t, cs, "list_tasks", map[string]any{"project": proj, "view": "今週"}, &tasks)
		if tasks.Count != 1 || tasks.Tasks[0].Name != "今週の用事" {
			t.Fatalf("%s: view 今週: %+v", proj, tasks)
		}
	}

	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "調査メモ"}, &list)
	if len(list.Views) != 2 || !list.Views[0].Local || list.Views[0].Missing || list.Views[0].ProjectName != "調査メモ" || list.Views[1].Number != 2 {
		t.Fatalf("list %+v", list)
	}

	// a deleted local project's views: missing; a sent one's: missing and sent
	gone, err := st.DeskCreateProject(context.Background(), desk.NewProject{Name: "消す"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": gone, "name": "g"}, nil)
	if _, err := st.DeskDeleteProject(context.Background(), gone, desk.ByTUI, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	b := fileOf(t, path) + "\n[[view]]\nproject = \"" + sent + "\"\nname = \"s\"\n"
	if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "list_views", map[string]any{}, &list)
	got := map[string][3]bool{}
	for _, l := range list.Views {
		got[l.Name] = [3]bool{l.Local, l.Missing, l.Sent}
	}
	if got["g"] != [3]bool{true, true, false} || got["s"] != [3]bool{true, true, true} || got["今週"] != [3]bool{true, false, false} {
		t.Fatalf("flags %v", got)
	}
	wantError(t, cs, "save_view", map[string]any{"project": gone, "name": "again"}, "project")
	wantError(t, cs, "save_view", map[string]any{"project": sent, "name": "again"}, "project")
	// both can be deleted by their gids
	mustCall(t, cs, "delete_view", map[string]any{"project": gone, "name": "g"}, nil)
	mustCall(t, cs, "delete_view", map[string]any{"project": sent, "name": "s"}, nil)
	mustCall(t, cs, "delete_view", map[string]any{"project": "調査メモ", "name": "なし"}, nil)
}

// What a local project's view cannot have is refused, with the key in the error, and the
// file is not written (design.md 9 章 4).
func TestDeskViewToolsRefusals(t *testing.T) {
	s, path, memo, sent := deskViewsServer(t)
	cs := connectEn(t, s)
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"tags": []string{"急ぎ"}}, "tags"},
		{map[string]any{"tag_match": "all"}, "tag_match"},
		{map[string]any{"assignees": []string{"me"}}, "assignees"},
		{map[string]any{"fields": []string{"Priority=高"}}, "fields"},
		{map[string]any{"group_by": "assignee"}, "group_by"},
		{map[string]any{"group_by": "section"}, "group_by"},
		{map[string]any{"where": "github"}, "where"},
		{map[string]any{"columns": []string{"tags"}}, "columns"},
		{map[string]any{"columns": []string{"assignee"}}, "columns"},
		{map[string]any{"columns": []string{"due", "field:Priority"}}, "columns"},
	} {
		args := map[string]any{"project": memo, "name": "x"}
		for k, v := range tc.args {
			args[k] = v
		}
		msg := wantError(t, cs, "save_view", args, tc.want)
		if strings.ContainsAny(msg, "\x1b\x00") {
			t.Errorf("%v: control characters in %q", tc.args, msg)
		}
	}
	for _, p := range []string{
		sent, "desk:0000000000000000", "desk:XYZ", "desk:", "desk:8F3A1C0E5B7D2A94", "desk:8f3a1c0e5b7d2a94 ",
		"desk:8f3a1c0e5b7d2a94\x1b[2J", "desk:../../etc/passwd", "desk:8f3a1c0e5b7d2a940",
		"desk:" + strings.Repeat("0", 100),
	} {
		res := call(t, cs, "save_view", map[string]any{"project": p, "name": "x"}, nil)
		if !res.IsError {
			t.Errorf("saved to %q", p)
			continue
		}
		if m := toolError(res); strings.ContainsAny(m, "\x1b\x00") {
			t.Errorf("%q: control characters in %q", p, m)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused view wrote the file: %v\n%s", err, fileOf(t, path))
	}
}

// Nothing fills the 500-view limit through gids the store does not have: every save to
// one is refused (design.md 4 章).
func TestDeskViewToolsCannotFillTheLimit(t *testing.T) {
	s, path, _, _ := deskViewsServer(t)
	cs := connectEn(t, s)
	for i := range 30 {
		g := "desk:" + strings.Repeat("0", 15) + string("0123456789abcdef"[i%16])
		wantError(t, cs, "save_view", map[string]any{"project": g, "name": "v"}, "project")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("views.toml was written:\n%s", fileOf(t, path))
	}
}

// A hand-written local view with a key it cannot have makes the file unreadable: nothing
// is listed, saved or deleted (design.md 1.3).
func TestDeskViewToolsHandWrittenFile(t *testing.T) {
	s, path, memo, _ := deskViewsServer(t)
	cs := connectEn(t, s)
	file := "[[view]]\nproject = \"1001\"\nname = \"a\"\n\n[[view]]\nproject = \"" + memo + "\"\nname = \"b\"\ntags = [\"501\"]\n"
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, cs, "list_views", map[string]any{}, "tags")
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "c"}, "tags")
	wantError(t, cs, "delete_view", map[string]any{"project": "新居", "name": "a"}, "tags")
	if b := fileOf(t, path); b != file {
		t.Fatalf("the file changed:\n%s", b)
	}
}
