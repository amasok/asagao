package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// A view saved from the TUI never has an invisible format character (Unicode Cf) in its
// name: those without a width are left out of what is typed, and a name with another is
// refused (#276).
func TestViewSaveNameCfAttack(t *testing.T) {
	for _, tt := range []struct{ label, name, want string }{
		{"zwsp", "a" + string(rune(0x200b)) + "b", "ab"},
		{"zwj", "ab" + string(rune(0x200d)), "ab"},
		{"bom", string(rune(0xfeff)) + "ab", "ab"},
		{"shy", "a" + string(rune(0x00ad)) + "b", ""},
	} {
		t.Run(tt.label, func(t *testing.T) {
			f := viewsFile(t)
			h := viewsHarness(t, viewsStore(t), f)
			h.saveViewAs(tt.name)
			vs := loadedViews(t, f)
			if tt.want == "" {
				if len(vs) != 0 {
					t.Errorf("saved %+v (status %q)", vs, h.m.status)
				}
				return
			}
			if len(vs) != 1 || vs[0].Name != tt.want {
				t.Errorf("saved %+v, want the name %q (status %q)", vs, tt.want, h.m.status)
			}
		})
	}
}

// A view "ab" is not replaced by a look-alike name from the TUI.
func TestViewSaveNameCfKeepsOther(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "ab", Mode: "board"})
	h := viewsHarness(t, st, f)
	h.saveViewAs("a" + string(rune(0x200b)) + "b")
	vs := loadedViews(t, f)
	if len(vs) != 1 || vs[0].Name != "ab" || vs[0].Mode != "board" {
		t.Fatalf("the file changed: %+v", vs)
	}
}
