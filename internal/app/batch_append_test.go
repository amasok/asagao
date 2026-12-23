package app_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// A batch's appends to text custom fields (Issue #337, openspec agent-info design.md 2).

const (
	prURL1 = "https://github.com/o/r/pull/1"
	prURL2 = "https://github.com/o/r/pull/2"
	prURL3 = "https://github.com/o/r/pull/3"
)

// prSettings are the fields of p1: PR and メモ (texts, by their names) and 作業ステータス.
func prSettings(pr, memo string) []asana.CustomFieldSetting {
	return []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "71", Name: pr, ResourceSubtype: "text"}},
		{CustomField: asana.CustomField{GID: "72", Name: memo, ResourceSubtype: "text"}},
		{CustomField: asana.CustomField{GID: "73", Name: "作業ステータス", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "進行中"}, {GID: "o2", Name: "レビュー中"}}}},
	}
}

// newBatchFieldsEnv is newBatchEnv whose t1 has PR = pr and 作業ステータス = 進行中.
func newBatchFieldsEnv(t *testing.T, pr string) *batchEnv {
	t.Helper()
	e := newBatchEnv(t)
	ctx := context.Background()
	if err := e.st.ReplaceProjectCustomFields(ctx, "p1", prSettings("PR", "メモ")); err != nil {
		t.Fatal(err)
	}
	doing := "進行中"
	if err := e.st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ログイン", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []model.CustomField{
			{GID: "71", Name: "PR", ResourceSubtype: "text", TextValue: &pr, DisplayValue: &pr},
			{GID: "73", Name: "作業ステータス", ResourceSubtype: "enum", EnumValue: &model.EnumOption{GID: "o1", Name: doing}, DisplayValue: &doing},
		}}}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *batchEnv) value(field string) string {
	e.t.Helper()
	f, err := e.st.ResolveCustomField(context.Background(), "t1", field)
	if err != nil {
		e.t.Fatal(err)
	}
	return f.Display
}

func appendPR(text string, more ...any) app.BatchWrite {
	args := map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": text}}
	for i := 0; i+1 < len(more); i += 2 {
		args[more[i].(string)] = more[i+1]
	}
	return w("update_task", "", args)
}

func setField(field string, v any) app.BatchWrite {
	return w("update_task", "", map[string]any{"gid": "t1", "custom_fields": map[string]any{field: v}})
}

// An append and a set, in one write or two, are one approval of two entries with the
// reason; not waiting for approval the values are the same.
func TestBatchAppendAndSet(t *testing.T) {
	both := []app.BatchWrite{appendPR(prURL2, "append_separator", "newline", "custom_fields", map[string]any{"作業ステータス": "レビュー中"})}
	two := []app.BatchWrite{appendPR(prURL2, "append_separator", "newline"), setField("作業ステータス", "レビュー中")}
	for name, writes := range map[string][]app.BatchWrite{"one write": both, "two writes": two} {
		for _, queue := range []bool{true, false} {
			e := newBatchFieldsEnv(t, prURL1)
			res, err := e.run(agent(queue), app.BatchInput{Writes: writes, Reason: "そろえます"})
			if err != nil {
				t.Fatalf("%s, queue %v: %v", name, queue, err)
			}
			if got := e.value("PR"); got != prURL1+"\n"+prURL2 {
				t.Errorf("%s, queue %v: PR = %q", name, queue, got)
			}
			if got := e.value("作業ステータス"); got != "レビュー中" {
				t.Errorf("%s, queue %v: status = %q", name, queue, got)
			}
			if !queue {
				continue
			}
			rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
			if err != nil || len(rec.Ops) != 2 || res.ApprovalID != batchID || !res.ReasonKept || rec.Rationale != "そろえます" {
				t.Fatalf("%s: res %+v, record %+v, %v", name, res, rec, err)
			}
			found := false
			for _, op := range rec.Ops {
				if op.Payload["field"] == "71" {
					found = true
					if !reflect.DeepEqual(op.Payload["append"], []any{prURL2}) || !reflect.DeepEqual(op.Payload["append_seps"], []any{"\n"}) {
						t.Errorf("%s: payload = %v", name, op.Payload)
					}
				}
			}
			if !found {
				t.Errorf("%s: no entry of PR", name)
			}
		}
	}
}

// What a write alone refuses, a batch refuses before anything is written; so are a $ref's
// appends and a field set and appended to in one batch, however it is named.
func TestBatchAppendRefused(t *testing.T) {
	first := w("update_task", "", map[string]any{"gid": "t2", "name": "新しい名前"})
	add := func(args map[string]any) app.BatchWrite {
		if args["gid"] == nil {
			args["gid"] = "t1"
		}
		return w("update_task", "", args)
	}
	m := func(k, v string) map[string]any { return map[string]any{k: v} }
	for name, c := range map[string]struct {
		writes []app.BatchWrite
		want   string
	}{
		"$ref": {[]app.BatchWrite{w("create_task", "m1", map[string]any{"name": "x", "project": "p1"}),
			add(map[string]any{"gid": "$m1", "append_custom_fields": m("PR", prURL1)})}, "create_task"},
		"not a text":            {[]app.BatchWrite{first, add(map[string]any{"append_custom_fields": m("作業ステータス", "x")})}, "作業ステータス"},
		"a control character":   {[]app.BatchWrite{first, appendPR("a\x1b[31mb")}, "PR"},
		"a line break":          {[]app.BatchWrite{first, appendPR("a\nb")}, "PR"},
		"too long a text":       {[]app.BatchWrite{first, appendPR(strings.Repeat("x", 1025))}, "PR"},
		"empty":                 {[]app.BatchWrite{first, appendPR(" ")}, "PR"},
		"null":                  {[]app.BatchWrite{first, add(map[string]any{"append_custom_fields": map[string]any{"PR": nil}})}, "PR"},
		"a number":              {[]app.BatchWrite{first, add(map[string]any{"append_custom_fields": map[string]any{"PR": 1}})}, "args"},
		"separator alone":       {[]app.BatchWrite{first, add(map[string]any{"name": "x", "append_separator": "newline"})}, "append_separator"},
		"separator empty":       {[]app.BatchWrite{first, appendPR(prURL2, "append_separator", "")}, "append_separator"},
		"separator unknown":     {[]app.BatchWrite{first, appendPR(prURL2, "append_separator", "comma")}, "append_separator"},
		"nothing":               {[]app.BatchWrite{first, add(map[string]any{"append_custom_fields": map[string]any{}})}, "変えるもの"},
		"both in one write":     {[]app.BatchWrite{first, appendPR(prURL2, "custom_fields", m("71", "x"))}, "PR"},
		"append then set (gid)": {[]app.BatchWrite{appendPR(prURL2), setField("71", "x")}, "PR"},
		"append then clear":     {[]app.BatchWrite{appendPR(prURL2), setField("pr", nil)}, "PR"},
		"set then append":       {[]app.BatchWrite{setField("pr", "x"), appendPR(prURL2)}, "PR"},
		"no field":              {[]app.BatchWrite{first, add(map[string]any{"append_custom_fields": m("無い", "x")})}, "無い"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, queue := range []bool{true, false} {
				e := newBatchFieldsEnv(t, prURL1)
				before := e.outboxCount()
				_, err := e.run(agent(queue), app.BatchInput{Writes: c.writes})
				var be *app.BatchError
				if !errors.As(err, &be) || be.N != 2 || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("queue %v: err = %v", queue, err)
				}
				if n := e.outboxCount(); n != before {
					t.Errorf("queue %v: outbox %d -> %d", queue, before, n)
				}
				if got := e.value("PR"); got != prURL1 {
					t.Errorf("queue %v: PR = %q", queue, got)
				}
			}
		})
	}
}

// Two appends to one field, named twice differently, are one entry, each text after its
// own separator.
func TestBatchAppendTwiceFolds(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	second := w("update_task", "", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"71": prURL3}})
	res, err := e.run(agent(true), app.BatchInput{Writes: []app.BatchWrite{appendPR(prURL2, "append_separator", "newline"), second}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Writes[0].Seqs, []int{1}) || len(res.Writes[1].Seqs) != 0 || res.Writes[1].FoldedInto != 1 {
		t.Fatalf("writes = %+v", res.Writes)
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil || len(rec.Ops) != 1 {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	p := rec.Ops[0].Payload
	if !reflect.DeepEqual(p["append"], []any{prURL2, prURL3}) || !reflect.DeepEqual(p["append_seps"], []any{"\n", " "}) ||
		p["value"] != prURL1+"\n"+prURL2+" "+prURL3 {
		t.Errorf("payload = %v", p)
	}
}

// The second append's length is checked with the first text added, before anything is
// written.
func TestBatchAppendTwiceTooLong(t *testing.T) {
	long := strings.Repeat("あ", 300) // 900 bytes
	writes := func(n int) []app.BatchWrite {
		return []app.BatchWrite{appendPR(long), appendPR(strings.Repeat("い", 300)), appendPR(strings.Repeat("う", n))}
	}
	// 300+1+300+1 + 1 + n: 1,024 characters at most
	e := newBatchFieldsEnv(t, strings.Repeat("え", 100))
	if _, err := e.run(agent(true), app.BatchInput{Writes: writes(320), DryRun: true}); err != nil {
		t.Fatalf("1,023 characters: %v", err)
	}
	if _, err := e.run(agent(true), app.BatchInput{Writes: writes(321), DryRun: true}); err != nil {
		t.Fatalf("1,024 characters: %v", err)
	}
	before := e.outboxCount()
	_, err := e.run(agent(true), app.BatchInput{Writes: writes(322)})
	var be *app.BatchError
	if !errors.As(err, &be) || be.N != 3 || !strings.Contains(err.Error(), "PR") {
		t.Fatalf("1,025 characters: %v", err)
	}
	if n := e.outboxCount(); n != before {
		t.Errorf("outbox %d -> %d", before, n)
	}
}

// A text the field has already queues nothing: no approval, no reason kept; and so a write
// a later one undoes. With another write there is one, and the write has no entries.
func TestBatchAppendNothingToDo(t *testing.T) {
	back := []app.BatchWrite{w("update_task", "", map[string]any{"gid": "t1", "due_on": "2026-12-24"}),
		w("update_task", "", map[string]any{"gid": "t1", "due_on": "2026-12-20"})}
	for name, writes := range map[string][]app.BatchWrite{"had it": {appendPR(prURL1)}, "set back": back} {
		e := newBatchFieldsEnv(t, prURL1)
		res, err := e.run(agent(true), app.BatchInput{Writes: writes, Reason: "理由"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		last := res.Writes[len(res.Writes)-1]
		if res.ApprovalID != "" || res.ReasonKept || len(res.Writes) != len(writes) || last.Seqs == nil || len(last.Seqs) != 0 || last.FoldedInto != 0 {
			t.Errorf("%s: res = %+v", name, res)
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("%s: %d entries", name, n)
		}
	}
	e := newBatchFieldsEnv(t, prURL1)
	res, err := e.run(agent(true), app.BatchInput{Reason: "理由", Writes: []app.BatchWrite{appendPR(prURL1), setField("作業ステータス", "レビュー中")}})
	if err != nil || res.ApprovalID != batchID || !res.ReasonKept || len(res.Writes[0].Seqs) != 0 || len(res.Writes[1].Seqs) != 1 {
		t.Errorf("with another: %+v, %v", res, err)
	}
}

// The names of two fields swapped between the check and the write: the fields checked are
// written, by their gids. A field renamed as another's gid is not taken for it.
func TestBatchWritesTheFieldsChecked(t *testing.T) {
	for _, queue := range []bool{true, false} {
		e := newBatchFieldsEnv(t, prURL1)
		var seen []string
		swap := func(c app.BatchCheck) error {
			for _, f := range append(append([]app.FieldValue{}, c.Fields...), c.Appends...) {
				seen = append(seen, f.Field.GID)
			}
			return e.st.ReplaceProjectCustomFields(context.Background(), "p1", prSettings("メモ", "PR"))
		}
		if _, err := e.run(agent(queue), app.BatchInput{Allow: swap,
			Writes: []app.BatchWrite{appendPR(prURL2, "custom_fields", map[string]any{"メモ": "覚え書き"})}}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(seen, []string{"72", "71"}) {
			t.Errorf("checked %v", seen)
		}
		if a, b := e.value("71"), e.value("72"); a != prURL1+" "+prURL2 || b != "覚え書き" {
			t.Errorf("queue %v: 71 = %q, 72 = %q", queue, a, b)
		}
	}
	e := newBatchFieldsEnv(t, prURL1)
	rename := func(app.BatchCheck) error { // 71, looked at first, is named "72"
		return e.st.ReplaceProjectCustomFields(context.Background(), "p1", prSettings("72", "メモ"))
	}
	for _, arg := range []string{"append_custom_fields", "custom_fields"} {
		_, err := e.run(agent(false), app.BatchInput{Allow: rename, Writes: []app.BatchWrite{
			w("update_task", "", map[string]any{"gid": "t1", arg: map[string]any{"メモ": prURL2}})}})
		if err == nil || e.value("71") != prURL1 || e.value("メモ") != "" {
			t.Errorf("%s: err = %v, 71 = %q, 72 = %q", arg, err, e.value("71"), e.value("メモ"))
		}
		if err := e.st.ReplaceProjectCustomFields(context.Background(), "p1", prSettings("PR", "メモ")); err != nil {
			t.Fatal(err)
		}
	}
}

// With a confirm token required, a batch of appends only needs one, and it is another's
// once the text or the separator changes; the dry run names the arguments.
func TestBatchAppendConfirm(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	b := e.batchWith(func(b *app.Batch) { b.Required = func() (bool, error) { return true, nil } })
	writes := []app.BatchWrite{appendPR(prURL2, "append_separator", "space")}
	dry, err := b.Run(agent(true), app.BatchInput{Writes: writes, DryRun: true})
	if err != nil || dry.Confirm == "" || !reflect.DeepEqual(dry.Writes[0].Fields, []string{"append_custom_fields", "append_separator"}) {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	for name, other := range map[string]app.BatchInput{
		"none":      {Writes: writes},
		"text":      {Writes: []app.BatchWrite{appendPR(prURL3, "append_separator", "space")}, Confirm: &dry.Confirm},
		"separator": {Writes: []app.BatchWrite{appendPR(prURL2, "append_separator", "newline")}, Confirm: &dry.Confirm},
	} {
		if _, err := b.Run(agent(true), other); !errors.Is(err, app.ErrBatchConfirm) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if n := e.outboxCount(); n != 0 {
		t.Fatalf("%d entries", n)
	}
	if _, err := b.Run(agent(true), app.BatchInput{Writes: writes, Confirm: &dry.Confirm}); err != nil {
		t.Fatal(err)
	}
	if got := e.value("PR"); got != prURL1+" "+prURL2 {
		t.Errorf("PR = %q", got)
	}
}

// A batch's append approved after someone else added a URL in Asana: theirs is kept, and
// the text goes after it.
func TestBatchAppendSentAfterAsanaChanged(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(e.st.ReplaceProjectCustomFields(ctx, "p1", prSettings("PR", "メモ")))
	in := []asana.Membership{{Project: &asana.Ref{GID: "p1"}}}
	field := func(v string) model.CustomField {
		return model.CustomField{GID: "71", Name: "PR", ResourceSubtype: "text", TextValue: &v, DisplayValue: &v}
	}
	must(e.st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "PR のタスク", Workspace: &asana.Ref{GID: "w1"}, Memberships: in,
		CustomFields: []model.CustomField{field(prURL1)}}}))
	theirs := prURL1 + "\n" + prURL3 // changed in Asana since
	now := theirs
	task := func() map[string]any {
		return map[string]any{"gid": "t9", "name": "PR のタスク", "workspace": map[string]any{"gid": "w1"}, "resource_subtype": "default_task",
			"memberships": []any{map[string]any{"project": map[string]any{"gid": "p1"}}},
			"custom_fields": []any{map[string]any{"gid": "71", "name": "PR", "resource_subtype": "text", "type": "text",
				"text_value": now, "display_value": now}}}
	}
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, r *http.Request) { fakeasana.WriteValue(w, http.StatusOK, task()) })
	e.srv.Handle("PUT /tasks/t9", func(w http.ResponseWriter, r *http.Request) {
		cf, _ := fakeasana.Body(r)["custom_fields"].(map[string]any)
		if v, ok := cf["71"].(string); ok {
			now = v
		}
		fakeasana.WriteValue(w, http.StatusOK, task())
	})
	uc := app.NewUseCases(app.Ports{Tasks: e.st, Comments: e.st, Relations: e.st, Sections: e.st, TaskOps: e.st, Desk: e.st,
		Approvals: e.st, ApprovalDecisions: e.st, Batches: e.st}, richtext.Converter{})
	qctx := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "write_batch"}), approval.Queue(apvID, "mcp:x", "write_batch"))
	_, err := uc.Batch(func() time.Time { return e.now }, nil).Run(qctx, app.BatchInput{Writes: []app.BatchWrite{
		w("update_task", "", map[string]any{"gid": "t9", "append_custom_fields": map[string]any{"PR": prURL2}, "append_separator": "newline"})}})
	must(err)
	must(e.st.SealApproval(ctx, apvID, e.now))
	if res := e.approve(); len(res.Approved) != 1 {
		t.Fatalf("approve = %+v", res)
	}
	e.push()
	if want := theirs + "\n" + prURL2; now != want {
		state, reason := e.state()
		t.Errorf("Asana has %q, want %q (%s %s)", now, want, state, reason)
	}
}

var _ app.BatchStore = (*store.Store)(nil)
