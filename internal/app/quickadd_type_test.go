package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Quick add's type:<種類> (Issue #280 段 2, design.md 6 章).

var quickTypes = []readmodel.CustomTypeView{
	{GID: "ct-bug", Name: "Bug"},
	{GID: "ct-req", Name: "要望"},
	{GID: "ct-space", Name: "Two Words"}, // cannot be typed as one word
}

func TestParseQuickAddType(t *testing.T) {
	c := quickCands
	c.Types = quickTypes
	for _, tc := range []struct {
		in                            string
		name, subtype, custom, unread string
		due                           string
	}{
		{in: "β版リリース type:milestone", name: "β版リリース", subtype: "milestone"},
		{in: "β版リリース 12/25 type:milestone", name: "β版リリース 12/25", subtype: "milestone"}, // "12/25" is not a date ParseDue reads
		{in: "β版リリース 明日 type:マイルストーン", name: "β版リリース", subtype: "milestone", due: "2026-11-17"},
		{in: "β版リリース type:milestone 明日", name: "β版リリース", subtype: "milestone", due: "2026-11-17"},
		{in: "見る type:承認", name: "見る", subtype: "approval"},
		{in: "見る type:approval", name: "見る", subtype: "approval"},
		{in: "見る type:task", name: "見る", subtype: "default_task"},
		{in: "直す type:Bug", name: "直す", subtype: "custom", custom: "ct-bug"},
		{in: "直す type:bug", name: "直す", subtype: "custom", custom: "ct-bug"}, // case does not matter
		{in: "直す type:要望", name: "直す", subtype: "custom", custom: "ct-req"},
		{in: "直す type:ct-bug", name: "直す", subtype: "custom", custom: "ct-bug"}, // by gid
		// not read: stays in the name, and reading stops there
		{in: "β版 type:foo", name: "β版 type:foo", unread: "type:foo"},
		{in: "β版 type:", name: "β版 type:", unread: "type:"},
		{in: "β版 type:custom", name: "β版 type:custom", unread: "type:custom"},
		{in: "β版 明日 type:foo", name: "β版 明日 type:foo", unread: "type:foo"},
		// two: the one nearer the end is used, the other stops the reading
		{in: "β版 type:approval type:milestone", name: "β版 type:approval", subtype: "milestone", unread: "type:approval"},
		// the first word is always the name; in the middle it is not read
		{in: "type:milestone", name: "type:milestone"},
		{in: "type:milestone の件 明日", name: "type:milestone の件", due: "2026-11-17"},
	} {
		r := ParseQuickAdd(tc.in, now, c)
		if r.Name != tc.name || r.Subtype != tc.subtype || r.CustomType != tc.custom || r.Unread != tc.unread || r.Due != tc.due {
			t.Errorf("%q: name %q subtype %q custom %q unread %q due %q", tc.in, r.Name, r.Subtype, r.CustomType, r.Unread, r.Due)
		}
	}
}

// Without the project's types (My Tasks, a subtask), a custom type's name is not read.
func TestParseQuickAddTypeNoProject(t *testing.T) {
	r := ParseQuickAdd("直す type:Bug", now, quickCands)
	if r.Subtype != "" || r.Unread != "type:Bug" || r.Name != "直す type:Bug" {
		t.Errorf("%+v", r)
	}
	if r := ParseQuickAdd("β版 type:milestone", now, quickCands); r.Subtype != "milestone" {
		t.Errorf("%+v", r)
	}
}

func TestQuickAddTypeSummary(t *testing.T) {
	c := quickCands
	c.Types = append(slices.Clone(quickTypes), readmodel.CustomTypeView{GID: "ct-evil", Name: "evil\x1b[2J"})
	for _, tc := range []struct {
		in, read, problem string
		l                 i18n.Lang
	}{
		{in: "a 明日 type:milestone", read: "期日: 2026-11-17 / 種類: マイルストーン", l: i18n.Ja},
		{in: "a type:milestone", read: "type: Milestone", l: i18n.En},
		{in: "a type:Bug", read: "種類: Bug", l: i18n.Ja},
		{in: "a type:ct-evil", read: "種類: evil[2J", l: i18n.Ja},
		{in: "a type:foo", problem: "「type:foo」は読めませんでした（種類として読めません（使えるもの: task, milestone, approval, Bug, 要望, evil[2J））。名前に残しました", l: i18n.Ja},
		{in: "a type:task type:approval", read: "種類: 承認", problem: "「type:task」は読めませんでした（種類は 1 つだけ指定できます）。名前に残しました", l: i18n.Ja},
	} {
		r := ParseQuickAdd(tc.in, now, c)
		if got := r.Read(tc.l); got != tc.read {
			t.Errorf("%q: read %q, want %q", tc.in, got, tc.read)
		}
		if got := r.Problem(tc.l); got != tc.problem {
			t.Errorf("%q: problem %q, want %q", tc.in, got, tc.problem)
		}
		if s := r.Summary(tc.l); strings.ContainsAny(s, "\x1b") {
			t.Errorf("%q: control characters in %q", tc.in, s)
		}
	}
}

// QuickAdd.In reads the custom types of that project, and only of an Asana one.
func TestQuickAddInProject(t *testing.T) {
	ctx := context.Background()
	var asked []string
	st := quickStore{me: "u-me", types: map[string][]readmodel.CustomTypeView{"p1": quickTypes}, typesAsked: &asked}
	q := QuickAdd{Store: st}
	r, err := q.In("p1").Read(ctx, "直す type:Bug", now)
	if err != nil || r.Subtype != "custom" || r.CustomType != "ct-bug" || r.CustomTypeName != "Bug" {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = q.In("p1").ReadFinding(ctx, nil, "直す type:要望", now)
	if err != nil || r.CustomType != "ct-req" {
		t.Fatalf("finding: %+v %v", r, err)
	}
	asked = nil
	for _, p := range []string{"", "desk:0123456789abcdef"} {
		r, err := q.In(p).Read(ctx, "直す type:Bug", now)
		if err != nil || r.Subtype != "" || r.Unread != "type:Bug" {
			t.Errorf("project %q: %+v %v", p, r, err)
		}
	}
	if len(asked) != 0 {
		t.Errorf("types read for %v", asked)
	}
	boom := errors.New("boom")
	if _, err := (QuickAdd{Store: quickStore{typesErr: boom}}).In("p1").Read(ctx, "a", now); !errors.Is(err, boom) {
		t.Errorf("err %v", err)
	}
}

// A local-only task is a task or a milestone (Issue #293, design.md 3.3): type: of one of
// them is read and taken out of the name; any other type: stays in it, and TypeKept says so.
func TestParseQuickAddDatesType(t *testing.T) {
	for _, tc := range []struct {
		line, name, due, subtype string
		typeKept                 bool
	}{
		{"メモ type:milestone 明日", "メモ", "2026-11-17", "milestone", false},
		{"設計の合意 2026-12-20 type:milestone", "設計の合意", "2026-12-20", "milestone", false},
		{"メモ type:マイルストーン", "メモ", "", "milestone", false},
		{"メモ type:task", "メモ", "", "default_task", false},
		{"メモ type:approval 明日", "メモ type:approval", "2026-11-17", "", true},
		{"メモ type:バグ", "メモ type:バグ", "", "", true},
		{"メモ type:task type:milestone", "メモ type:task", "", "milestone", true},
		{"メモ 明日", "メモ", "2026-11-17", "", false},
	} {
		r, kept := ParseQuickAddDates(tc.line, now)
		if r.Name != tc.name || r.Due != tc.due || r.Subtype != tc.subtype || r.TypeKept != tc.typeKept || kept {
			t.Errorf("%q: %+v kept %v", tc.line, r, kept)
		}
	}
}
