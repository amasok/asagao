package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// cfNames are names with one Unicode Cf character at the start, in the middle, or at the end.
func cfNames() map[string]string {
	out := map[string]string{}
	for name, r := range map[string]rune{
		"zwsp": 0x200b, "zwnj": 0x200c, "zwj": 0x200d, "bom": 0xfeff, "shy": 0x00ad,
		"wj": 0x2060, "lrm": 0x200e, "rlm": 0x200f, "lre": 0x202a, "rlo": 0x202e, "lri": 0x2066,
		"arabic-letter-mark": 0x061c, "function-app": 0x2061, "tag": 0xe0041, "nbhy-not-cf": 0,
	} {
		if r == 0 {
			continue
		}
		out[name+"/mid"] = "a" + string(r) + "b"
		out[name+"/head"] = string(r) + "a"
		out[name+"/tail"] = "a" + string(r)
		out[name+"/only"] = string(r)
	}
	return out
}

// Every Cf in any place of a name is refused by ValidateView, Save, Replace, and the file
// is left as it was.
func TestViewNameCfRefusedEverywhere(t *testing.T) {
	m := &memViews{}
	vs := app.Views{File: m}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "ok"}, false); err != nil {
		t.Fatal(err)
	}
	before := slices.Clone(m.vs)
	for label, n := range cfNames() {
		v := readmodel.SavedView{Project: "1", Name: n}
		var ve *app.ViewError
		if err := app.ValidateView(v); !errors.As(err, &ve) || ve.Field != "name" {
			t.Errorf("%s: ValidateView: %v", label, err)
		}
		if err := vs.Save(v, false); err == nil {
			t.Errorf("%s: Save accepted", label)
		}
		if err := vs.Save(v, true); err == nil {
			t.Errorf("%s: Save --force accepted", label)
		}
		if err := vs.Replace(v); err == nil {
			t.Errorf("%s: Replace accepted", label)
		}
	}
	if !slices.EqualFunc(before, m.vs, func(a, b readmodel.SavedView) bool { return a.Name == b.Name && a.Project == b.Project }) {
		t.Fatalf("the file changed: %+v", m.vs)
	}
}

// Characters next to Cf that are not Cf stay allowed: a name with them is kept as it is.
func TestViewNameNotCfAllowed(t *testing.T) {
	for label, n := range map[string]string{
		"nbsp":        "a b", // Zs
		"ideographic": "a　b", // Zs
		"emoji":       "急ぎ🔥",
		"hyphen":      "a‐b", // Pd
		"fullwidth":   "ＡＢＣ",
	} {
		if strings.ContainsAny(n, "‍") {
			continue
		}
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: n}); err != nil {
			t.Errorf("%s: %q refused: %v", label, n, err)
		}
	}
}

// Looking up (Get, Remove) by a name with Cf is "not found" and never reads the file, so a
// broken file does not show through.
func TestViewNameCfLookup(t *testing.T) {
	m := &memViews{}
	vs := app.Views{File: m}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "ab"}, false); err != nil {
		t.Fatal(err)
	}
	for label, n := range map[string]string{
		"zwsp-in-name": "a​b", // "ab" with a ZWSP must not pick "ab"
		"bom-head":     string(rune(0xfeff)) + "ab",
		"shy":          "a­b",
		"zwj-tail":     "ab‍",
	} {
		if _, err := vs.Get("1", n); !errors.Is(err, app.ErrViewNotFound) {
			t.Errorf("%s: Get: %v", label, err)
		}
		if err := vs.Remove("1", n); !errors.Is(err, app.ErrViewNotFound) {
			t.Errorf("%s: Remove: %v", label, err)
		}
	}
	if len(m.vs) != 1 || m.vs[0].Name != "ab" {
		t.Fatalf("the view was touched: %+v", m.vs)
	}
}

// A views.toml that already has a view whose name has a Cf (saved before #276, or edited by
// hand): the user must still be able to see and delete it, or at least not lose the others.
// Today List refuses the whole file and Remove cannot name the view, so it is stuck.
func TestViewNameCfAlreadyInFileCanBeRemoved(t *testing.T) {
	bad := "a​b"
	m := &memViews{vs: []readmodel.SavedView{{Project: "1", Name: "good"}, {Project: "1", Name: bad}}}
	vs := app.Views{File: m}
	if _, err := vs.List("1"); err != nil {
		t.Errorf("List refuses the whole file for one old name: %v", err)
	}
	if err := vs.Remove("1", bad); err != nil {
		t.Errorf("the old view cannot be removed: %v", err)
	}
	if err := vs.Save(readmodel.SavedView{Project: "1", Name: "new"}, false); err != nil {
		t.Errorf("a new view cannot be saved beside the old one: %v", err)
	}
}
