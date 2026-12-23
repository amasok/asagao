package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
)

// A batch's appends (Issue #337) against hidden characters, a mix after a text that
// changes nothing, and the same field of two tasks.

func TestAttackBatchAppendHiddenCharacters(t *testing.T) {
	for name, text := range map[string]string{
		"bidi override": "a\u202eb", "isolate": "a\u2067b", "bidi mark": "a\u200fb", "C1": "a\u009bb",
		"tag character": "a\U000e0041b", "line separator": "a\u2028b", "zero width space": "a\u200bb",
		"BOM": "a\ufeffb", "DEL": "a\x7fb", "NUL": "a\x00b", "tab": "a\tb",
	} {
		e := newBatchFieldsEnv(t, prURL1)
		before := e.outboxCount()
		_, err := e.run(agent(true), app.BatchInput{Writes: []app.BatchWrite{setField("メモ", "x"), appendPR(text)}})
		var be *app.BatchError
		if !errors.As(err, &be) || be.N != 2 || e.outboxCount() != before {
			t.Errorf("%s: err = %v, outbox %d -> %d", name, err, before, e.outboxCount())
		}
	}
}

// A text the field has already queues nothing, yet the batch still cannot set that field
// too: in either order nothing is written.
func TestAttackBatchAppendNoOpThenSet(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	for name, writes := range map[string][]app.BatchWrite{
		"no-op append then set": {appendPR(prURL1), setField("71", "x")},
		"set the same then add": {setField("PR", prURL1), appendPR(prURL2)},
		"append twice then set": {appendPR(prURL2), appendPR(prURL2), setField("pr", "x")},
	} {
		before := e.outboxCount()
		_, err := e.run(agent(true), app.BatchInput{Writes: writes})
		var be *app.BatchError
		if !errors.As(err, &be) || be.N != len(writes) || e.outboxCount() != before {
			t.Errorf("%s: err = %v, outbox %d -> %d", name, err, before, e.outboxCount())
		}
	}
}

// The mix is by task and field: appending to one task's field and setting another task's
// is one batch.
func TestAttackBatchAppendOtherTaskSet(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	ctx := context.Background()
	if err := e.st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "別", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}}}}}); err != nil {
		t.Fatal(err)
	}
	res, err := e.run(agent(true), app.BatchInput{Writes: []app.BatchWrite{appendPR(prURL2),
		w("update_task", "", map[string]any{"gid": "t2", "custom_fields": map[string]any{"PR": prURL3}})}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Writes[0].Seqs) != 1 || len(res.Writes[1].Seqs) != 1 {
		t.Errorf("writes = %+v", res.Writes)
	}
	f, err := e.st.ResolveCustomField(ctx, "t2", "PR")
	if err != nil || f.Display != prURL3 || e.value("PR") != prURL1+" "+prURL2 {
		t.Errorf("t2 = %q, t1 = %q, %v", f.Display, e.value("PR"), err)
	}
}
