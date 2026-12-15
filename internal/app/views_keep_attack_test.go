package app_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// lockedViews is a memViews that tells whether a change is running (the file's lock).
type lockedViews struct {
	memViews
	inside bool
}

func (l *lockedViews) UpdateViews(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error {
	return l.memViews.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		l.inside = true
		defer func() { l.inside = false }()
		return change(vs)
	})
}

type keepCall struct {
	kind string
	view readmodel.SavedView
}

func keepEnv(t *testing.T) (*lockedViews, app.Views, *[]keepCall) {
	t.Helper()
	f := &lockedViews{memViews: memViews{vs: []readmodel.SavedView{
		{Project: "1", Name: "a", Mode: "board"},
		{Project: "1", Name: "b", Status: "all"},
	}}}
	var calls []keepCall
	v := app.Views{File: f, Keep: func(kind string, before readmodel.SavedView) error {
		if !f.inside {
			t.Error("Keep was called outside the file's lock")
		}
		calls = append(calls, keepCall{kind, before})
		return nil
	}}
	return f, v, &calls
}

func TestViewsKeepSave(t *testing.T) {
	f, v, calls := keepEnv(t)
	// new view: nothing kept
	c, err := v.SaveChange(readmodel.SavedView{Project: "1", Name: "new"}, true)
	if err != nil || c.Before != nil || c.After == nil || len(*calls) != 0 {
		t.Fatalf("new: %+v %v %v", c, err, *calls)
	}
	// existing, no overwrite: refused, nothing kept
	if _, err := v.SaveChange(readmodel.SavedView{Project: "1", Name: "a"}, false); !errors.Is(err, app.ErrViewExists) || len(*calls) != 0 {
		t.Fatalf("exists: %v %v", err, *calls)
	}
	// overwrite: kept = Before, exactly the stored view
	c, err = v.SaveChange(readmodel.SavedView{Project: "1", Name: "a", Status: "all"}, true)
	if err != nil || len(*calls) != 1 || (*calls)[0].kind != app.ViewKeptOverwritten {
		t.Fatalf("overwrite: %+v %v %v", c, err, *calls)
	}
	want := readmodel.SavedView{Project: "1", Name: "a", Mode: "board"}
	if !reflect.DeepEqual((*calls)[0].view, want) || !reflect.DeepEqual(*c.Before, want) {
		t.Errorf("kept %+v / before %+v, want %+v", (*calls)[0].view, *c.Before, want)
	}
	if c.After.Status != "all" || c.After.Mode != "" {
		t.Errorf("after = %+v", c.After)
	}
	// an invalid view keeps nothing
	n := len(*calls)
	if _, err := v.SaveChange(readmodel.SavedView{Project: "1", Name: ""}, true); err == nil || len(*calls) != n {
		t.Errorf("invalid: %v", err)
	}
	_ = f
}

func TestViewsKeepFailureChangesNothing(t *testing.T) {
	boom := errors.New("disk full")
	for name, op := range map[string]func(v app.Views) error{
		"save overwrite": func(v app.Views) error {
			_, err := v.SaveChange(readmodel.SavedView{Project: "1", Name: "a", Status: "all"}, true)
			return err
		},
		"save (wrapper)": func(v app.Views) error {
			return v.Save(readmodel.SavedView{Project: "1", Name: "a", Status: "all"}, true)
		},
		"replace": func(v app.Views) error {
			return v.Replace(readmodel.SavedView{Project: "1", Name: "a", Status: "all"})
		},
		"remove": func(v app.Views) error { return v.Remove("1", "a") },
		"remove change": func(v app.Views) error {
			c, err := v.RemoveChange("1", "a")
			if c.Before != nil || c.After != nil {
				t.Errorf("a failed change returned %+v", c)
			}
			return err
		},
	} {
		f, v, _ := keepEnv(t)
		v.Keep = func(string, readmodel.SavedView) error { return boom }
		before := append([]readmodel.SavedView(nil), f.vs...)
		if err := op(v); !errors.Is(err, boom) {
			t.Errorf("%s: err = %v", name, err)
		}
		if f.writes != 0 || !reflect.DeepEqual(f.vs, before) {
			t.Errorf("%s: the file changed: %+v (writes %d)", name, f.vs, f.writes)
		}
	}
}

func TestViewsKeepReplaceRemove(t *testing.T) {
	f, v, calls := keepEnv(t)
	if err := v.Replace(readmodel.SavedView{Project: "1", Name: "zz"}); !errors.Is(err, app.ErrViewNotFound) || len(*calls) != 0 {
		t.Fatalf("replace missing: %v %v", err, *calls)
	}
	if err := v.Replace(readmodel.SavedView{Project: "1", Name: "b", Mode: "board"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].kind != app.ViewKeptOverwritten || (*calls)[0].view.Status != "all" {
		t.Fatalf("replace kept %+v", *calls)
	}
	if _, err := v.RemoveChange("1", "zz"); !errors.Is(err, app.ErrViewNotFound) || len(*calls) != 1 {
		t.Fatalf("remove missing: %v %v", err, *calls)
	}
	c, err := v.RemoveChange("1", "a")
	if err != nil || c.After != nil || c.Before == nil || c.Before.Mode != "board" {
		t.Fatalf("remove: %+v %v", c, err)
	}
	if len(*calls) != 2 || (*calls)[1].kind != app.ViewKeptDeleted || !reflect.DeepEqual((*calls)[1].view, *c.Before) {
		t.Fatalf("remove kept %+v", *calls)
	}
	if len(f.vs) != 1 {
		t.Errorf("file = %+v", f.vs)
	}
}

// The TUI (no Keep) works as before.
func TestViewsNoKeep(t *testing.T) {
	f := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "a"}}}
	v := app.Views{File: f}
	if err := v.Save(readmodel.SavedView{Project: "1", Name: "a", Mode: "board"}, true); err != nil {
		t.Fatal(err)
	}
	if err := v.Replace(readmodel.SavedView{Project: "1", Name: "a", Mode: "list"}); err != nil {
		t.Fatal(err)
	}
	if err := v.Remove("1", "a"); err != nil || len(f.vs) != 0 {
		t.Fatalf("%v %+v", err, f.vs)
	}
}

func TestViewChangeRecord(t *testing.T) {
	a := readmodel.SavedView{Project: "9", Name: "n", Mode: "board"}
	b := readmodel.SavedView{Project: "9", Name: "n", Status: "all"}
	for name, tc := range map[string]struct {
		c             app.ViewChange
		hasB, hasA    bool
		before, after any
	}{
		"created": {app.ViewChange{After: &b}, false, true, nil, b},
		"removed": {app.ViewChange{Before: &a}, true, false, a, nil},
		"changed": {app.ViewChange{Before: &a, After: &b}, true, true, a, b},
	} {
		r := tc.c.Record()
		if r.Place != "local" || r.Target == nil || r.Target.Kind != "view" || r.Target.GID != "9" || r.Target.Name != "n" || len(r.Changes) != 1 {
			t.Errorf("%s: %+v", name, r)
			continue
		}
		f := r.Changes[0]
		if f.Name != "view" || f.HasBefore != tc.hasB || f.HasAfter != tc.hasA {
			t.Errorf("%s: field %+v", name, f)
		}
		if tc.hasB && !reflect.DeepEqual(f.Before, tc.before) || tc.hasA && !reflect.DeepEqual(f.After, tc.after) {
			t.Errorf("%s: field values %+v", name, f)
		}
	}
	_ = app.ViewChange{}.Record() // must not panic
}

// Overwrite: what Keep got is what the audit's before says.
func TestKeepMatchesAuditBefore(t *testing.T) {
	_, v, calls := keepEnv(t)
	c, err := v.SaveChange(readmodel.SavedView{Project: "1", Name: "b", Mode: "board"}, true)
	if err != nil {
		t.Fatal(err)
	}
	f := c.Record().Changes[0]
	if !reflect.DeepEqual(f.Before, (*calls)[0].view) {
		t.Errorf("audit before %+v != kept %+v", f.Before, (*calls)[0].view)
	}
}
