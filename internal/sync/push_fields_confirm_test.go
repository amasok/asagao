package sync

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #165 (design 3.2): a confirmed change or an append is decided with the value Asana
// has just before it is sent.

var confirmNow = time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)

// confirmAsana is a fake Asana with task t1: an enum field 優先度 (cf1: o1 高, o2 中, o3 低)
// and a text field PR (cf4). partial: it refuses custom fields in a task read (402), as a
// plan without them does.
type confirmAsana struct {
	mu       stdsync.Mutex
	priority string
	pr       string
	partial  bool
	noDeps   bool // refuses a task read with dependencies (402), not custom fields
	puts     []map[string]any
}

func (a *confirmAsana) taskJSON(withFields bool) string {
	fields := ""
	if withFields {
		names := map[string]string{"o1": "高", "o2": "中", "o3": "低"}
		ev, dv := "null", "null"
		if a.priority != "" {
			ev = fmt.Sprintf(`{"gid":%q,"name":%q,"enabled":true}`, a.priority, names[a.priority])
			dv = fakeasana.Quote(names[a.priority])
		}
		tv := "null"
		if a.pr != "" {
			tv = fakeasana.Quote(a.pr)
		}
		fields = fmt.Sprintf(`,"custom_fields":[{"gid":"cf1","name":"優先度","resource_subtype":"enum","enum_value":%s,"display_value":%s},`+
			`{"gid":"cf4","name":"PR","resource_subtype":"text","text_value":%s,"display_value":%s}]`, ev, dv, tv, tv)
	}
	return `{"gid":"t1","name":"A","modified_at":"2026-12-05T00:00:00Z"` + fields + `}`
}

func newConfirmPush(t *testing.T, priority, pr string) (*confirmAsana, *Syncer, *store.Store) {
	t.Helper()
	a := &confirmAsana{priority: priority, pr: pr}
	fake := fakeasana.New(t)
	fake.Me("me", "Me")
	fake.Handle("GET /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		opt := r.URL.Query().Get("opt_fields")
		withFields := strings.Contains(opt, "custom_fields")
		if a.noDeps && strings.Contains(opt, "dependencies") {
			fakeasana.WriteError(w, http.StatusPaymentRequired, "premium only")
			return
		}
		if withFields && a.partial {
			fakeasana.WriteError(w, http.StatusPaymentRequired, "premium only")
			return
		}
		fakeasana.WriteData(w, a.taskJSON(withFields))
	})
	fake.Handle("PUT /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		body := fakeasana.Body(r)
		a.puts = append(a.puts, body)
		if cf, ok := body["custom_fields"].(map[string]any); ok {
			if v, ok := cf["cf1"]; ok {
				a.priority, _ = v.(string)
			}
			if v, ok := cf["cf4"]; ok {
				a.pr, _ = v.(string)
			}
		}
		fakeasana.WriteData(w, a.taskJSON(true))
	})
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	api := asana.NewClient(fake.Client())
	api.BaseURL, api.MaxRetries = fake.URL, 0
	s := &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"))
	must(st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
			{GID: "o1", Name: "高"}, {GID: "o2", Name: "中"}, {GID: "o3", Name: "低"}}}},
		{CustomField: asana.CustomField{GID: "cf4", Name: "PR", ResourceSubtype: "text"}},
	}))
	task, err := api.Task(ctx, "t1")
	must(err)
	task.Memberships = []asana.Membership{{Project: &asana.Ref{GID: "p1"}}}
	must(st.UpsertTasks(ctx, []asana.Task{*task}))
	return a, s, st
}

func (a *confirmAsana) set(priority, pr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.priority, a.pr = priority, pr
}

func (a *confirmAsana) putCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.puts)
}

func cachedField(t *testing.T, st *store.Store, field string) readmodel.CustomFieldView {
	t.Helper()
	f, err := st.ResolveCustomField(context.Background(), "t1", field)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func writeFields(t *testing.T, st *store.Store, w ...readmodel.FieldWrite) {
	t.Helper()
	if _, err := st.SetCustomFieldsLocal(context.Background(), "t1", w, confirmNow); err != nil {
		t.Fatal(err)
	}
}

func TestPushConfirmedFieldChangedInAsanaIsDropped(t *testing.T) {
	a, s, st := newConfirmPush(t, "o2", "")
	ctx := context.Background()
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"})
	a.set("o3", "") // changed in Asana after the dry run
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := a.putCount(); n != 0 {
		t.Fatalf("%d PUT, want none", n)
	}
	if len(res.Discarded) != 1 || !res.Discarded[0].BeforeChanged || res.Sent != 0 || res.Conflicts != 0 {
		t.Fatalf("result = %+v", res)
	}
	if r := res.Discarded[0].Reason; !strings.Contains(r, "「優先度」") || !strings.Contains(r, "「低」") {
		t.Fatalf("reason = %q", r)
	}
	if f := cachedField(t, st, "cf1"); f.Value != "o3" || f.Display != "低" {
		t.Fatalf("cache = %+v, want Asana's", f)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	if d, _ := st.PendingDiscards(ctx); len(d) != 1 {
		t.Fatalf("pending discards = %+v", d)
	}
}

func TestPushConfirmedFieldAlreadyInAsana(t *testing.T) {
	a, s, st := newConfirmPush(t, "o2", "")
	ctx := context.Background()
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"})
	a.set("o1", "")
	res, err := s.Push(ctx)
	if err != nil || res.Sent != 1 || len(res.Discarded) != 0 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if n := a.putCount(); n != 0 {
		t.Fatalf("%d PUT, want none", n)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestPushConfirmedFieldUnchangedInAsanaIsSent(t *testing.T) {
	a, s, st := newConfirmPush(t, "o2", "")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"})
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if n := a.putCount(); n != 1 || a.priority != "o1" {
		t.Fatalf("%d PUT, Asana has %q", n, a.priority)
	}
}

func TestPushAppendAppendsToAsanasValue(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	a.set("o1", "A C") // someone appended in Asana meanwhile
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 || res.Conflicts != 0 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if a.pr != "A C B" {
		t.Fatalf("Asana has %q, want %q", a.pr, "A C B")
	}
	if f := cachedField(t, st, "cf4"); f.Value != "A C B" {
		t.Fatalf("cache = %+v", f)
	}
}

func TestPushTwoAppendsInOrder(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "C"})
	a.set("o1", "A C") // C is there already
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.pr != "A C B" || a.putCount() != 1 {
		t.Fatalf("Asana has %q after %d PUT", a.pr, a.putCount())
	}
}

func TestPushAppendAlreadyInAsana(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	a.set("o1", "X B")
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if n := a.putCount(); n != 0 {
		t.Fatalf("%d PUT, want none", n)
	}
	if f := cachedField(t, st, "cf4"); f.Value != "X B" {
		t.Fatalf("cache = %+v, want Asana's", f)
	}
}

func TestPushConfirmedOrAppendWaitsForFields(t *testing.T) {
	for name, w := range map[string]readmodel.FieldWrite{
		"confirmed": {FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"},
		"append":    {FieldGID: "cf4", Append: "B"},
	} {
		t.Run(name, func(t *testing.T) {
			a, s, st := newConfirmPush(t, "o1", "A")
			ctx := context.Background()
			writeFields(t, st, w)
			a.mu.Lock()
			a.partial = true
			a.mu.Unlock()
			res, err := s.Push(ctx)
			if err != nil || res.Remaining != 1 || res.Failed != 0 || len(res.Discarded) != 0 {
				t.Fatalf("push = %+v, %v", res, err)
			}
			if n := a.putCount(); n != 0 {
				t.Fatalf("%d PUT, want none", n)
			}
			ops, _ := st.ListOps(ctx)
			if len(ops) != 1 || ops[0].State != outbox.StatePending || ops[0].Attempts != 0 {
				t.Fatalf("ops = %+v", ops)
			}
			// Why it waits is shown with the entry.
			if !strings.Contains(ops[0].LastError, "カスタムフィールドの値を読めない") {
				t.Fatalf("last error = %q", ops[0].LastError)
			}
		})
	}
}

// A task read without its optional fields because Asana refused another of them
// (dependencies): the custom fields are read alone, and the change is decided with them.
func TestPushConfirmedOrAppendReadsFieldsAlone(t *testing.T) {
	t.Run("append", func(t *testing.T) {
		a, s, st := newConfirmPush(t, "o1", "A")
		writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
		a.mu.Lock()
		a.noDeps, a.pr = true, "A C"
		a.mu.Unlock()
		res, err := s.Push(context.Background())
		if err != nil || res.Sent != 1 || res.Remaining != 0 {
			t.Fatalf("push = %+v, %v", res, err)
		}
		if a.pr != "A C B" {
			t.Fatalf("Asana has %q", a.pr)
		}
	})
	t.Run("confirmed", func(t *testing.T) {
		a, s, st := newConfirmPush(t, "o2", "")
		writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"})
		a.mu.Lock()
		a.noDeps, a.priority = true, "o3"
		a.mu.Unlock()
		res, err := s.Push(context.Background())
		if err != nil || len(res.Discarded) != 1 || !res.Discarded[0].BeforeChanged || a.putCount() != 0 {
			t.Fatalf("push = %+v, %v, %d PUT", res, err, a.putCount())
		}
	})
}

func TestConfirmedAndAppendAreNotBatched(t *testing.T) {
	_, s, _ := newConfirmPush(t, "o1", "A")
	ctx := context.Background()
	for _, p := range []outbox.SetCustomField{
		{Field: "cf1", Type: "enum", Value: "o2", Confirmed: true},
		{Field: "cf4", Type: "text", Value: "A B", Append: []string{"B"}},
	} {
		op := outbox.Op{ID: 1, Kind: outbox.KindSetCustomField, TaskGID: "t1"}
		if err := outbox.SetPayload(&op, p); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.Pusher().batchEntryFor(ctx, op); err != nil || ok {
			t.Errorf("%+v batched (%v, %v)", p, ok, err)
		}
	}
	// A plain set still is.
	op := outbox.Op{ID: 1, Kind: outbox.KindSetCustomField, TaskGID: "t1"}
	if err := outbox.SetPayload(&op, outbox.SetCustomField{Field: "cf1", Type: "enum", Value: "o2"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Pusher().batchEntryFor(ctx, op); err != nil || !ok {
		t.Errorf("plain set not batched (%v, %v)", ok, err)
	}
}
