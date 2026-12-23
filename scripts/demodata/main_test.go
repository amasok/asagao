package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// demo makes the store of demodata (in Japanese) in a temporary directory and opens it.
func demo(t *testing.T, article bool) *store.Store {
	t.Helper()
	return demoIn(t, article, i18n.Ja)
}

// demoIn is demo in the language l (-lang). The language of the data (lang) stays l until
// the next one, so that count compares with the strings in l.
func demoIn(t *testing.T, article bool, l i18n.Lang) *store.Store {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data", "asagao", "store.db")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local) // a Wednesday
	if err := run(ctx, path, now, article, l); err != nil {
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
	tasks, err := st.ListTasks(context.Background(), readmodel.TaskFilter{AssigneeGIDs: []string{me}, Completed: &incomplete})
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
	for _, story := range d.Stories {
		if story.Text == s(question) {
			c.questions++
		}
	}
	thread, _, err := st.DeskThread(ctx, topGID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, cm := range thread {
		if cm.TextMD == s(articleNote) {
			c.thread++
		}
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c.ops = len(ops)
	for _, op := range ops {
		if op.Kind == store.OpAddComment && (op.Payload["text"] == s(outboxNote) || op.Payload["text"] == s(articleNote)) {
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

// TestEnglish: with -lang en the data is the same as in Japanese (the same tasks in the same
// order, so that the tapes move through it with the same keys) and has no Japanese left.
func TestEnglish(t *testing.T) {
	ctx := context.Background()
	for _, article := range []bool{false, true} {
		jaStore := demoIn(t, article, i18n.Ja)
		ja := count(t, jaStore)
		jaProjects, err := jaStore.ListProjects(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		jaMine := gids(myTasks(t, jaStore))
		st := demoIn(t, article, i18n.En)
		if en := count(t, st); en != ja {
			t.Errorf("article=%v: English counts = %+v, Japanese %+v", article, en, ja)
		}
		// My Tasks in the same order (demo.tape moves through it); -article is not recorded.
		if mine := gids(myTasks(t, st)); !article && !slices.Equal(mine, jaMine) {
			t.Errorf("My Tasks = %v in English, %v in Japanese", mine, jaMine)
		}
		projects, err := st.ListProjects(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		// The favorite, then the first project of the first team: where the tapes go.
		if len(projects) != len(jaProjects) || projects[0].GID != jaProjects[0].GID || projects[1].GID != jaProjects[1].GID {
			t.Errorf("article=%v: the projects start differently: %+v, Japanese %+v", article, projects, jaProjects)
		}
		desks, err := st.DeskProjects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(desks) == 0 || desks[0].Name != desk.DefaultProjectName(i18n.En) {
			t.Errorf("article=%v: the local projects are %+v, want %q first", article, desks, desk.DefaultProjectName(i18n.En))
		}
		for name, v := range englishData(t, st, desks) {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if i18n.HasJapanese(string(b)) {
				t.Errorf("article=%v: %s has Japanese: %s", article, name, b)
			}
		}
	}
}

// englishData reads what the screens show of the store: the projects, the tasks with their
// stories, the outbox, the desk and its activity.
func englishData(t *testing.T, st *store.Store, desks []readmodel.ProjectView) map[string]any {
	t.Helper()
	ctx := context.Background()
	out := map[string]any{"local projects": desks}
	add := func(name string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = v
	}
	projects, err := st.ListProjects(ctx, false)
	add("projects", projects, err)
	users, err := st.ListUsers(ctx)
	add("users", users, err)
	tasks, err := st.ListTasks(ctx, readmodel.TaskFilter{})
	add("tasks", tasks, err)
	for _, task := range tasks {
		d, err := st.GetTask(ctx, task.GID)
		add("task "+task.GID, d, err)
	}
	ops, err := st.ListOps(ctx)
	add("outbox", ops, err)
	for _, p := range desks {
		dt, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: p.GID})
		add("local tasks of "+p.GID, dt, err)
	}
	activity, err := st.DeskActivity(ctx, 0, 0)
	add("local activity", activity, err)
	thread, _, err := st.DeskThread(ctx, topGID, 0, 0)
	add("local thread", thread, err)
	if len(tasks) < 10 || len(activity) < 10 {
		t.Errorf("read too little: %d tasks, %d activity rows", len(tasks), len(activity))
	}
	return out
}

func gids(tasks []readmodel.TaskSummary) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.GID
	}
	return out
}

// -watch shows one agent watching for minutes, and only on a store demodata made.
func TestWatch(t *testing.T) {
	ctx := context.Background()
	st := demo(t, false)
	now := time.Now()
	if err := startWatching(ctx, st, now); err != nil {
		t.Fatal(err)
	}
	all, err := st.Watchers(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v, %v", all, err)
	}
	if w := all[0]; agentwatch.StateOf(w, now) != agentwatch.Watching || now.Sub(w.Since) < 3*time.Minute || w.By != agent {
		t.Errorf("%+v", w)
	}

	dir := t.TempDir()
	made, other := filepath.Join(dir, "demo.db"), filepath.Join(dir, "store.db")
	if err := run(ctx, made, now, false, i18n.Ja); err != nil {
		t.Fatal(err)
	}
	if err := watch(ctx, made, time.Millisecond); err != nil {
		t.Error(err)
	}
	if err := watch(ctx, other, time.Millisecond); err == nil {
		t.Error("watched a store that is not there")
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("made the store")
	}
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := watch(ctx, other, time.Millisecond); err == nil {
		t.Error("watched a store next to the one demodata made")
	}
	if b, err := os.ReadFile(other); err != nil || len(b) != 0 {
		t.Errorf("wrote in it: %d bytes, %v", len(b), err)
	}
}
