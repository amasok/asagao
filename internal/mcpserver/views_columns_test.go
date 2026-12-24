package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #271: save_view keeps columns (fields by gid), list_views shows them, an unknown
// column is an error, and [] writes no key (the view does not choose).
func TestViewColumns(t *testing.T) {
	st := seedViews(t)
	if err := st.ReplaceProjectCustomFields(context.Background(), "1001", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "1203", Name: "見積もり", ResourceSubtype: "number"}},
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "views.toml")
	s := &Server{app: wire.AgentUseCases(st), Views: config.ViewFile{Path: path}, BackupDir: filepath.Join(filepath.Dir(path), "backups")}
	cs := connectEn(t, s)

	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "今日", "columns": []string{" TAGS", "field:見積もり", "due"}}, &saved)
	if want := []string{"tags", "field:1203", "due"}; !slices.Equal(saved.View.Columns, want) {
		t.Fatalf("saved %q, want %q", saved.View.Columns, want)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "空", "columns": []string{}}, nil)

	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "新居"}, &list)
	cols := map[string][]string{}
	for _, v := range list.Views {
		cols[v.Name] = v.Columns
	}
	if !slices.Equal(cols["今日"], []string{"tags", "field:1203", "due"}) || cols["空"] != nil {
		t.Errorf("list_views: %q", cols)
	}
	b, _ := os.ReadFile(path)
	if strings.Count(string(b), "columns") != 1 {
		t.Errorf("file ([] is not written):\n%s", b)
	}

	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "x", "columns": []string{"foo"}}, "column")
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "x", "columns": []string{"field:予算"}}, "予算")
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "x", "columns": []string{"field:見積もり", "field:1203"}}, "twice")
	if after, _ := os.ReadFile(path); string(after) != string(b) {
		t.Errorf("a refused view was written:\n%s", after)
	}
}
