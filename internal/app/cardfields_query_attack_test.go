package app_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// #259 attack: a GitHub Project's choices leave out the due date field (期日, any case of
// Due), keep another date field, and the order is the project's. With only the due field,
// there is nothing to choose; a project outside the scope is "not fetched".
func TestCardFieldChoicesGitHubDueLeftOut(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		fields []ghmodel.ProjectField
		want   []string
		state  app.CardFieldsState
	}{
		"due left out": {[]ghmodel.ProjectField{
			{ID: "F_a", Name: "Status", Type: ghmodel.FieldSingleSelect},
			{ID: "F_due", Name: "期日", Type: ghmodel.FieldDate},
			{ID: "F_start", Name: "開始", Type: ghmodel.FieldDate},
		}, []string{"F_a", "F_start"}, app.CardFieldsListed},
		"Due Date in any case": {[]ghmodel.ProjectField{
			{ID: "F_due", Name: " Due DATE ", Type: ghmodel.FieldDate},
			{ID: "F_n", Name: "n", Type: ghmodel.FieldNumber},
		}, []string{"F_n"}, app.CardFieldsListed},
		"only due": {[]ghmodel.ProjectField{{ID: "F_due", Name: "due", Type: ghmodel.FieldDate}}, nil, app.CardFieldsNone},
		"a text named due is not the due field": {[]ghmodel.ProjectField{
			{ID: "F_t", Name: "Due", Type: ghmodel.FieldText}}, []string{"F_t"}, app.CardFieldsListed},
		"no fields":    {nil, nil, app.CardFieldsNone},
		"empty id out": {[]ghmodel.ProjectField{{ID: "", Name: "x", Type: ghmodel.FieldText}}, nil, app.CardFieldsNone},
	} {
		st, _ := ghAttackEnv(t, c.fields, []string{"amasok/1"}, "me")
		q := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil)).Query()
		got, state, err := q.CardFieldChoices(ctx, "gh:PVT_1")
		if err != nil || state != c.state {
			t.Errorf("%s: state %v err %v, want %v", name, state, err, c.state)
			continue
		}
		var ids []string
		for _, ch := range got {
			ids = append(ids, ch.ID)
			if ch.Default {
				t.Errorf("%s: %s is Default", name, ch.ID)
			}
		}
		if len(ids) != len(c.want) {
			t.Errorf("%s: choices %v, want %v", name, ids, c.want)
			continue
		}
		for i := range ids {
			if ids[i] != c.want[i] {
				t.Errorf("%s: choices %v, want %v", name, ids, c.want)
			}
		}
	}
	// a Project not in the settings' scope: not fetched, no error
	st, _ := ghAttackEnv(t, []ghmodel.ProjectField{{ID: "F_x", Name: "x", Type: ghmodel.FieldText}}, []string{"amasok/1"}, "me")
	q := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope(nil, nil, nil)).Query()
	if got, state, err := q.CardFieldChoices(ctx, "gh:PVT_1"); err != nil || state != app.CardFieldsNotFetched || len(got) != 0 {
		t.Errorf("out of scope: %v %v %v", got, state, err)
	}
	if got, state, err := q.CardFieldChoices(ctx, "gh:PVT_nope"); err != nil || state != app.CardFieldsNotFetched || len(got) != 0 {
		t.Errorf("unknown: %v %v %v", got, state, err)
	}
}

// #259 attack: Default of an Asana field is only an important single / multi select; a
// refused project with fields still lists them; refused without fields is the plan state.
func TestCardFieldChoicesAsanaAttack(t *testing.T) {
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	q := app.Query{QueryStore: st}
	mk := func(gid, sub string) asana.CustomField {
		return asana.CustomField{GID: gid, Name: "f" + gid, ResourceSubtype: sub}
	}
	if err := st.ReplaceProjectCustomFields(ctx, "10", []asana.CustomFieldSetting{
		{CustomField: mk("1", store.CFEnum)}, // enum, not important
		{CustomField: mk("2", store.CFMultiEnum), IsImportant: true},
		{CustomField: mk("3", store.CFText), IsImportant: true},
		{CustomField: mk("4", store.CFDate), IsImportant: true},
		{CustomField: mk("5", store.CFEnum), IsImportant: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectCustomFieldsRefused(ctx, "10", true); err != nil {
		t.Fatal(err)
	}
	got, state, err := q.CardFieldChoices(ctx, "10")
	if err != nil || state != app.CardFieldsListed || len(got) != 5 {
		t.Fatalf("%v %v %v", got, state, err)
	}
	def := map[string]bool{}
	for _, c := range got {
		def[c.ID] = c.Default
	}
	if def["1"] || !def["2"] || def["3"] || def["4"] || !def["5"] {
		t.Errorf("defaults %v", def)
	}
	// CardFieldDefault agrees
	if app.CardFieldDefault(readmodel.CustomFieldView{Important: true, Type: readmodel.CFNumber}) {
		t.Error("an important number is a default")
	}
}
