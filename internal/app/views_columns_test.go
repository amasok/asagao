package app_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #271 design-views.md 2.1: a view's columns are the words or field:<name or gid>,
// at most 33 (30 fields), each at most 120 bytes, none alone, none twice.
func TestValidateViewColumns(t *testing.T) {
	fields := func(n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("field:%d", 1000+i))
		}
		return out
	}
	for _, cols := range [][]string{
		nil, {"none"}, {"due"}, {"tags", "assignee", "due"}, {"field:見積もり", "field:1203"},
		append([]string{"assignee", "due", "tags"}, fields(30)...),
		{"field:" + strings.Repeat("a", 114)}, // 120 bytes
	} {
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: cols}); err != nil {
			t.Errorf("%q: %v", cols, err)
		}
	}
	const (
		many    = "列は 33 個まで (フィールドは 30 個まで) です"
		long    = "列の名前は 120 バイトまでです"
		control = "制御文字や見えない文字を含められません"
		form    = "列は assignee・due・tags・none・field:<名前か gid> のどれかにしてください"
		none    = "none はほかの列と一緒に書けません"
		twice   = "を 2 回書いています"
	)
	for name, tc := range map[string]struct {
		cols []string
		msg  string
	}{
		"34 columns":     {append(append([]string{"assignee", "due", "tags"}, fields(30)...), "field:x"), many},
		"31 fields":      {fields(31), many},
		"121 bytes":      {[]string{"field:" + strings.Repeat("a", 115)}, long},
		"escape":         {[]string{"field:a\x1b[31m"}, control},
		"tab":            {[]string{"field:a\tb"}, control},
		"newline":        {[]string{"due\n"}, control},
		"broken utf-8":   {[]string{"field:\xff"}, control},
		"unknown":        {[]string{"foo"}, form},
		"capitals":       {[]string{"Due"}, form},
		"field: empty":   {[]string{"field:"}, form},
		"field: spaces":  {[]string{"field: 見積もり"}, form},
		"field: trailer": {[]string{"field:見積もり "}, form},
		"none and due":   {[]string{"none", "due"}, none},
		"due and none":   {[]string{"due", "none"}, none},
		"twice":          {[]string{"due", "tags", "due"}, `列 "due" ` + twice},
		"field twice":    {[]string{"field:1203", "field:1203"}, `列 "field:1203" ` + twice},
	} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: tc.cols})
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "columns" {
			t.Errorf("%s: err %v, want a ViewError of columns", name, err)
			continue
		}
		if msg := ve.Localize(i18n.Ja); !strings.Contains(msg, tc.msg) {
			t.Errorf("%s: %q, want %q", name, msg, tc.msg)
		}
	}
}

// The value an error repeats is cut to 64 bytes, its control characters removed.
func TestValidateViewColumnsEcho(t *testing.T) {
	long := "x" + strings.Repeat("あ", 39) // 118 bytes
	for _, c := range []string{long, "a​‮x"} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: []string{c}})
		if err == nil {
			t.Fatalf("%q: no error", c)
		}
		msg := err.Error()
		if strings.ContainsAny(msg, "\x1b‮") {
			t.Errorf("control characters in %q", msg)
		}
		if c == long && (strings.Contains(msg, strings.Repeat("あ", 22)) || !strings.Contains(msg, "x"+strings.Repeat("あ", 20))) {
			t.Errorf("not cut at 64 bytes: %q", msg)
		}
	}
}

type columnsEnv struct {
	ctx context.Context
	q   app.Query
}

// newColumnsEnv is a cache with the project 1209 (fields 1203 Priority, 1204 見積もり,
// 1205 見積もり again) and 1210, whose fields are not fetched.
func newColumnsEnv(t *testing.T) columnsEnv {
	t.Helper()
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "100"))
	must(st.UpsertUsers(ctx, []model.User{{GID: "100", Name: "Me"}}))
	must(st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "1", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "1", []model.Project{
		{GID: "1209", Name: "新居", Members: []model.Ref{{GID: "100"}}},
		{GID: "1210", Name: "旅行", Members: []model.Ref{{GID: "100"}}},
	}, "100"))
	must(st.ReplaceProjectCustomFields(ctx, "1209", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "1203", Name: "Priority", ResourceSubtype: "enum"}},
		{CustomField: model.CustomField{GID: "1204", Name: "見積もり", ResourceSubtype: "number"}},
		{CustomField: model.CustomField{GID: "1206", Name: "メモ", ResourceSubtype: "text"}},
	}))
	return columnsEnv{ctx: ctx, q: wire.UseCases(st).Query()}
}

// ResolveView reads the words in any ASCII case with spaces around, and names a field by
// its gid; nil and [] are no columns.
func TestResolveViewColumns(t *testing.T) {
	e := newColumnsEnv(t)
	for _, tc := range []struct {
		in, want []string
	}{
		{nil, nil},
		{[]string{}, nil},
		{[]string{" Due ", "TAGS"}, []string{"due", "tags"}},
		{[]string{"None"}, []string{"none"}},
		{[]string{"FIELD:見積もり", "field:priority", "field:1206"}, []string{"field:1204", "field:1203", "field:1206"}},
	} {
		got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "新居", Name: "x", Columns: tc.in}, "")
		if err != nil || !slices.Equal(got.Columns, tc.want) || (tc.want == nil && got.Columns != nil) {
			t.Errorf("%q: %q %v, want %q", tc.in, got.Columns, err, tc.want)
		}
	}
}

func TestResolveViewColumnsErrors(t *testing.T) {
	e := newColumnsEnv(t)
	many := make([]string, app.MaxViewColumns+1)
	for i := range many {
		many[i] = "a\x1b" // the count is checked first
	}
	for name, tc := range map[string]struct {
		project string
		cols    []string
		has     string
	}{
		"not found":         {"1209", []string{"field:予算"}, "予算"},
		"unknown word":      {"1209", []string{"foo"}, "foo"},
		"name and gid":      {"1209", []string{"field:priority", "field:1203"}, "field:1203"},
		"not fetched":       {"1210", []string{"due", "field:1203"}, "まだ取れていない"},
		"many, any project": {"999", many, "33"},
	} {
		_, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: tc.project, Name: "x", Columns: tc.cols}, "")
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "columns" {
			t.Errorf("%s: err %v, want a ViewError of columns", name, err)
			continue
		}
		if msg := ve.Localize(i18n.Ja); !strings.Contains(msg, tc.has) {
			t.Errorf("%s: %q, want %q in it", name, msg, tc.has)
		}
	}
	// a project whose fields are not fetched takes the words
	got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1210", Name: "x", Columns: []string{"due"}}, "")
	if err != nil || !slices.Equal(got.Columns, []string{"due"}) {
		t.Errorf("not fetched, words: %q %v", got.Columns, err)
	}
}

// A name two fields of the project have is an error naming their gids.
func TestResolveViewColumnsAmbiguous(t *testing.T) {
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	if err := st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "1", Name: "WS"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "1", []model.Project{{GID: "1209", Name: "新居"}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProjectCustomFields(ctx, "1209", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "1204", Name: "見積もり", ResourceSubtype: "number"}},
		{CustomField: model.CustomField{GID: "1205", Name: "見積もり", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	q := wire.UseCases(st).Query()
	_, err := q.ResolveView(ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"field:見積もり"}}, "")
	var ve *app.ViewError
	if !errors.As(err, &ve) || ve.Field != "columns" || !strings.Contains(err.Error(), "1204, 1205") {
		t.Fatalf("err %v, want the two gids", err)
	}
	got, err := q.ResolveView(ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"field:1205"}}, "")
	if err != nil || !slices.Equal(got.Columns, []string{"field:1205"}) {
		t.Fatalf("by gid: %q %v", got.Columns, err)
	}
}
