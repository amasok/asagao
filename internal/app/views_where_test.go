package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #270 design.md 4.1: a view's where is none, all, local or asana, exactly.
func TestValidateViewWhere(t *testing.T) {
	for _, w := range []string{"", "all", "local", "asana"} {
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Where: w}); err != nil {
			t.Errorf("%q: %v", w, err)
		}
	}
	for _, w := range []string{"github", "Local", "both", " local", "local\x1b[31m"} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Where: w})
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "where" {
			t.Errorf("%q: err %v, want a ViewError of where", w, err)
			continue
		}
		if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%q: control characters in %q", w, err)
		}
	}
}

// A file whose view has a where asagao does not take is not read, and nothing is written
// (as for a bad mode); one without where is read as before.
func TestViewsFileWhere(t *testing.T) {
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "ok"}, {Project: "1", Name: "x", Where: "github"}}}
	vs := app.Views{File: m}
	if got, err := vs.List(""); err == nil {
		t.Fatalf("listed %+v", got)
	}
	if err := vs.Save(readmodel.SavedView{Project: "2", Name: "new"}, false); err == nil || m.writes != 0 {
		t.Fatalf("saved (%v, %d writes)", err, m.writes)
	}
	old := app.Views{File: &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "old", Mode: "board"}}}}
	got, err := old.List("")
	if err != nil || len(got) != 1 || got[0].Where != "" {
		t.Fatalf("old file: %+v %v", got, err)
	}
	if app.ViewWhere(got[0]) != app.WhereWritable {
		t.Error("a view without where does not read both")
	}
}

func TestViewWhere(t *testing.T) {
	for w, want := range map[string]app.Where{
		"": app.WhereWritable, "all": app.WhereWritable, "local": app.WhereLocal, "asana": app.WhereAsana,
	} {
		if got := app.ViewWhere(readmodel.SavedView{Where: w}); got != want {
			t.Errorf("%q: %v, want %v", w, got, want)
		}
	}
}

// ResolveView reads where as ParseWhere does (before ValidateView) and keeps its name;
// github and the unknown are errors that repeat at most 64 bytes of what was given.
func TestResolveViewWhere(t *testing.T) {
	e := newViewEnv(t)
	for in, want := range map[string]string{"": "", " LOCAL ": "local", "Asana": "asana", "all": "", "ALL": ""} {
		got, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Where: in}, "")
		if err != nil || got.Where != want {
			t.Errorf("%q: %+v %v, want where %q", in, got, err, want)
		}
	}
	long := "x" + strings.Repeat("あ", 100)
	for _, in := range []string{"github", "both", long, "a\x1b[31m"} {
		_, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Where: in}, "")
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "where" {
			t.Errorf("%.20q: err %v, want a ViewError of where", in, err)
			continue
		}
		msg := err.Error()
		if strings.Contains(msg, "\x1b") {
			t.Errorf("control characters in %q", msg)
		}
		if in == long && (strings.Contains(msg, strings.Repeat("あ", 22)) || !strings.Contains(msg, "x"+strings.Repeat("あ", 20))) {
			t.Errorf("not cut at 64 bytes: %q", msg)
		}
	}
}

// ViewSpec gives the view's where.
func TestViewSpecWhere(t *testing.T) {
	e := newViewEnv(t)
	m := &memViews{vs: []readmodel.SavedView{{Project: "1209", Name: "手元", Where: "local"}, {Project: "1209", Name: "両方"}}}
	views := app.Views{File: m}
	for name, want := range map[string]app.Where{"手元": app.WhereLocal, "両方": app.WhereWritable} {
		_, w, _, err := e.q.ViewSpec(e.ctx, views, "新居", name, time.Now())
		if err != nil || w != want {
			t.Errorf("%s: %v %v, want %v", name, w, err, want)
		}
	}
}
