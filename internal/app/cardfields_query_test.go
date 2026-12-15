package app_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// CardFieldChoices of an Asana project: its fields in order, Default the important single /
// multi select ones (not an important number); none: refused (402), not fetched, or none;
// a local project has none (#259, design-fields.md 7.2).
func TestCardFieldChoicesAsanaAndLocal(t *testing.T) {
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	q := app.Query{QueryStore: st}
	enum := asana.CustomField{GID: "1", Name: "優先度", ResourceSubtype: store.CFEnum}
	multi := asana.CustomField{GID: "2", Name: "ラベル", ResourceSubtype: store.CFMultiEnum}
	num := asana.CustomField{GID: "3", Name: "見積", ResourceSubtype: store.CFNumber}
	if err := st.ReplaceProjectCustomFields(ctx, "10", []asana.CustomFieldSetting{
		{CustomField: num, IsImportant: true}, {CustomField: enum, IsImportant: true}, {CustomField: multi}}); err != nil {
		t.Fatal(err)
	}
	got, state, err := q.CardFieldChoices(ctx, "10")
	if err != nil || state != app.CardFieldsListed {
		t.Fatalf("state %v err %v", state, err)
	}
	want := []readmodel.CardFieldChoice{{ID: "3", Name: "見積", Type: store.CFNumber}, {ID: "1", Name: "優先度", Type: store.CFEnum, Default: true},
		{ID: "2", Name: "ラベル", Type: store.CFMultiEnum}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}

	check := func(project string, want app.CardFieldsState) {
		t.Helper()
		got, state, err := q.CardFieldChoices(ctx, project)
		if err != nil || state != want || len(got) != 0 {
			t.Errorf("%s: %v %v %v, want state %v", project, got, state, err, want)
		}
	}
	check("20", app.CardFieldsNotFetched)
	if err := st.SetProjectCustomFieldsRefused(ctx, "20", true); err != nil {
		t.Fatal(err)
	}
	check("20", app.CardFieldsPlan)
	if err := st.SetProjectCustomFieldsFetchedAt(ctx, "30", time.Now()); err != nil {
		t.Fatal(err)
	}
	check("30", app.CardFieldsNone)
	check("desk:p1", app.CardFieldsNone)
	check("gh:PVT_1", app.CardFieldsNotFetched) // no GitHub's store: never fetched
}
