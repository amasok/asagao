package fakeasana

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// World keeps what the client is told, and shows it in the lists once the lag is over.
func TestWorldKeepsWhatItIsTold(t *testing.T) {
	ctx := context.Background()
	w := NewWorld(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.Now = func() time.Time { return at }
	w.AddProject("p1", "家", Section{GID: "s1", Name: "一"}, Section{GID: "s2", Name: "二"})
	c := asana.NewClient(w.Client())
	c.BaseURL = w.URL

	w.Lag(time.Minute)
	made, err := c.CreateTask(ctx, map[string]any{"name": "親", "projects": []string{"p1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Task(ctx, made.GID); err != nil {
		t.Errorf("asked for by its gid: %v", err)
	}
	listed := func() int {
		ts, err := c.Tasks(ctx, asana.TaskQuery{Project: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		return len(ts)
	}
	if n := listed(); n != 0 {
		t.Errorf("%d listed before the lag is over", n)
	}
	at = at.Add(time.Minute)
	if n := listed(); n != 1 {
		t.Errorf("%d listed after it", n)
	}

	w.AddTask(Task{Name: "子", Parent: made.GID, By: "u2"})
	w.AddItem(Item{Kind: Comment, On: made.GID, Text: "x"})
	ts := w.Tasks()
	if len(ts) != 2 || ts[0].By != Me || ts[0].Section != "s1" || ts[1].By != "u2" || len(w.Items()) != 1 {
		t.Errorf("tasks %+v, items %+v", ts, w.Items())
	}
	if err := c.DeleteTask(ctx, made.GID); err != nil { // with all under it
		t.Fatal(err)
	}
	if len(w.Tasks()) != 0 || len(w.Items()) != 0 {
		t.Errorf("left: %+v %+v", w.Tasks(), w.Items())
	}
}
