package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
)

// The token of a batch is of the custom fields' values as the dry run had them: once one
// has another value, set or appended to, the batch is refused and nothing is written.
func TestBatchConfirmTakesFieldsNow(t *testing.T) {
	for name, c := range map[string]struct {
		write app.BatchWrite
		field string
		now   any
	}{
		"set":    {setField("作業ステータス", "レビュー中"), "73", nil},
		"append": {appendPR(prURL2), "71", prURL3},
	} {
		e := newBatchFieldsEnv(t, prURL1)
		b := e.confirming()
		in := app.BatchInput{Writes: []app.BatchWrite{c.write}, DryRun: true}
		dry, err := b.Run(agent(true), in)
		if err != nil || dry.Confirm == "" {
			t.Fatalf("%s: dry run = %+v, %v", name, dry, err)
		}
		if _, err := e.st.SetCustomFieldLocal(context.Background(), "t1", c.field, c.now, time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		before := e.outboxCount()
		in.DryRun, in.Confirm = false, &dry.Confirm
		if _, err := b.Run(agent(true), in); !errors.Is(err, app.ErrBatchConfirm) {
			t.Errorf("%s: err = %v", name, err)
		}
		if n := e.outboxCount(); n != before {
			t.Errorf("%s: %d entries, had %d", name, n, before)
		}
	}
}

// A dry run shows each change from what the writes before it leave, and the token it gives
// is good for the batch.
func TestBatchDryRunShowsChangesInOrder(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	b := e.confirming()
	in := app.BatchInput{Writes: []app.BatchWrite{setField("作業ステータス", "レビュー中"), setField("作業ステータス", nil),
		appendPR(prURL2), appendPR(prURL3)}, DryRun: true}
	dry, err := b.Run(agent(true), in)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		`[{"name":"作業ステータス","before":"進行中 (o1)","after":"レビュー中 (o2)"}]`,
		`[{"name":"作業ステータス","before":"レビュー中 (o2)","after":null}]`,
		`[{"name":"PR","before":"` + prURL1 + `","after":"` + prURL1 + ` ` + prURL2 + `","append":["` + prURL2 + `"]}]`,
		`[{"name":"PR","before":"` + prURL1 + ` ` + prURL2 + `","after":"` + (prURL1 + " " + prURL2 + " " + prURL3)[:80] + `","append":["` + prURL3 + `"],"cut":["after"]}]`,
	} {
		if got, _ := json.Marshal(dry.Writes[i].Changes); string(got) != want {
			t.Errorf("write %d:\n got %s\nwant %s", i+1, got, want)
		}
	}
	in.DryRun, in.Confirm = false, &dry.Confirm
	if _, err := b.Run(agent(true), in); err != nil {
		t.Error(err)
	}
}
