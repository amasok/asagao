package sync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/store"
)

// A brief whose title in Asana has a character the store drops is changed and deleted as
// any other: nobody changed it there.
func TestBriefTitleWithHiddenCharacterNoConflict(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct{ edit store.BriefEdit }{
		"title":   {edit("新しい目的", "年内")},
		"deleted": {store.BriefEdit{}},
	} {
		bs, s, st := setupBrief(t, "目\u200b的", "年内")
		if err := st.UpdateProjectBriefLocal(ctx, "p1", c.edit, now); err != nil {
			t.Fatal(err)
		}
		if res, err := s.Push(ctx); err != nil || res.Sent != 1 || res.Conflicts != 0 || bs.title == "目\u200b的" && bs.gid != "" {
			t.Errorf("%s: %+v %v, title %q", name, res, err, bs.title)
		}
	}
}

// What a create made is found again though its name was sent with a character the store no
// longer hands out; another name is not taken for it.
func TestSameName(t *testing.T) {
	for _, c := range []struct {
		server, sent string
		want         bool
	}{
		{"買い物", "買い物", true},
		{"買い\u200b物", "買い物", true},
		{"買い物\U000e0101\U000e0102", "買い物\U000e0101", true},
		{"買い物2", "買い物", false},
		{"買い 物", "買い物", false},
	} {
		if got := sameName(c.server, c.sent); got != c.want {
			t.Errorf("sameName(%+q, %+q) = %v", c.server, c.sent, got)
		}
	}
}
