package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// #259: the cards' fields of a project are kept, cleared, and do not touch another's.
func TestCardFieldsKeptAndCleared(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if v, err := st.CardFields(ctx, "111"); err != nil || v != "" {
		t.Fatalf("none yet: %q %v", v, err)
	}
	for _, p := range []string{"111", "gh:PVT_1"} {
		if err := st.SetCardFields(ctx, p, `{"fields":["1"]}`); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetCardFields(ctx, "111", `{"fields":[]}`); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.CardFields(ctx, "111"); v != `{"fields":[]}` {
		t.Fatalf("overwritten: %q", v)
	}
	if err := st.ClearCardFields(ctx, "111"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.CardFields(ctx, "111"); v != "" {
		t.Fatalf("cleared: %q", v)
	}
	if v, _ := st.CardFields(ctx, "gh:PVT_1"); v != `{"fields":["1"]}` {
		t.Fatalf("another project's: %q", v)
	}
	if err := st.ClearCardFields(ctx, "999"); err != nil { // none: nothing to do
		t.Fatal(err)
	}
}

// ProjectCustomFields says which fields some project marks as important (#259).
func TestProjectCustomFieldsImportant(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	a := asana.CustomField{GID: "1", Name: "優先度", ResourceSubtype: CFEnum}
	b := asana.CustomField{GID: "2", Name: "見積", ResourceSubtype: CFNumber}
	c := asana.CustomField{GID: "3", Name: "メモ", ResourceSubtype: CFText}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: a, IsImportant: true}, {CustomField: b}, {CustomField: c}}); err != nil {
		t.Fatal(err)
	}
	// another project marks 見積 as important: it is important here too (as in a task's row)
	if err := st.ReplaceProjectCustomFields(ctx, "p2", []asana.CustomFieldSetting{{CustomField: b, IsImportant: true}}); err != nil {
		t.Fatal(err)
	}
	fs, err := st.ProjectCustomFields(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range fs {
		got[f.GID] = f.Important
	}
	if len(fs) != 3 || !got["1"] || !got["2"] || got["3"] {
		t.Fatalf("important = %v (%d fields)", got, len(fs))
	}
}
