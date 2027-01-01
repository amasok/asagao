package app_test

import (
	"context"
	"net/http"
	gosync "sync"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// enumAsana is Asana's t9 with its field 状態 (73) at an option, by its gid and its name
// ("": none).
type enumAsana struct {
	mu        gosync.Mutex
	gid, name string
	puts      int
}

func (f *enumAsana) set(gid, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gid, f.name = gid, name
}

func (f *enumAsana) sent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.puts
}

// enumApproval is newListEnv with an agent's change of 状態 from 進行中 (o1) to
// レビュー中 (o2) waiting for approval, Asana's at o1.
func enumApproval(t *testing.T) (*apvEnv, *enumAsana) {
	t.Helper()
	e := newListEnv(t)
	f := &enumAsana{gid: "o1", name: "進行中"}
	task := func() map[string]any {
		field := map[string]any{"gid": "73", "name": "状態", "resource_subtype": "enum", "type": "enum", "enum_value": nil, "display_value": nil}
		if f.gid != "" {
			field["enum_value"], field["display_value"] = map[string]any{"gid": f.gid, "name": f.name}, f.name
		}
		return map[string]any{"gid": "t9", "name": "PR のタスク", "workspace": map[string]any{"gid": "w1"}, "custom_fields": []any{field}}
	}
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		fakeasana.WriteValue(w, http.StatusOK, task())
	})
	e.srv.Handle("PUT /tasks/t9", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.puts++
		f.gid, f.name = "o2", "レビュー中"
		fakeasana.WriteValue(w, http.StatusOK, task())
	})
	e.queue(func(ctx context.Context) error {
		_, err := e.st.SetCustomFieldLocal(ctx, "t9", "73", "o2", e.now)
		return err
	})
	return e, f
}

// befores are the before of the only change, in the list and in `approval show`.
func befores(t *testing.T, e *apvEnv) (list, show any) {
	t.Helper()
	d, err := e.apv.Show(context.Background(), apvID)
	if err != nil {
		t.Fatal(err)
	}
	it := e.listed()
	if len(it.Changes) != 1 || len(it.Changes[0].Fields) != 1 || it.Changes[0].Fields[0].Before == nil || len(d.Ops) != 1 || len(d.Ops[0].Fields) != 1 {
		t.Fatalf("list %+v, show %+v", it, d.Ops)
	}
	return *it.Changes[0].Fields[0].Before, d.Ops[0].Fields[0].Before
}

// The field changed in Asana before the approval: its before is Asana's value now, by its
// name too, on the screen and once approved (Issue #342); what is sent is what was approved.
func TestApprovalBeforeDisplayReadAgain(t *testing.T) {
	e, f := enumApproval(t)
	f.set("o3", "保留\x1b[31m") // (an option the cache does not know, its name not to be trusted)
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	b := sc.Entries[0].Before
	name, _ := b["display"].(string)
	if b["value"] != "o3" || name == "進行中" || name == "" || name == "保留\x1b[31m" {
		t.Fatalf("shown before = %q", b)
	}
	if res, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)}); err != nil || len(res.Approved) != 1 {
		t.Fatalf("approve = %+v %v", res, err)
	}
	if list, show := befores(t, e); list != name+" (o3)" || show != name+" (o3)" {
		t.Errorf("before: list %q, show %q, want %q and its gid", list, show, name)
	}
	e.push()
	if s, r := e.state(); s != approval.StateDone || f.sent() != 1 {
		t.Errorf("state = %s (%s), sent %d", s, r, f.sent())
	}
}

// The field emptied in Asana before the approval: no old name stays.
func TestApprovalBeforeDisplayEmptied(t *testing.T) {
	e, f := enumApproval(t)
	f.set("", "")
	if res := e.approve(); len(res.Approved) != 1 {
		t.Fatalf("approve = %+v", res)
	}
	if list, show := befores(t, e); list != nil || show != nil {
		t.Errorf("before: list %v, show %v, want none", list, show)
	}
}

// An approval approved before #342 keeps the old name beside the new value: it is sent as
// it was approved, not held for the name.
func TestApprovalOldBeforeDisplayStillSent(t *testing.T) {
	e, f := enumApproval(t)
	f.set("o3", "保留")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	s := app.ShownOf(sc)
	for _, b := range s.Before {
		b["display"] = "進行中"
	}
	if s.Fingerprint, err = e.st.ApprovalFingerprint(e.ctx, apvID, s.Before); err != nil {
		t.Fatal(err)
	}
	if res, err := e.apv.Approve(e.ctx, []app.Shown{s}); err != nil || len(res.Approved) != 1 {
		t.Fatalf("approve = %+v %v", res, err)
	}
	e.push()
	if s, r := e.state(); s != approval.StateDone || f.sent() != 1 {
		t.Errorf("state = %s (%s), sent %d", s, r, f.sent())
	}
}

// The option renamed in Asana after the approval is the same value: sent. Another option of
// the same name is another value: held, nothing sent.
func TestApprovalBeforeComparedByValue(t *testing.T) {
	for _, c := range []struct {
		gid, name string
		state     approval.State
		sent      int
	}{{"o1", "作業中", approval.StateDone, 1}, {"o3", "進行中", approval.StateHeld, 0}} {
		e, f := enumApproval(t)
		if res := e.approve(); len(res.Approved) != 1 {
			t.Fatalf("approve = %+v", res)
		}
		f.set(c.gid, c.name)
		e.push()
		if s, r := e.state(); s != c.state || f.sent() != c.sent {
			t.Errorf("%s %s: state = %s (%s), sent %d", c.gid, c.name, s, r, f.sent())
		}
	}
}
