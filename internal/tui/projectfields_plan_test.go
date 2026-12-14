package tui

import (
	"context"
	"strings"
	"testing"
)

// Issue #238: when the project shows no field because Asana answered 402 to its field
// settings, the project's fields chooser says so, not that they are not fetched yet.
func TestProjectFieldsPlanRefused(t *testing.T) {
	for _, refused := range []bool{true, false} {
		st, ctx := fixtureStore(t), context.Background()
		if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
			t.Fatal(err)
		}
		if err := st.SetProjectCustomFieldsRefused(ctx, "p1", refused); err != nil {
			t.Fatal(err)
		}
		h := projectHarness(t, st, nil)
		h.run(h.m.loadProjectFields("p1"))
		if h.m.picker != nil && h.m.picker.kind == pickProjectFields {
			t.Fatalf("refused %v: no field to offer, picker %+v", refused, h.m.picker)
		}
		plan, notFetched := strings.Contains(h.m.status, "無料プラン"), strings.Contains(h.m.status, "まだ取得されていません")
		if plan != refused || notFetched == refused {
			t.Fatalf("refused %v: status %q", refused, h.m.status)
		}
	}
}
