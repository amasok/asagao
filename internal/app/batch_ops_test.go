package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// The kinds of a batch's writes (Issue #387 段 6b, openspec outbox-core design-task.md 3
// 章): what a dry run shows, its confirm token, what the entry point's check is given and
// what is written.

// everyWrite is a batch with a write of each kind, one of them to the task it creates.
func everyWrite() []app.BatchWrite {
	create := w("create_task", "m1", map[string]any{"name": "v1.0", "project": "p1", "section": "s1", "notes": "まとめ",
		"due_on": "+2d", "custom_fields": map[string]any{"PR": prURL3}})
	create.Group = "release"
	return []app.BatchWrite{
		create,
		w("set_parent", "", map[string]any{"gid": "t2", "parent": "$m1"}),
		w("move_task", "", map[string]any{"gid": "t1", "project": "p1", "section": "s1", "insert_before": "t2"}),
		appendPR(prURL2, "append_separator", "newline", "name", "ログイン画面", "custom_fields", map[string]any{"作業ステータス": "レビュー中"}),
		w("add_comment", "", map[string]any{"gid": "t1", "text": "v1.0 に**入れました**"}),
		w("add_comment", "", map[string]any{"gid": "$m1", "text": "作りました"}),
	}
}

// confirming is e's batch with [write] require_confirm on.
func (e *batchEnv) confirming() *app.Batch {
	return e.batchWith(func(b *app.Batch) { b.Required = func() (bool, error) { return true, nil } })
}

// The confirm tokens and what a dry run shows of each write are these very strings: a
// token given before an update of asagao is still the one of the same batch after it.
func TestBatchConfirmTokensPinned(t *testing.T) {
	dry := func(t *testing.T, ws []app.BatchWrite, reason string) app.BatchResult {
		t.Helper()
		e := newBatchFieldsEnv(t, prURL1)
		res, err := e.confirming().Run(agent(true), app.BatchInput{Writes: ws, Reason: reason, DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("a dry run left %d", n)
		}
		return res
	}
	all := everyWrite()
	res := dry(t, all, "リリースの準備")
	if want := "4c633868f6053d67ef98"; res.Confirm != want {
		t.Errorf("confirm = %q, want %q", res.Confirm, want)
	}
	want := []string{
		`{"n":1,"op":"create_task","ref":"m1","group":"release","gid":"$m1","seqs":[],"fields":["custom_fields","due_on","name","notes","project","section"]}`,
		`{"n":2,"op":"set_parent","gid":"t2","seqs":[],"fields":["parent"]}`,
		`{"n":3,"op":"move_task","gid":"t1","seqs":[],"fields":["insert_before","project","section"]}`,
		`{"n":4,"op":"update_task","gid":"t1","seqs":[],"fields":["append_custom_fields","append_separator","custom_fields","name"],` +
			`"changes":[{"name":"PR","before":"` + prURL1 + `","after":"` + prURL1 + ` ` + prURL2 + `","append":["` + prURL2 + `"]},{"name":"作業ステータス","before":"進行中 (o1)","after":"レビュー中 (o2)"}]}`,
		`{"n":5,"op":"add_comment","gid":"t1","seqs":[],"fields":["text"]}`,
		`{"n":6,"op":"add_comment","gid":"$m1","seqs":[],"fields":["text"]}`,
	}
	for i, wr := range res.Writes {
		raw, err := json.Marshal(wr)
		if err != nil {
			t.Fatal(err)
		}
		if i >= len(want) || string(raw) != want[i] {
			t.Errorf("write %d = %s", i+1, raw)
		}
	}
	// alone: the kinds that ask for a token, and theirs ("" for none)
	plain := w("create_task", "", map[string]any{"name": "x", "project": "p1"})
	for _, tc := range []struct {
		name, token string
		w           app.BatchWrite
	}{
		{"create_task with fields", "6f4fac9d4fd5b29b506c", all[0]},
		{"create_task", "", plain},
		{"set_parent", "", w("set_parent", "", map[string]any{"gid": "t2", "parent": "t1"})},
		{"move_task", "", all[2]},
		{"update_task that appends", "5d5284e354107bfd8c45", appendPR(prURL2)},
		{"update_task that sets", "7aa118fb7918390193c1", setField("作業ステータス", "レビュー中")},
		{"update_task", "", w("update_task", "", map[string]any{"gid": "t1", "name": "別の名前"})},
		{"add_comment", "b2c2ae9020b0acad58c7", all[4]},
	} {
		if got := dry(t, []app.BatchWrite{tc.w}, "").Confirm; got != tc.token {
			t.Errorf("%s: confirm = %q, want %q", tc.name, got, tc.token)
		}
	}
	if got := dry(t, []app.BatchWrite{plain}, "").Writes[0]; got.GID != "" {
		t.Errorf("a create without a ref is of %q", got.GID)
	}
}

// What the entry point's check is given of each kind, and the entries each queues, in
// order, once the token is given.
func TestBatchEveryKindWritten(t *testing.T) {
	for _, op := range app.BatchOps {
		if !slices.ContainsFunc(everyWrite(), func(w app.BatchWrite) bool { return w.Op == op }) {
			t.Errorf("everyWrite has no %s: add one, and its token to TestBatchConfirmTokensPinned", op)
		}
	}
	e := newBatchFieldsEnv(t, prURL1)
	b := e.confirming()
	var seen []string
	allow := func(c app.BatchCheck) error {
		gids := func(fs []app.FieldValue) (out []string) {
			for _, f := range fs {
				out = append(out, f.Field.GID)
			}
			return out
		}
		seen = append(seen, fmt.Sprintf("%d %s kind=%v sets=%v appends=%v", c.N, c.Op, c.Kind != nil, gids(c.Fields), gids(c.Appends)))
		return nil
	}
	in := app.BatchInput{Writes: everyWrite(), DryRun: true, Allow: allow}
	dry, err := b.Run(agent(true), in)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{
		"1 create_task kind=true sets=[71] appends=[]",
		"2 set_parent kind=false sets=[] appends=[]",
		"3 move_task kind=false sets=[] appends=[]",
		"4 update_task kind=false sets=[73] appends=[71]",
		"5 add_comment kind=false sets=[] appends=[]",
		"6 add_comment kind=false sets=[] appends=[]",
	}; !reflect.DeepEqual(seen, want) {
		t.Errorf("checked:\n%s", strings.Join(seen, "\n"))
	}
	in.DryRun, in.Confirm = false, &dry.Confirm
	res, err := b.Run(agent(true), in)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	made := res.Writes[0].GID
	if !strings.HasPrefix(made, "local:") || res.Writes[5].GID != made {
		t.Errorf("made %q, commented on %q", made, res.Writes[5].GID)
	}
	random := regexp.MustCompile(`local:[0-9a-f]+`)
	writeOf := map[int]int{}
	for _, wr := range res.Writes {
		for _, seq := range wr.Seqs {
			writeOf[seq] = wr.N
		}
	}
	var got []string
	for _, op := range rec.Ops {
		raw, err := json.Marshal(op.Payload)
		if err != nil {
			t.Fatal(err)
		}
		s := fmt.Sprintf("%d %s %s %s", writeOf[op.ApprovalSeq], op.Kind, op.TaskGID, raw)
		got = append(got, random.ReplaceAllString(strings.ReplaceAll(s, made, "$m1"), "local:x"))
	}
	want := []string{
		`1 create_task $m1 {"custom_fields":{"71":"https://github.com/o/r/pull/3"},"due_on":"2026-12-20","html_notes":"\u003cbody\u003eまとめ\u003c/body\u003e","name":"v1.0","notes":"まとめ","project":"p1","section":"s1","workspace":"w1"}`,
		`2 set_parent t2 {"parent":"$m1","parent_name":"v1.0"}`,
		`3 move_task t1 {"insert_before":"t2","project":"p1","section":"s1","section_name":"A"}`,
		`4 update_task t1 {"name":"ログイン画面"}`,
		`4 set_custom_field t1 {"display":"レビュー中","field":"73","field_name":"作業ステータス","type":"enum","value":"o2"}`,
		`4 set_custom_field t1 {"append":["https://github.com/o/r/pull/2"],"append_seps":["\n"],"display":"https://github.com/o/r/pull/1\nhttps://github.com/o/r/pull/2","field":"71","field_name":"PR","type":"text","value":"https://github.com/o/r/pull/1\nhttps://github.com/o/r/pull/2"}`,
		`5 add_comment t1 {"html_text":"\u003cbody\u003ev1.0 に\u003cstrong\u003e入れました\u003c/strong\u003e\u003c/body\u003e","story_gid":"local:x","text":"v1.0 に入れました"}`,
		`6 add_comment $m1 {"html_text":"\u003cbody\u003e作りました\u003c/body\u003e","story_gid":"local:x","text":"作りました"}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("queued:\n%s", strings.Join(got, "\n"))
	}
}
