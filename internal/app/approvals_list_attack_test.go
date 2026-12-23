package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// What the list of the approvals says (Issue #338) against what `approval show` says, over
// an approval's life, and against rows it cannot read.

// newListEnv is newApvEnv with a task t9 in p1 whose fields are PR (a text), メモ (an
// empty text), 状態 (an enum) and ラベル (an empty multi_enum).
func newListEnv(t *testing.T) *apvEnv {
	t.Helper()
	e := newApvEnv(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	on := true
	opts := []asana.EnumOption{{GID: "o1", Name: "進行中", Enabled: &on}, {GID: "o2", Name: "レビュー中", Enabled: &on}}
	tags := []asana.EnumOption{{GID: "m1", Name: "急ぎ", Enabled: &on}, {GID: "m2", Name: "後で", Enabled: &on}}
	must(e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(e.st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "71", Name: "PR", ResourceSubtype: "text"}},
		{CustomField: asana.CustomField{GID: "72", Name: "メモ", ResourceSubtype: "text"}},
		{CustomField: asana.CustomField{GID: "73", Name: "状態", ResourceSubtype: "enum", EnumOptions: opts}},
		{CustomField: asana.CustomField{GID: "74", Name: "ラベル", ResourceSubtype: "multi_enum", EnumOptions: tags}},
	}))
	url := prURL1
	must(e.st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "PR のタスク", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}}},
		CustomFields: []model.CustomField{
			{GID: "71", Name: "PR", ResourceSubtype: "text", TextValue: &url, DisplayValue: &url},
			{GID: "72", Name: "メモ", ResourceSubtype: "text"},
			{GID: "73", Name: "状態", ResourceSubtype: "enum", EnumValue: &opts[0], DisplayValue: &opts[0].Name},
			{GID: "74", Name: "ラベル", ResourceSubtype: "multi_enum"},
		}}}))
	return e
}

func (e *apvEnv) queueBatch(writes ...app.BatchWrite) {
	e.t.Helper()
	uc := app.NewUseCases(app.Ports{Tasks: e.st, Comments: e.st, Relations: e.st, Sections: e.st, TaskOps: e.st, Desk: e.st,
		Approvals: e.st, ApprovalDecisions: e.st, Batches: e.st}, richtext.Converter{})
	ctx := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "write_batch"}),
		approval.Queue(apvID, "mcp:x", "write_batch"))
	if _, err := uc.Batch(func() time.Time { return e.now }, nil).Run(ctx, app.BatchInput{Writes: writes}); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), apvID, e.now); err != nil {
		e.t.Fatal(err)
	}
}

func onT9(args map[string]any) app.BatchWrite {
	args["gid"] = "t9"
	return w("update_task", "", args)
}

// sameAsShow compares the list with `approval show`: the same entries and targets, and
// each field's before and after ("" being null in the list).
func sameAsShow(t *testing.T, e *apvEnv, when string) readmodel.ApprovalListItem {
	t.Helper()
	it := e.listed()
	d, err := e.apv.Show(context.Background(), apvID)
	if err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	norm := func(v any) string {
		if v == nil || v == "" {
			return "<none>"
		}
		if l, ok := v.([]any); ok && len(l) == 0 {
			return "<none>"
		}
		return strings.ReplaceAll(fmt.Sprint(v), "\n", " ")
	}
	var seqs, wantSeqs []int
	var targets []string
	for _, c := range it.Changes {
		seqs = append(seqs, c.Seq)
	}
	for _, op := range d.Ops {
		wantSeqs = append(wantSeqs, op.Seq)
		if !slices.Contains(targets, op.Target.GID) {
			targets = append(targets, op.Target.GID)
		}
	}
	if !slices.Equal(seqs, wantSeqs) || !slices.Equal(it.TargetGIDs, targets) || it.ChangesOmitted != 0 {
		t.Fatalf("%s: list %v %v (omitted %d), show %v %v", when, seqs, it.TargetGIDs, it.ChangesOmitted, wantSeqs, targets)
	}
	for i, c := range it.Changes {
		op := d.Ops[i]
		if c.Op != op.Op || c.TargetGID != op.Target.GID {
			t.Errorf("%s: #%d is %s %s, show %s %s", when, c.Seq, c.Op, c.TargetGID, op.Op, op.Target.GID)
		}
		var sent []readmodel.ApprovalFieldView
		for _, f := range op.Fields {
			if !f.RemovedByHuman {
				sent = append(sent, f)
			}
		}
		if len(c.Fields) != len(sent) {
			t.Errorf("%s: #%d has %d fields, show %+v", when, c.Seq, len(c.Fields), sent)
			continue
		}
		for _, f := range c.Fields {
			j := slices.IndexFunc(sent, func(s readmodel.ApprovalFieldView) bool { return s.Name == f.Name })
			if j < 0 {
				t.Errorf("%s: #%d: show has no %q: %+v", when, c.Seq, f.Name, sent)
				continue
			}
			var before any
			if f.Before != nil {
				before = *f.Before
			}
			if norm(before) != norm(sent[j].Before) || norm(f.After) != norm(sent[j].After) {
				t.Errorf("%s: #%d %s: list %v -> %v, show %v -> %v", when, c.Seq, f.Name, before, f.After, sent[j].Before, sent[j].After)
			}
		}
	}
	return it
}

// Through a person's edit, an added row, taking one out and putting it back, the approval
// and the sending of it, the list says what `approval show` says.
func TestAttackListFollowsShow(t *testing.T) {
	e := newListEnv(t)
	state := map[string]any{"71": prURL1, "72": "", "73": "o1", "74": []string{}}
	taskJSON := func() map[string]any {
		cf := []any{
			map[string]any{"gid": "71", "name": "PR", "resource_subtype": "text", "type": "text", "text_value": state["71"], "display_value": state["71"]},
			map[string]any{"gid": "72", "name": "メモ", "resource_subtype": "text", "type": "text", "text_value": state["72"]},
			map[string]any{"gid": "73", "name": "状態", "resource_subtype": "enum", "type": "enum", "enum_value": map[string]any{"gid": state["73"]}},
			map[string]any{"gid": "74", "name": "ラベル", "resource_subtype": "multi_enum", "type": "multi_enum", "multi_enum_values": []any{}},
		}
		return map[string]any{"gid": "t9", "name": "PR のタスク", "due_on": "2026-12-20", "workspace": map[string]any{"gid": "w1"},
			"resource_subtype": "default_task", "memberships": []any{map[string]any{"project": map[string]any{"gid": "p1"}}}, "custom_fields": cf}
	}
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteValue(w, http.StatusOK, taskJSON()) })
	e.srv.Handle("PUT /tasks/t9", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteValue(w, http.StatusOK, taskJSON()) })

	e.queueBatch(
		onT9(map[string]any{"append_custom_fields": map[string]any{"PR": prURL2}, "append_separator": "newline",
			"custom_fields": map[string]any{"メモ": "覚え書き", "状態": "レビュー中", "ラベル": "急ぎ,後で"}}),
		onT9(map[string]any{"due_on": "2026-12-24"}),
	)
	it := sameAsShow(t, e, "queued")
	if len(it.Changes) != 5 {
		t.Fatalf("changes = %+v", it.Changes)
	}
	// empty before is null, not "" or "[]"
	for _, c := range it.Changes {
		for _, f := range c.Fields {
			if f.Name == "メモ" || f.Name == "ラベル" {
				if f.Before == nil || *f.Before != nil {
					b, _ := json.Marshal(f)
					t.Errorf("an empty before: %s", b)
				}
			}
		}
	}
	seqOf := func(name string) int {
		t.Helper()
		for _, c := range e.listed().Changes {
			if len(c.Fields) > 0 && c.Fields[0].Name == name {
				return c.Seq
			}
		}
		t.Fatalf("no entry of %s", name)
		return 0
	}
	prepare := func() app.Shown {
		t.Helper()
		sc, err := e.apv.Prepare(e.ctx, apvID)
		if err != nil {
			t.Fatal(err)
		}
		return app.ShownOf(sc)
	}
	// a person rewrites the enum
	if _, err := e.apv.Edit(e.ctx, prepare(), seqOf("状態"), app.EditDoc{"value": "o2"}, app.EditDoc{"value": "o1"}); err != nil {
		t.Fatal(err)
	}
	sameAsShow(t, e, "edited")
	// takes one out, and puts it back
	rng, err := e.apv.ExcludeClosure(e.ctx, apvID, []int{seqOf("due_on")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Exclude(e.ctx, prepare(), rng); err != nil {
		t.Fatal(err)
	}
	if it = sameAsShow(t, e, "taken out"); len(it.Changes) != 4 {
		t.Errorf("taken out: %+v", it.Changes)
	}
	if _, err := e.apv.Restore(e.ctx, prepare(), 1); err != nil {
		t.Fatal(err)
	}
	if it = sameAsShow(t, e, "put back"); len(it.Changes) != 5 {
		t.Errorf("put back: %+v", it.Changes)
	}
	// adds a row
	if _, err := e.apv.AddRows(e.ctx, prepare(), []app.RowInput{{Kind: outbox.KindAddFollower, Target: "t9", Doc: app.EditDoc{"user": "me"}}}); err != nil {
		t.Fatal(err)
	}
	it = e.listed()
	if len(it.Changes) != 6 || !slices.Equal(it.TargetGIDs, []string{"t9"}) {
		t.Errorf("a row added: %v %+v", it.TargetGIDs, it.Changes)
	}
	e.approve()
	before := sameRows(t, e.listed())
	if got := sameRows(t, e.listed()); got != before {
		t.Errorf("reading changed it: %s / %s", before, got)
	}
}

func sameRows(t *testing.T, it readmodel.ApprovalListItem) string {
	t.Helper()
	b, err := json.Marshal([]any{it.TargetGIDs, it.Changes, it.ChangesOmitted, it.Summary, it.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An approval sent in part (one entry sent, one refused by Asana with 400) still lists
// both entries.
func TestAttackListPartlySent(t *testing.T) {
	e := newListEnv(t)
	task := map[string]any{"gid": "t9", "name": "PR のタスク", "due_on": "2026-12-20", "workspace": map[string]any{"gid": "w1"},
		"resource_subtype": "default_task"}
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteValue(w, http.StatusOK, task) })
	e.srv.Handle("PUT /tasks/t9", func(w http.ResponseWriter, _ *http.Request) {
		task["due_on"] = "2026-12-24"
		fakeasana.WriteValue(w, http.StatusOK, task)
	})
	e.srv.Handle("POST /tasks/t9/stories", func(w http.ResponseWriter, _ *http.Request) {
		fakeasana.WriteError(w, http.StatusBadRequest, "no")
	})
	e.queueBatch(onT9(map[string]any{"due_on": "2026-12-24"}), w("add_comment", "", map[string]any{"gid": "t9", "text": "変えました"}))
	e.approve()
	e.push()
	it := e.listed()
	if it.State != approval.StateFailed || len(it.Changes) != 2 || it.ChangesOmitted != 0 || !slices.Equal(it.TargetGIDs, []string{"t9"}) {
		t.Fatalf("partly sent: %+v", it)
	}
}

// A damaged payload or result never stops the list: the entry is counted as omitted, or
// listed without its fields.
func TestAttackListDamaged(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "新"}, e.now)
	})
	db := e.db()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ops := len(e.listed().Changes)
	for _, payload := range []string{"{", `"x"`, "[1]", ""} {
		exec("UPDATE outbox SET payload = ?", payload)
		it := e.listed()
		if it.Changes == nil || it.TargetGIDs == nil || len(it.Changes)+it.ChangesOmitted != ops {
			t.Errorf("payload %q: %+v", payload, it)
		}
	}
	exec("DELETE FROM outbox")
	exec("UPDATE approvals SET state = ?", approval.StateDone)
	for _, result := range []string{
		"garbage", "{}", "[]", `{"entries":null}`,
		`{"entries":[{"seq":1,"kind":"update_task","task_gid":"t1","approved":"garbage"}]}`,
		`{"entries":[{"seq":1,"kind":"made_later","task_gid":"t1","approved":"{\"payload\":{\"path\":\"/secret\"}}"}]}`,
		`{"entries":[{"seq":1,"kind":"upload_attachment","task_gid":"t1","approved":"{\"task_gid\":\"t1\",\"payload\":{\"attachment\":\"local:1\",\"name\":\"a\",\"path\":\"/secret/c\",\"source\":\"/secret/a\"}}"}]}`,
	} {
		exec("UPDATE approvals SET result = ?", result)
		it := e.listed()
		b, _ := json.Marshal(it)
		if it.Changes == nil || it.TargetGIDs == nil || it.ChangesOmitted != max(0, it.Ops-len(it.Changes)) || strings.Contains(string(b), "/secret") {
			t.Errorf("result %s: %s", result, b)
		}
	}
}

// A summary queued before the new order stays as it was, and the fingerprint with it, when
// only read; a list by lane gives that lane's changes only.
func TestAttackListReadsOnlyAndByLane(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	db := e.db()
	const old = "ログインの不具合: update_task"
	if _, err := db.Exec("UPDATE approvals SET summary = ?, lane = 'a'", old); err != nil {
		t.Fatal(err)
	}
	var fp string
	if err := db.QueryRow("SELECT fingerprint FROM approvals").Scan(&fp); err != nil {
		t.Fatal(err)
	}
	for lane, n := range map[string]int{"": 1, "a": 1, "b": 0} {
		v, err := e.apv.ListView(context.Background(), true, lane)
		if err != nil || len(v.Approvals) != n {
			t.Fatalf("lane %q: %+v, %v", lane, v, err)
		}
		if n == 1 && (v.Approvals[0].Summary != old || v.Approvals[0].Fingerprint != fp || len(v.Approvals[0].Changes) != 1) {
			t.Errorf("lane %q: %+v", lane, v.Approvals[0])
		}
	}
	if _, err := e.apv.ShowView(context.Background(), apvID); err != nil {
		t.Fatal(err)
	}
	var summary, after string
	if err := db.QueryRow("SELECT summary, fingerprint FROM approvals").Scan(&summary, &after); err != nil {
		t.Fatal(err)
	}
	if summary != old || after != fp {
		t.Errorf("reading wrote: %q %s -> %q %s", old, fp, summary, after)
	}
}
