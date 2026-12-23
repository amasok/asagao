package app_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// unopenedViews is a views.toml that must not be opened.
type unopenedViews struct{ t *testing.T }

func (u unopenedViews) LoadViews() ([]readmodel.SavedView, error) {
	u.t.Error("the file was read")
	return nil, nil
}

func (u unopenedViews) UpdateViews(func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error {
	u.t.Error("the file was opened to be changed")
	return nil
}

// RenameChange returns the view before and after, which differ by the name only, and its
// record is one change of the view under its new name; an error returns no change
// (Issue #334).
func TestViewsRenameChange(t *testing.T) {
	first := readmodel.SavedView{Project: "1", Name: "a", Mode: "board", Tags: []string{"5"}, Columns: []string{"due"}}
	m := &memViews{vs: []readmodel.SavedView{first, {Project: "1", Name: "b"}, {Project: "1", Name: "c"}}}
	vs := app.Views{File: m}
	c, err := vs.RenameChange("1", "a", "new")
	if err != nil {
		t.Fatal(err)
	}
	want := first
	want.Name = "new"
	if !reflect.DeepEqual(c.Before, &first) || !reflect.DeepEqual(c.After, &want) {
		t.Fatalf("change %+v → %+v", c.Before, c.After)
	}
	if len(m.vs) != 3 || !reflect.DeepEqual(m.vs[0], want) || m.vs[1].Name != "b" || m.vs[2].Name != "c" {
		t.Fatalf("file %+v", m.vs)
	}
	r := c.Record()
	if r.Target == nil || r.Target.Kind != "view" || r.Target.GID != "1" || r.Target.Name != "new" || len(r.Changes) != 1 ||
		!r.Changes[0].HasBefore || !r.Changes[0].HasAfter {
		t.Fatalf("record %+v", r)
	}
	if c, err := vs.RenameChange("1", "b", "c"); !errors.Is(err, app.ErrViewExists) || c != (app.ViewChange{}) || m.writes != 1 {
		t.Fatalf("a taken name: %+v %v, %d writes", c, err, m.writes)
	}
}

// A new name that no view can have is refused before the file is opened, as Save's.
func TestViewsRenameChecksNameFirst(t *testing.T) {
	vs := app.Views{File: unopenedViews{t}}
	for _, to := range []string{"", " a", strings.Repeat("あ", 41), "a\nb", "a\x1b[31m", "a\u200bb", "a\xffb"} {
		var ve *app.ViewError
		if _, err := vs.RenameChange("1", "a", to); !errors.As(err, &ve) || ve.Field != "name" {
			t.Errorf("%q: %v", to, err)
		}
	}
}
