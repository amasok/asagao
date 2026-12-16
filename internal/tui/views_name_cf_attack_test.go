package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Saving from the TUI under a name with an invisible format character (Unicode Cf) is
// refused: nothing is written (#276).
func TestViewSaveNameCfAttack(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h := viewsHarness(t, st, f)
	for label, n := range map[string]string{
		"zwsp": "a" + string(rune(0x200b)) + "b",
		"zwj":  "ab" + string(rune(0x200d)),
		"bom":  string(rune(0xfeff)) + "ab",
		"shy":  "a" + string(rune(0x00ad)) + "b",
	} {
		h.key("`")
		h.pickLabel("新しいビューとして保存")
		h.typeText(n)
		h.key("enter")
		if vs := loadedViews(t, f); len(vs) != 0 {
			t.Errorf("%s: saved %+v (status %q)", label, vs, h.m.status)
		}
		h.key("esc")
		h.key("esc")
	}
}

// A view "ab" is not replaced by a look-alike name from the TUI.
func TestViewSaveNameCfKeepsOther(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "ab", Mode: "board"})
	h := viewsHarness(t, st, f)
	h.key("`")
	h.pickLabel("新しいビューとして保存")
	h.typeText("a" + string(rune(0x200b)) + "b")
	h.key("enter")
	vs := loadedViews(t, f)
	if len(vs) != 1 || vs[0].Name != "ab" || vs[0].Mode != "board" {
		t.Fatalf("the file changed: %+v", vs)
	}
}
