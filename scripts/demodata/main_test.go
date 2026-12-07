package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

const question = "来週の公開に合わせて、画像の差し替えはいつまでに必要ですか？"

// demo makes the store of demodata in a temporary directory and opens it.
func demo(t *testing.T, article bool) *store.Store {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data", "asagao", "store.db")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local) // a Wednesday
	if err := run(ctx, path, now, article); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// myTasks lists My Tasks as the TUI does (the incomplete tasks of me, in its order).
func myTasks(t *testing.T, st *store.Store) []readmodel.TaskSummary {
	t.Helper()
	incomplete := false
	tasks, err := st.ListTasks(context.Background(), readmodel.TaskFilter{AssigneeGID: me, Completed: &incomplete})
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

type counts struct {
	myTasks, stories, questions, thread, outboxNotes, ops int
	first                                                 string
}

func count(t *testing.T, st *store.Store) counts {
	t.Helper()
	ctx := context.Background()
	var c counts
	tasks := myTasks(t, st)
	c.myTasks = len(tasks)
	if len(tasks) > 0 {
		c.first = tasks[0].GID
	}
	d, err := st.GetTask(ctx, topGID)
	if err != nil {
		t.Fatal(err)
	}
	c.stories = len(d.Stories)
	for _, s := range d.Stories {
		if s.Text == question {
			c.questions++
		}
	}
	thread, _, err := st.DeskThread(ctx, topGID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, cm := range thread {
		if cm.TextMD == articleNote {
			c.thread++
		}
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c.ops = len(ops)
	for _, op := range ops {
		if op.Kind == store.OpAddComment && (op.Payload["text"] == outboxNote || op.Payload["text"] == articleNote) {
			c.outboxNotes++
		}
	}
	return c
}

func TestArticle(t *testing.T) {
	st := demo(t, true)
	c := count(t, st)
	if c.first != topGID {
		t.Errorf("My Tasks starts with %s, want %s (トップページのデザインを確定する)", c.first, topGID)
	}
	tasks := myTasks(t, st)
	if len(tasks) < 2 || tasks[0].DueOn == tasks[1].DueOn {
		t.Errorf("top is not the only task of the first day of My Tasks: %+v", tasks)
	}
	if c.questions != 1 {
		t.Errorf("top has %d questions from a colleague, want 1", c.questions)
	}
	if c.thread != 1 {
		t.Errorf("the desk thread of top has %d notes %q, want 1", c.thread, articleNote)
	}
	if c.outboxNotes != 0 {
		t.Errorf("the outbox has %d comments %q or %q, want none (the note is on the desk)", c.outboxNotes, outboxNote, articleNote)
	}
}

// TestWithoutArticle: without -article the data is as before (for the screenshots of
// docs/images).
func TestWithoutArticle(t *testing.T) {
	c := count(t, demo(t, false))
	// The stories of top: 3, and the comment waiting in the outbox. The ops: 3 changes, the
	// comment and the plan sent from the desk.
	want := counts{myTasks: 6, stories: 4, questions: 0, thread: 0, outboxNotes: 1, ops: 5, first: "9000000000004201"}
	if c != want {
		t.Errorf("counts = %+v, want %+v", c, want)
	}
	// -article: the question instead of the comment waiting in the outbox.
	art := count(t, demo(t, true))
	if art.myTasks != c.myTasks || art.stories != c.stories || art.ops != c.ops-1 {
		t.Errorf("-article changes more than the question and the note: %+v, without %+v", art, c)
	}
}
