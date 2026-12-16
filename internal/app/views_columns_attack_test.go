package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Zero-width, bidi, C1, DEL and broken UTF-8 in a column are refused, and no error repeats them.
func TestValidateViewColumnsAttackUnsafeCharacters(t *testing.T) {
	for name, c := range map[string]string{
		"bidi override":  "field:a‮b",
		"bidi isolate":   "field:a⁦b",
		"c1":             "field:a\u009bb",
		"del":            "field:a\x7fb",
		"nul":            "field:a\x00b",
		"line separator": "field:a b",
		"osc":            "field:\x1b]0;pwn\x07",
		"truncated utf8": "field:\xe3\x81",
		"word + escape":  "due\x1b",
	} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: []string{c}})
		if err == nil {
			t.Errorf("%s: accepted %q", name, c)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			var ve *app.ViewError
			msg := err.Error()
			if errors.As(err, &ve) {
				msg = ve.Localize(l)
			}
			if !utf8.ValidString(msg) || strings.ContainsAny(msg, "\x1b\x07\x00\x7f​‍‮⁦\u009b ") {
				t.Errorf("%s: unsafe error %q", name, msg)
			}
		}
	}
}

// A value an error repeats is at most 64 bytes (plus the ellipsis, if any), whatever its length,
// for every error that repeats one.
func TestValidateViewColumnsAttackEchoCut(t *testing.T) {
	big := strings.Repeat("あ", 39) // 117 bytes: under 120
	for name, cols := range map[string][]string{
		"form":  {big},
		"twice": {"field:" + big[:100], "field:" + big[:100]},
	} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: cols})
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		if n := strings.Count(err.Error(), "あ"); n > 22 {
			t.Errorf("%s: %d characters echoed: %q", name, n, err)
		}
	}
}

// A huge column or array is refused before anything is parsed or the cache is read: with no
// store at all (zero Query) it must still be an error, not a panic or a hang.
func TestResolveViewColumnsAttackHugeInput(t *testing.T) {
	var q app.Query // no cache: reading it would panic
	for name, cols := range map[string][]string{
		"1M-element array": slices.Repeat([]string{"field:x"}, 1<<20),
		"34 elements":      slices.Repeat([]string{"due"}, app.MaxViewColumns+1),
		"10MB column":      {"field:" + strings.Repeat("a", 10<<20)},
		"many huge":        slices.Repeat([]string{strings.Repeat("あ", 1<<16)}, 33),
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panic (the cache was read?) %v", name, r)
				}
			}()
			_, err := q.ResolveView(context.Background(), readmodel.SavedView{Project: "1209", Name: "x", Columns: cols}, "")
			var ve *app.ViewError
			if !errors.As(err, &ve) || ve.Field != "columns" {
				t.Errorf("%s: err %v", name, err)
				return
			}
			if len(err.Error()) > 1000 {
				t.Errorf("%s: error of %d bytes", name, len(err.Error()))
			}
		}()
	}
}

// Capitals and spaces: FIELD: and Field: are fields, a space after field: or before the
// colon is not; the name keeps its case in the written value only as a gid.
func TestResolveViewColumnsAttackCaseAndSpace(t *testing.T) {
	e := newColumnsEnv(t)
	for _, tc := range []struct {
		in   string
		want string // "" an error
	}{
		{"FIELD:1203", "field:1203"},
		{"Field:Priority", "field:1203"},
		{"fIeLd:PRIORITY", "field:1203"},
		{"  field:1203\t", "field:1203"},
		{"field: 1203", ""},
		{"field :1203", ""},
		{"field: 1203", ""},
		{"field:　1203", ""},
		{"field:1203  ", "field:1203"}, // trimmed at the end by TrimSpace
		{"field:", ""},
		{"FIELD:", ""},
		{"fieldx:1203", ""},
		{"ｆｉｅｌｄ:1203", ""},
		{"ＤＵＥ", ""},
		{"DUE ", "due"},
		{"Assignee", "assignee"},
		{"NONE", "none"},
		{"field:ｐriority", ""}, // fullwidth p is not folded
		{"field:PRIORITY", "field:1203"},
	} {
		got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{tc.in}}, "")
		switch {
		case tc.want == "" && err == nil:
			t.Errorf("%q: accepted as %q", tc.in, got.Columns)
		case tc.want != "" && (err != nil || !slices.Equal(got.Columns, []string{tc.want})):
			t.Errorf("%q: %q %v, want %q", tc.in, got.Columns, err, tc.want)
		}
	}
}

// The input slice of the caller is not changed by ResolveView.
func TestResolveViewColumnsAttackInputNotMutated(t *testing.T) {
	e := newColumnsEnv(t)
	in := []string{" DUE ", "FIELD:priority"}
	_, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: in}, "")
	if err != nil || !slices.Equal(in, []string{" DUE ", "FIELD:priority"}) {
		t.Fatalf("%q %v", in, err)
	}
}

// A field whose name is another field's gid: the gid wins, and two fields of the same name
// differing only in ASCII case are ambiguous.
func TestResolveViewColumnsAttackNameLooksLikeGID(t *testing.T) {
	e := newColumnsEnv(t) // 1203 Priority, 1204 見積もり, 1206 メモ
	// "field:1203" is the gid, not a name
	got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"field:1203", "field:メモ"}}, "")
	if err != nil || !slices.Equal(got.Columns, []string{"field:1203", "field:1206"}) {
		t.Fatalf("%q %v", got.Columns, err)
	}
	// the same field by name and by gid in two spellings is a repeat
	for _, cols := range [][]string{
		{"field:Priority", "FIELD:PRIORITY"},
		{"field:1203", "field:priority"},
		{"field:priority", "field:1203"},
	} {
		if _, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: cols}, ""); err == nil {
			t.Errorf("%q: accepted a repeat", cols)
		}
	}
}

// The columns beside a word are kept in the given order, and none is only alone, even
// after the names are resolved.
func TestResolveViewColumnsAttackOrderAndNone(t *testing.T) {
	e := newColumnsEnv(t)
	got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"tags", "field:メモ", "assignee", "field:priority", "due"}}, "")
	if want := []string{"tags", "field:1206", "assignee", "field:1203", "due"}; err != nil || !slices.Equal(got.Columns, want) {
		t.Fatalf("%q %v", got.Columns, err)
	}
	if _, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"NONE", "due"}}, ""); err == nil {
		t.Error("none with due accepted")
	}
	if _, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"none", "none"}}, ""); err == nil {
		t.Error("none twice accepted")
	}
}

// Same and Conditions see the columns and their order; [] and nil are the same.
func TestViewColumnsAttackSameAndCompact(t *testing.T) {
	a := readmodel.SavedView{Project: "1", Name: "a", Columns: []string{"due", "tags"}}
	b := readmodel.SavedView{Project: "1", Name: "b", Columns: []string{"tags", "due"}}
	if a.Same(b) {
		t.Error("the order of columns is shown: not the same")
	}
	if !a.Same(readmodel.SavedView{Project: "1", Name: "c", Columns: []string{"due", "tags"}}) {
		t.Error("same columns are the same")
	}
	none := readmodel.SavedView{Project: "1", Name: "n", Columns: []string{"none"}}
	if none.Same(readmodel.SavedView{Project: "1", Name: "n"}) || none.Same(readmodel.SavedView{Project: "1", Name: "n", Columns: []string{}}) {
		t.Error(`["none"] is not the project's choice`)
	}
	if !(readmodel.SavedView{Project: "1", Columns: []string{}}).Same(readmodel.SavedView{Project: "1"}) {
		t.Error("[] and nil are the same")
	}
	if c := (readmodel.SavedView{Project: "1", Columns: []string{}}).Compact(); c.Columns != nil {
		t.Errorf("[] compacts to %#v", c.Columns)
	}
	if got := slices.Contains(a.Conditions(), "columns=due,tags"); !got {
		t.Errorf("conditions %q", a.Conditions())
	}
	if got := (readmodel.SavedView{Project: "1", Columns: []string{}}).Conditions(); len(got) != 0 {
		t.Errorf("[] has conditions %q", got)
	}
}

// A hand-written views.toml with bad columns is a file that cannot be read: List, Get,
// Save and Remove fail and the file is not touched, for every kind of mistake.
func TestViewsColumnsAttackHandWrittenFile(t *testing.T) {
	huge := strings.Repeat(`"due", `, 40)
	for name, body := range map[string]string{
		"unknown word":     `columns = ["foo"]`,
		"capital word":     `columns = ["Due"]`,
		"none and due":     `columns = ["none", "due"]`,
		"repeat":           `columns = ["due", "due"]`,
		"empty field":      `columns = ["field:"]`,
		"spaced field":     `columns = ["field: 1203"]`,
		"empty string":     `columns = [""]`,
		"34 words":         `columns = [` + huge + `]`,
		"escape":           `columns = ["field:a\u001b[31m"]`,
		"bidi":             `columns = ["field:a‮b"]`,
		"121 bytes":        `columns = ["field:` + strings.Repeat("a", 115) + `"]`,
		"a string":         `columns = "due"`,
		"a number":         `columns = [1]`,
		"a table":          `columns = { a = 1 }`,
		"mixed":            `columns = ["due", 1]`,
		"field repeat gid": `columns = ["field:1203", "field:1203"]`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "views.toml")
			src := "[[view]]\nproject = \"1\"\nname = \"ok\"\n\n[[view]]\nproject = \"1\"\nname = \"bad\"\n" + body + "\n"
			if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			vs := app.Views{File: config.ViewFile{Path: path}}
			if _, err := vs.List(""); err == nil {
				t.Error("List read the file")
			}
			if _, err := vs.List("2"); err == nil {
				t.Error("List of another project read the file")
			}
			if _, err := vs.Get("1", "ok"); err == nil {
				t.Error("Get read the file")
			}
			if err := vs.Save(readmodel.SavedView{Project: "2", Name: "new"}, false); err == nil {
				t.Error("Save wrote over the file")
			}
			if err := vs.Save(readmodel.SavedView{Project: "1", Name: "ok", Mode: "board"}, true); err == nil {
				t.Error("Save (overwrite) wrote over the file")
			}
			if err := vs.Remove("1", "ok"); err == nil {
				t.Error("Remove wrote over the file")
			}
			if after, _ := os.ReadFile(path); string(after) != src {
				t.Errorf("the file was changed:\n%s", after)
			}
		})
	}
}

// A good hand-written file (a field by name, ["none"]) is read, and a save of another view
// keeps its columns as written.
func TestViewsColumnsAttackHandWrittenFileKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	src := "[[view]]\nproject = \"1\"\nname = \"a\"\ncolumns = [\"field:見積もり\", \"due\"]\n\n[[view]]\nproject = \"1\"\nname = \"n\"\ncolumns = [\"none\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	vs := app.Views{File: config.ViewFile{Path: path}}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "c", Columns: []string{"tags"}}, false); err != nil {
		t.Fatal(err)
	}
	got, err := vs.List("1")
	if err != nil || len(got) != 3 ||
		!slices.Equal(got[0].Columns, []string{"field:見積もり", "due"}) ||
		!slices.Equal(got[1].Columns, []string{"none"}) || !slices.Equal(got[2].Columns, []string{"tags"}) {
		t.Fatalf("%+v %v", got, err)
	}
}

// Save and Replace through Views refuse columns that ValidateView refuses (a caller that
// skipped ResolveView), writing nothing.
func TestViewsColumnsAttackSaveRefusesBadColumns(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "a", Columns: []string{"due"}}}}
	vs := app.Views{File: m}
	for _, cols := range [][]string{{"DUE"}, {"none", "due"}, {"field: x"}, {"x\x1b"}, slices.Repeat([]string{"due"}, 40)} {
		if err := vs.Save(readmodel.SavedView{Project: "1", Name: "a", Columns: cols}, true); err == nil {
			t.Errorf("Save accepted %q", cols)
		}
		if err := vs.Replace(readmodel.SavedView{Project: "1", Name: "a", Columns: cols}); err == nil {
			t.Errorf("Replace accepted %q", cols)
		}
	}
	if m.writes != 0 || !slices.Equal(m.vs[0].Columns, []string{"due"}) {
		t.Fatalf("%d writes, %+v", m.writes, m.vs)
	}
	// [] saved is nil in the file (the view does not choose)
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "a", Columns: []string{}}, true); err != nil || m.vs[0].Columns != nil {
		t.Fatalf("%v %#v", err, m.vs[0].Columns)
	}
}
