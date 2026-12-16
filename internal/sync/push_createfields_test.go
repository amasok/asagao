package sync

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/store"
)

// createFieldsAsana answers POST /tasks: refuse decides the status and message of a create
// whose body has custom_fields (0: created); a create is made as t9.
type createFieldsAsana struct {
	mu     sync.Mutex
	refuse func(fields map[string]any) (int, string)
	bodies []map[string]any
}

func (f *createFieldsAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/users/me" {
		_, _ = io.WriteString(w, `{"data":{"gid":"me","name":"Me"}}`)
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/tasks" {
		_, _ = io.WriteString(w, `{"data":{"gid":"t9","name":"作るもの"}}`)
		return
	}
	var in struct {
		Data map[string]any `json:"data"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	f.mu.Lock()
	f.bodies = append(f.bodies, in.Data)
	f.mu.Unlock()
	if cf, ok := in.Data["custom_fields"].(map[string]any); ok && len(cf) > 0 {
		if code, msg := f.refuse(cf); code != 0 {
			w.WriteHeader(code)
			b, _ := json.Marshal(map[string]any{"errors": []map[string]string{{"message": msg}}})
			_, _ = w.Write(b)
			return
		}
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = io.WriteString(w, `{"data":{"gid":"t9","name":"作るもの","resource_subtype":"default_task"}}`)
}

// setupCreateFields is a store with project p1 (fields cf1 enum 高=o1, cf2 number) and a
// queued create of a task with both set, pushed to f.
func setupCreateFields(t *testing.T, f *createFieldsAsana) (*Syncer, *store.Store) {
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
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf2", Name: "見積", ResourceSubtype: "number"}},
	}))
	_, err = st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "作るもの",
		Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}, {FieldGID: "cf2", Value: 3.0}}}, now)
	must(err)
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	return &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}}, st
}

// A 402 takes out all the fields: the task is created without them, each field is kept as
// a dropped change, and the plan's refusal is recorded (Issue #280, design.md 3).
func TestCreateFields402WithdrawsAll(t *testing.T) {
	f := &createFieldsAsana{refuse: func(map[string]any) (int, string) {
		return http.StatusPaymentRequired, "Custom fields are a premium feature"
	}}
	s, st := setupCreateFields(t, f)
	res, err := s.Push(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(f.bodies) != 2 {
		t.Fatalf("want a refused create then one without fields, got %d: %v", len(f.bodies), f.bodies)
	}
	if _, ok := f.bodies[1]["custom_fields"]; ok {
		t.Fatalf("the second create still has fields: %v", f.bodies[1])
	}
	if len(res.Discarded) != 2 {
		t.Fatalf("want 2 fields dropped, got %+v", res.Discarded)
	}
	if p, c, fl := pendingCount(t, st); p+c+fl != 0 {
		t.Fatalf("outbox left: %d %d %d", p, c, fl)
	}
	if _, ok, err := st.PlanRefusedAt(context.Background(), plan.CustomFields, "w1"); err != nil || !ok {
		t.Fatalf("the 402 is not recorded: %v %v", ok, err)
	}
}

// A 400 that names one field takes out that field only; the other is sent.
func TestCreateFieldsNamedRefusalWithdrawsThatOne(t *testing.T) {
	f := &createFieldsAsana{refuse: func(cf map[string]any) (int, string) {
		if _, ok := cf["cf1"]; ok {
			return http.StatusBadRequest, "custom_fields: cf1: enum option o1 is disabled"
		}
		return 0, ""
	}}
	s, st := setupCreateFields(t, f)
	res, err := s.Push(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(f.bodies) != 2 {
		t.Fatalf("want 2 creates, got %v", f.bodies)
	}
	cf, _ := f.bodies[1]["custom_fields"].(map[string]any)
	if _, ok := cf["cf1"]; ok || cf["cf2"] == nil {
		t.Fatalf("the second create should keep cf2 only: %v", f.bodies[1])
	}
	if len(res.Discarded) != 1 {
		t.Fatalf("want 1 field dropped, got %+v", res.Discarded)
	}
	if _, ok, _ := st.PlanRefusedAt(context.Background(), plan.CustomFields, "w1"); ok {
		t.Fatal("a 400 must not be recorded as the plan's")
	}
}

// Withdrawing records the value the create sent, and keeps a newer value the user set
// meanwhile (its own entry) in the cache.
func TestWithdrawCreateFieldsKeepsNewerValue(t *testing.T) {
	ctx := context.Background()
	var st *store.Store
	var local string
	f := &createFieldsAsana{}
	f.refuse = func(map[string]any) (int, string) {
		// While the create is being sent, the user sets 見積 to 7.
		if _, err := st.SetCustomFieldLocal(ctx, local, "cf2", 7.0, now); err != nil {
			t.Error(err)
		}
		return http.StatusPaymentRequired, "Custom fields are a premium feature"
	}
	s, st0 := setupCreateFields(t, f)
	st = st0
	ops, err := st.ListOps(ctx)
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops = %v, %v", ops, err)
	}
	local = ops[0].TaskGID
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Discarded {
		if strings.Contains(d.Summary, "7") {
			t.Errorf("a dropped field is recorded with the user's newer value: %q", d.Summary)
		}
	}
}

// A 400 that names no field takes nothing out: the create fails as before.
func TestCreateFieldsUnnamedRefusalFails(t *testing.T) {
	f := &createFieldsAsana{refuse: func(map[string]any) (int, string) {
		return http.StatusBadRequest, "something is wrong"
	}}
	s, st := setupCreateFields(t, f)
	res, _ := s.Push(context.Background())
	if len(f.bodies) != 1 {
		t.Fatalf("want one create, got %v", f.bodies)
	}
	if len(res.Discarded) != 0 {
		t.Fatalf("nothing should be dropped: %+v", res.Discarded)
	}
	if p, c, fl := pendingCount(t, st); p+c+fl == 0 {
		t.Fatal("the create should stay in the outbox")
	}
}
