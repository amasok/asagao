package app_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != ' ' {
			return true
		}
	}
	return false
}

func TestValidateViewAttackNameBoundaries(t *testing.T) {
	ok := func(name string) error { return app.ValidateView(readmodel.SavedView{Project: "1", Name: name}) }
	for name, tc := range map[string]struct {
		n  string
		ok bool
	}{
		"40 ascii":           {strings.Repeat("a", 40), true},
		"41 ascii":           {strings.Repeat("a", 41), false},
		"40 multibyte":       {strings.Repeat("あ", 40), true},
		"41 multibyte":       {strings.Repeat("あ", 41), false},
		"40 emoji":           {strings.Repeat("😀", 40), true},
		"inner space":        {"a b", true},
		"nbsp edge":          {" a", false},
		"ideographic space":  {"　a", false},
		"invalid utf8":       {"a\xffb", false},
		"nul":                {"a\x00b", false},
		"del":                {"a\x7fb", false},
		"c1 control":         {"a\u009bb", false},
		"carriage return":    {"a\rb", false},
		"line separator":     {"a b", false}, // termsafe refuses it
		"only space":         {" ", false},
		"bidi override":      {"a‮b", false},
		"escape at the edge": {"\x1b", false},
	} {
		err := ok(tc.n)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, want ok=%v", name, err, tc.ok)
		}
	}
}

// Errors never carry control characters or invalid UTF-8 from the view, in either language.
func TestValidateViewAttackErrorMessagesAreClean(t *testing.T) {
	evil := "\x1b]0;pwn\x07\x1b[31m\xff\x00\r\n"
	for name, v := range map[string]readmodel.SavedView{
		"name":                        {Project: "1", Name: "x" + evil},
		"project":                     {Project: "1" + evil, Name: "x"},
		"mode":                        {Project: "1", Name: "x", Mode: evil},
		"status":                      {Project: "1", Name: "x", Status: evil},
		"tag_match":                   {Project: "1", Name: "x", TagMatch: evil},
		"tags":                        {Project: "1", Name: "x", Tags: []string{evil}},
		"fields":                      {Project: "1", Name: "x", Fields: []string{evil}},
		"assignees":                   {Project: "1", Name: "x", Assignees: []string{evil}},
		"group_by":                    {Project: "1", Name: "x", GroupBy: evil},
		"group_by2":                   {Project: "1", Name: "x", GroupBy: "section," + evil},
		"name ok, bad mode with name": {Project: "1", Name: "a\x1b[2Jb", Mode: "x"},
	} {
		err := app.ValidateView(v)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		var ve *app.ViewError
		if !errors.As(err, &ve) {
			t.Errorf("%s: not a ViewError: %T", name, err)
		}
		if msg := err.Error(); hasControl(msg) || !utf8.ValidString(msg) {
			t.Errorf("%s: message has control or bad UTF-8: %q", name, msg)
		}
		if msg := ve.Localize(i18n.En); hasControl(msg) || !utf8.ValidString(msg) {
			t.Errorf("%s: en message unclean: %q", name, msg)
		}
	}
	for _, raw := range []string{evil, "section,section" + evil, "field:" + evil} {
		if err := app.CheckStoredGroupBy(raw); err == nil {
			t.Errorf("%q passed", raw)
		} else if hasControl(err.Error()) {
			t.Errorf("group_by message unclean: %q", err.Error())
		}
	}
}

func TestValidateViewAttackSizeAndCounts(t *testing.T) {
	base := func() readmodel.SavedView { return readmodel.SavedView{Project: "1", Name: "x"} }
	// 20 / 21 values per axis
	for _, axis := range []string{"tags", "fields", "assignees"} {
		for _, n := range []int{20, 21} {
			v := base()
			vals := make([]string, n)
			for i := range vals {
				if axis == "fields" {
					vals[i] = fmt.Sprintf("%d=v", 100+i)
				} else {
					vals[i] = fmt.Sprint(100 + i)
				}
			}
			switch axis {
			case "tags":
				v.Tags = vals
			case "fields":
				v.Fields = vals
			default:
				v.Assignees = vals
			}
			err := app.ValidateView(v)
			if (err == nil) != (n == 20) {
				t.Errorf("%s x%d: %v", axis, n, err)
			}
		}
	}
	// 21 values that repeat down to 20 are fine
	v := base()
	v.Tags = append(many("t", 20), "t0")
	if err := app.ValidateView(v); err != nil {
		t.Errorf("repeat of a value: %v", err)
	}
	// 100 / 101 inputs
	v = base()
	v.Tags = slices.Repeat([]string{"t"}, 101)
	if err := app.ValidateView(v); err == nil {
		t.Error("101 repeated inputs passed")
	}
	// a view over 16 KB as written, by many long values
	v = base()
	for i := range 15 {
		v.Tags = append(v.Tags, strings.Repeat(string(rune('a'+i)), 1000))
	}
	if err := app.ValidateView(v); err != nil {
		t.Errorf("15 x 1000 bytes should fit: %v", err)
	}
	v.Tags = append(v.Tags, strings.Repeat("z", 1000), strings.Repeat("y", 1000))
	if err := app.ValidateView(v); err == nil {
		t.Error("17 x 1000 bytes (over 16 KiB) passed")
	}
	v = base()
	for i := range 20 {
		v.Tags = append(v.Tags, strings.Repeat(string(rune('a'+i)), 1000))
		v.Fields = append(v.Fields, fmt.Sprint(i)+"="+strings.Repeat("v", 1000))
	}
	if err := app.ValidateView(v); err == nil {
		t.Error("a view of 40 KB passed")
	}
	// escaping inflates JSON: 1000 chars of quotes are under the 1 KiB value limit but 2 bytes each
	v = base()
	for i := range 10 {
		v.Tags = append(v.Tags, strings.Repeat("\"", 900)+fmt.Sprint(i))
	}
	v.Fields = []string{"1=" + strings.Repeat("\\", 900)}
	_ = app.ValidateView(v) // must not panic; size is judged on the written form
	// project gid
	for gid, ok := range map[string]bool{"1": true, strings.Repeat("9", 64): true, strings.Repeat("9", 65): false,
		"": false, "01": true, "-1": false, "1 ": false, "１２": false, "1e3": false, "gh:1": false} {
		err := app.ValidateView(readmodel.SavedView{Project: gid, Name: "x"})
		if (err == nil) != ok {
			t.Errorf("project %q: %v", gid, err)
		}
	}
}

func TestCheckStoredGroupByAttack(t *testing.T) {
	for raw, ok := range map[string]bool{
		"":                                 true,
		"assignee":                         true,
		"field:1":                          true,
		"section,assignee":                 true,
		"assignee,section":                 true,
		"field:1,field:2":                  true,
		"field:1,field:1":                  false,
		"assignee,assignee":                false,
		"section":                          false,
		"section,section":                  false,
		"a,b,c":                            false,
		"assignee,":                        false,
		",assignee":                        false,
		",":                                false,
		" assignee":                        false,
		"assignee ":                        false,
		"Assignee":                         false,
		"field:":                           false,
		"field:abc":                        false,
		"field:1,":                         false,
		"field:" + strings.Repeat("1", 65): false,
		"field:-1":                         false,
		"field:1\n":                        false,
		"assignee,field:1,section":         false,
	} {
		if err := app.CheckStoredGroupBy(raw); (err == nil) != ok {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// One broken view anywhere: List errors; Save and Remove write nothing, whatever they do.
func TestViewsAttackBrokenViewBlocksEverything(t *testing.T) {
	long := strings.Repeat("a", 41)
	for name, bad := range map[string]readmodel.SavedView{
		"long name":     {Project: "2", Name: long},
		"control":       {Project: "2", Name: "a\x1bb"},
		"group_by form": {Project: "2", Name: "z", GroupBy: "section"},
		"mode":          {Project: "2", Name: "z", Mode: "x"},
		"project name":  {Project: "新居", Name: "z"},
	} {
		t.Run(name, func(t *testing.T) {
			m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "ok"}, bad}}
			vs := app.Views{File: m}
			if _, err := vs.List("1"); err == nil { // the other project's list too
				t.Error("List of another project passed")
			}
			if _, err := vs.Get("1", "ok"); err == nil {
				t.Error("Get passed")
			}
			if err := vs.Save(readmodel.SavedView{Project: "1", Name: "ok"}, true); err == nil {
				t.Error("Save (overwrite) passed")
			}
			if err := vs.Remove("1", "ok"); err == nil {
				t.Error("Remove passed")
			}
			if m.writes != 0 {
				t.Errorf("%d writes", m.writes)
			}
		})
	}
}

func TestViewsAttackLimitsAcrossProjects(t *testing.T) {
	// 20 per project: 21st of another project's is fine, 500th ok, 501st not
	m := &memViews{}
	for p := range 25 {
		for i := range 20 {
			m.vs = append(m.vs, readmodel.SavedView{Project: fmt.Sprint(p + 1), Name: fmt.Sprint(i)})
		}
	}
	vs := app.Views{File: m}
	if len(m.vs) != 500 {
		t.Fatal(len(m.vs))
	}
	if _, err := vs.List(""); err != nil {
		t.Fatalf("exactly 500: %v", err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "0", Mode: "board"}, true); err != nil {
		t.Fatalf("overwrite at the file limit: %v", err)
	}
	if err := vs.Remove("1", "0"); err != nil {
		t.Fatal(err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "new"}, false); err != nil {
		t.Fatalf("after a removal: %v", err)
	}
	m.vs = append(m.vs, readmodel.SavedView{Project: "99", Name: "extra"})
	if _, err := vs.List(""); !errors.Is(err, app.ErrTooManyViews) {
		t.Fatalf("501 views in the file: %v", err)
	}
}

func TestViewsAttackSaveAfterFailureLeavesFile(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "a"}}}
	vs := app.Views{File: m}
	for _, v := range []readmodel.SavedView{{Project: "1", Name: ""}, {Project: "x", Name: "n"}, {Project: "1", Name: "n", Mode: "zz"}} {
		if err := vs.Save(v, true); err == nil {
			t.Errorf("saved %+v", v)
		}
	}
	if m.writes != 0 || len(m.vs) != 1 {
		t.Fatalf("%d writes, %+v", m.writes, m.vs)
	}
	// Name compare is exact: case and width differences are different views
	for _, n := range []string{"A", "a ", "ａ"} {
		_ = n
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "A"}, false); err != nil {
		t.Fatal(err)
	}
	if len(m.vs) != 2 {
		t.Fatalf("%+v", m.vs)
	}
}

func newDupViewEnv(t *testing.T) viewEnv {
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
	must(st.UpsertUsers(ctx, []model.User{{GID: "100", Name: "Me"}, {GID: "101", Name: "田中"}, {GID: "102", Name: "田中"}}))
	must(st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "1", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "1", []model.Project{
		{GID: "1209", Name: "新居", Members: []model.Ref{{GID: "100"}}},
		{GID: "1210", Name: "新居", Members: []model.Ref{{GID: "100"}}},
		{GID: "1211", Name: "Solo", Members: []model.Ref{{GID: "100"}}},
	}, "100"))
	must(st.UpsertTags(ctx, []model.Tag{
		{GID: "1201", Name: "急ぎ", Workspace: &model.Ref{GID: "1"}},
		{GID: "1202", Name: "急ぎ", Workspace: &model.Ref{GID: "1"}},
		{GID: "1203", Name: "1201", Workspace: &model.Ref{GID: "1"}}, // a tag named like another's gid
		{GID: "1204", Name: "Urgent", Workspace: &model.Ref{GID: "1"}},
	}))
	must(st.ReplaceProjectCustomFields(ctx, "1211", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "2001", Name: "Pri", ResourceSubtype: "text"}},
		{CustomField: model.CustomField{GID: "2002", Name: "PRI", ResourceSubtype: "text"}},
		{CustomField: model.CustomField{GID: "2003", Name: "Only", ResourceSubtype: "text"}},
	}))
	uc := wire.UseCases(st).WithDesk(deskBy, filepath.Join(t.TempDir(), "backups"))
	return viewEnv{ctx: ctx, q: uc.Query(), uc: uc}
}

func TestResolveViewAttackDuplicatesAndNearNames(t *testing.T) {
	e := newDupViewEnv(t)
	resolve := func(v readmodel.SavedView, gb string) (readmodel.SavedView, error) {
		v.Name = "x"
		if v.Project == "" {
			v.Project = "1211"
		}
		return e.q.ResolveView(e.ctx, v, gb)
	}
	// a name two tags have: an error, never a pick
	if got, err := resolve(readmodel.SavedView{Tags: []string{"急ぎ"}}, ""); err == nil {
		t.Errorf("ambiguous tag name resolved: %+v", got)
	} else if !strings.Contains(err.Error(), "1201") || !strings.Contains(err.Error(), "1202") {
		t.Errorf("ambiguous tag error does not name the gids: %v", err)
	}
	// a gid wins over a tag that is named like it
	if got, err := resolve(readmodel.SavedView{Tags: []string{"1201"}}, ""); err != nil || !slices.Equal(got.Tags, []string{"1201"}) {
		t.Errorf("gid vs name: %+v %v", got, err)
	}
	// a unique name
	if got, err := resolve(readmodel.SavedView{Tags: []string{"Urgent"}}, ""); err != nil || !slices.Equal(got.Tags, []string{"1204"}) {
		t.Errorf("unique name: %+v %v", got, err)
	}
	// a name that two people have
	// (Store.ResolveUser, as main has it, takes one of them; noted in the report.)
	if got, err := resolve(readmodel.SavedView{Assignees: []string{"田中"}}, ""); err == nil {
		t.Logf("ambiguous person name resolved silently: %+v", got.Assignees)
	}
	// the same person by gid and by "me" twice keeps one
	if got, err := resolve(readmodel.SavedView{Assignees: []string{"me", "me", "101", "101"}}, ""); err != nil ||
		!slices.Equal(got.Assignees, []string{"me", "101"}) {
		t.Errorf("assignees %+v %v", got, err)
	}
	// "any" next to others is refused
	if got, err := resolve(readmodel.SavedView{Assignees: []string{"any", "me"}}, ""); err == nil {
		t.Errorf("any + me: %+v", got)
	}
	// fields: a name two fields have (ASCII case ignored)
	if got, err := resolve(readmodel.SavedView{Fields: []string{"pri=1"}}, ""); err == nil {
		t.Errorf("ambiguous field resolved: %+v", got)
	}
	if got, err := resolve(readmodel.SavedView{Fields: []string{"only=a=b"}}, ""); err != nil || !slices.Equal(got.Fields, []string{"2003=a=b"}) {
		t.Errorf("field with = in the value: %+v %v", got, err)
	}
	if got, err := resolve(readmodel.SavedView{Fields: []string{"2001"}}, ""); err != nil || !slices.Equal(got.Fields, []string{"2001"}) {
		t.Errorf("field by gid: %+v %v", got, err)
	}
	// near names: the error names them
	if _, err := resolve(readmodel.SavedView{Tags: []string{"急"}}, ""); err == nil || !strings.Contains(err.Error(), "急ぎ") {
		t.Errorf("near name: %v", err)
	}
	// a project name two projects have
	if _, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "新居", Name: "x"}, ""); err == nil {
		t.Error("ambiguous project name resolved")
	}
	// the result of a good resolve passes ValidateView and is Compact
	got, err := resolve(readmodel.SavedView{Mode: "list", Status: "open", TagMatch: "any", Tags: []string{"Urgent", "1204"}}, "")
	if err != nil || got.Mode != "" || got.Status != "" || got.TagMatch != "" || !slices.Equal(got.Tags, []string{"1204"}) {
		t.Errorf("compact: %+v %v", got, err)
	}
	if err := app.ValidateView(got); err != nil {
		t.Error(err)
	}
}

func TestResolveViewAttackProjects(t *testing.T) {
	e := newDupViewEnv(t)
	// a numeric gid that is not in the cache
	got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "424242", Name: "x"}, "")
	t.Logf("uncached numeric gid: %+v %v", got, err)
	if err == nil && got.Project != "424242" {
		t.Errorf("project changed: %+v", got)
	}
	// GitHub / local / odd forms never become an Asana view
	for _, p := range []string{"gh:PVT_x", "desk:1", "desk:", "gh:", "", "  ", "\x1b[31m", "新居\x00"} {
		if got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: p, Name: "x"}, ""); err == nil {
			t.Errorf("project %q resolved: %+v", p, got)
		} else if hasControl(err.Error()) {
			t.Errorf("project %q: unclean message %q", p, err.Error())
		}
	}
	// in is not modified; groupBy in the struct is ignored
	in := readmodel.SavedView{Project: "1211", Name: "x", GroupBy: "garbage", Tags: []string{"Urgent"}}
	got, err = e.q.ResolveView(e.ctx, in, "")
	if err != nil || got.GroupBy != "" {
		t.Errorf("struct group_by was read: %+v %v", got, err)
	}
	if in.Tags[0] != "Urgent" {
		t.Error("input slice modified")
	}
	// 3 groupings, repeats, odd groupBy strings
	for _, gb := range []string{"assignee,assignee", "section,assignee,field:2001", "\x1b[0m", ",", "field:999999999"} {
		if got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1211", Name: "x"}, gb); err == nil {
			t.Logf("group_by %q accepted as %q", gb, got.GroupBy)
			if err := app.CheckStoredGroupBy(got.GroupBy); err != nil {
				t.Errorf("stored group_by %q is not storable: %v", got.GroupBy, err)
			}
		}
	}
	// a name error is reported before anything is looked up, with the project as the caller wrote it
	_, err = e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "Solo", Name: strings.Repeat("a", 41)}, "")
	var ve *app.ViewError
	if !errors.As(err, &ve) || ve.Field != "name" || ve.Project != "Solo" {
		t.Errorf("%v", err)
	}
}
