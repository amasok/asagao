package app

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

func linkedPull(repo string, n int, state string) readmodel.PullSummary {
	return readmodel.PullSummary{ID: fmt.Sprintf("gh:%s/%d", repo, n), Repo: repo, Number: n, State: state}
}

// The tasks' linked pull requests and their PR field are compared (Issue #167): only the
// Asana tasks, while GitHub is in use; closed ones are not "only linked", nor any when the
// field was cut; "only in the field" are the cache's, none while a link is pending.
func TestFillPRFieldMismatch(t *testing.T) {
	ctx := context.Background()
	var many []string
	for i := 1; i <= 30; i++ {
		many = append(many, fmt.Sprintf("https://github.com/o/r/pull/%d", 100+i))
	}
	f := &fakePullQuery{
		pulls: map[string][]readmodel.PullSummary{
			"1": {linkedPull("o/r", 12, "open")},                                     // field empty
			"2": {linkedPull("o/r", 12, "open")},                                     // same, written otherwise
			"3": {linkedPull("o/r", 12, "closed")},                                   // closed
			"4": {},                                                                  // field only (kept, not kept)
			"5": {{ID: "gh:new"}, linkedPull("o/r", 1, "open")},                      // a pending link
			"6": {linkedPull("x/y", 1, "open")},                                      // field cut
			"7": {linkedPull("o/r", 12, "open")},                                     // no PR field
			"8": {linkedPull("Own/Rep", 3, "merged"), linkedPull("o/r", 13, "open")}, // both sides
		},
		fields: map[string]readmodel.PRFieldValue{
			"1":      {Field: "PR"},
			"2":      {Field: "PR", Text: "https://GitHub.com/O/R/pull/12/files"},
			"3":      {Field: "PR"},
			"4":      {Field: "PR", Text: "https://github.com/o/r/pull/13 other/repo#7"},
			"5":      {Field: "PR", Text: "o/r#13"},
			"6":      {Field: "PR", Text: strings.Join(many, " ")},
			"8":      {Field: "pr", Text: "o/r#14"},
			"desk:1": {Field: "PR", Text: "o/r#13"},
		},
		kept: map[string]bool{"o/r#13": true, "o/r#14": true},
	}
	for i := 101; i <= 130; i++ {
		f.kept[fmt.Sprintf("o/r#%d", i)] = true
	}
	tasks := []readmodel.TaskSummary{{GID: "1"}, {GID: "2"}, {GID: "3"}, {GID: "4"}, {GID: "5"}, {GID: "6"}, {GID: "7"}, {GID: "8"}, {GID: "desk:1"}}

	// GitHub not in use: nothing.
	if err := (Query{Pulls: f}).FillPRFieldMismatch(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		if tk.PRFieldMismatch != nil {
			t.Fatalf("not in use: %s %+v", tk.GID, tk.PRFieldMismatch)
		}
	}
	f.view.InUse = true
	q := (&UseCases{ports: Ports{PullQuery: f}}).WithPRField("Pull").Query()
	if err := q.FillPRFieldMismatch(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	if len(f.fieldAsked) != 1 || f.fieldAsked[0] != "Pull" {
		t.Errorf("field asked: %v", f.fieldAsked)
	}
	first20 := many[:20]
	want := map[string]*readmodel.PRFieldMismatch{
		"1": {Field: "PR", OnlyLinked: []string{"https://github.com/o/r/pull/12"}},
		"4": {Field: "PR", OnlyInField: []string{"https://github.com/o/r/pull/13"}},
		"5": {Field: "PR", OnlyLinked: []string{"https://github.com/o/r/pull/1"}},
		"6": {Field: "PR", OnlyInField: first20},
		"8": {Field: "pr", OnlyLinked: []string{"https://github.com/o/r/pull/13", "https://github.com/Own/Rep/pull/3"},
			OnlyInField: []string{"https://github.com/o/r/pull/14"}},
	}
	for _, tk := range tasks {
		if !reflect.DeepEqual(tk.PRFieldMismatch, want[tk.GID]) {
			t.Errorf("%s: %+v, want %+v", tk.GID, tk.PRFieldMismatch, want[tk.GID])
		}
	}

	// The default name; more than 20 only linked; PullsOfTask gives the same for one task.
	var lots []readmodel.PullSummary
	for i := 1; i <= 23; i++ {
		lots = append(lots, linkedPull("o/r", i, "open"))
	}
	f.pulls["9"], f.fields["9"] = lots, readmodel.PRFieldValue{Field: "PR"}
	f.fieldAsked = nil
	v, err := (Query{Pulls: f}).PullsOfTask(ctx, "9")
	if err != nil || v.FieldMismatch == nil || len(v.FieldMismatch.OnlyLinked) != 20 || v.FieldMismatch.MoreLinked != 3 ||
		v.FieldMismatch.OnlyLinked[0] != "https://github.com/o/r/pull/1" {
		t.Fatalf("PullsOfTask: %+v %v", v.FieldMismatch, err)
	}
	if len(f.fieldAsked) != 1 || f.fieldAsked[0] != "PR" {
		t.Errorf("default field: %v", f.fieldAsked)
	}
	if v, err := (Query{Pulls: f}).PullsOfTask(ctx, "desk:1"); err != nil || v.FieldMismatch != nil {
		t.Errorf("a desk task: %+v %v", v.FieldMismatch, err)
	}
	// A value the store did not read whole is not checked for what is only linked.
	f.pulls["10"], f.fields["10"] = []readmodel.PullSummary{linkedPull("o/r", 12, "open")}, readmodel.PRFieldValue{Field: "PR", Text: "o/r#13", Cut: true}
	v, err = (Query{Pulls: f}).PullsOfTask(ctx, "10")
	if err != nil || v.FieldMismatch == nil || len(v.FieldMismatch.OnlyLinked) != 0 || len(v.FieldMismatch.OnlyInField) != 1 {
		t.Errorf("cut by the store: %+v %v", v.FieldMismatch, err)
	}
}
