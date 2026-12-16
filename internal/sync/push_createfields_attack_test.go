package sync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/store"
)

// setupNamed is a project with enum cf1 (options o1, o10), enum cf10 (option o2) and a text
// field cf11; the create sets cf1=o1, cf10=o2, cf11=text.
func setupNamed(t *testing.T, f *createFieldsAsana, text string) (*Syncer, *store.Store) {
	t.Helper()
	ctx := context.Background()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"))
	on := true
	must(st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "A", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "x", Enabled: &on}, {GID: "o10", Name: "y", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf10", Name: "B", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o2", Name: "z", Enabled: &on}}}},
		{GID: "s3", CustomField: asana.CustomField{GID: "cf11", Name: "C", ResourceSubtype: "text"}},
	}))
	_, err = st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "作るもの",
		Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}, {FieldGID: "cf10", Value: "o2"}, {FieldGID: "cf11", Value: text}}}, now)
	must(err)
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	return &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}}, st
}

// Which fields stay after a refusal naming only some, in every status that names fields.
func TestAttackCreateFieldsNamingIsExact(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		msg    string
		text   string
		left   []string // the fields the last create keeps
	}{
		{"cf10 is not cf1", 400, "custom_fields: cf10 is invalid", "t", []string{"cf1", "cf11"}},
		{"cf1 is not cf10", 422, "field cf1 is invalid", "t", []string{"cf10", "cf11"}},
		{"option o10 is not o1", 400, "enum option o10 is not enabled", "t", nil}, // o10 is not a value of this create
		{"gid inside a longer word", 400, "custom_fields: xcf1y is invalid", "t", nil},
		{"a text that says a gid names nothing", 403, "custom_fields: cf10 forbidden", "cf1", []string{"cf1", "cf11"}},
		{"a text value equal to a gid is not matched", 400, "bad request for cf1", "o2", []string{"cf10", "cf11"}},
		{"403 names a field", 403, "no access to cf11", "t", []string{"cf1", "cf10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &createFieldsAsana{refuse: func(map[string]any) (int, string) { return tc.status, tc.msg }}
			s, _ := setupNamed(t, f, tc.text)
			// every create is refused while the same message names a field still there
			_, _ = s.Push(context.Background())
			if tc.left == nil {
				if len(f.bodies) != 1 {
					t.Fatalf("nothing is named: want one create, got %d", len(f.bodies))
				}
				return
			}
			if len(f.bodies) < 2 {
				t.Fatalf("want a resend, got %d creates: %v", len(f.bodies), f.bodies)
			}
			first, _ := f.bodies[1]["custom_fields"].(map[string]any)
			got := map[string]bool{}
			for k := range first {
				got[k] = true
			}
			if len(got) != len(tc.left) {
				t.Fatalf("second create has %v, want %v", got, tc.left)
			}
			for _, k := range tc.left {
				if !got[k] {
					t.Fatalf("second create has %v, want %v", got, tc.left)
				}
			}
		})
	}
}

// A 5xx or 429 never takes fields out, and a 402 that comes again with no fields left is
// not looped on.
func TestAttackCreateFieldsOtherStatusesKeepFields(t *testing.T) {
	for _, code := range []int{500, 502, 409} {
		f := &createFieldsAsana{refuse: func(map[string]any) (int, string) { return code, "cf1 cf10 cf11 o1 o2" }}
		s, st := setupNamed(t, f, "t")
		res, _ := s.Push(context.Background())
		if len(res.Discarded) != 0 {
			t.Fatalf("%d: fields dropped %+v", code, res.Discarded)
		}
		for _, b := range f.bodies {
			if cf, _ := b["custom_fields"].(map[string]any); len(cf) != 3 {
				t.Fatalf("%d: a create lost fields: %v", code, b)
			}
		}
		if _, ok, _ := st.PlanRefusedAt(context.Background(), plan.CustomFields, "w1"); ok {
			t.Fatalf("%d recorded as the plan", code)
		}
	}
}

// A refusal that keeps naming a field forever ends: each field is dropped once, the create
// is bounded.
func TestAttackCreateFieldsAlwaysRefusingIsBounded(t *testing.T) {
	f := &createFieldsAsana{refuse: func(map[string]any) (int, string) { return http.StatusBadRequest, "cf1 cf10 cf11 bad" }}
	s, _ := setupNamed(t, f, "t")
	res, _ := s.Push(context.Background())
	if len(f.bodies) > 5 {
		t.Fatalf("%d creates sent", len(f.bodies))
	}
	if len(res.Discarded) != 3 {
		t.Fatalf("want 3 dropped once each, got %+v", res.Discarded)
	}
}
