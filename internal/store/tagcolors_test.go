package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// A task's tags are read with their colors, in the same order (Issue #268 design 3.1); a tag
// with no color (or one only a task's sync has put, with its name alone) has "". The colors
// are not in the JSON.
func TestTaskTagColors(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "買い物", Color: "dark-green"}, {GID: "g2", Name: "急ぎ", Color: "dark-red"}, {GID: "g3", Name: "外部"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertTasks(ctx, []asana.Task{{GID: "tc", Name: "色",
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		Tags:        []asana.Ref{{GID: "g2", Name: "急ぎ"}, {GID: "g9", Name: "新しい"}, {GID: "g3", Name: "外部"}, {GID: "g1", Name: "買い物"}}}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListTasks(ctx, TaskFilter{ProjectGID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range got {
		if len(task.TagColors) != len(task.Tags) || task.TagColors == nil {
			t.Fatalf("%s: tags %v, colors %#v", task.GID, task.Tags, task.TagColors)
		}
		if task.GID != "tc" {
			continue
		}
		colors := map[string]string{}
		for i, n := range task.Tags {
			colors[n] = task.TagColors[i]
		}
		want := map[string]string{"急ぎ": "dark-red", "新しい": "", "外部": "", "買い物": "dark-green"}
		if len(colors) != len(want) {
			t.Fatalf("tags %v colors %v", task.Tags, task.TagColors)
		}
		for n, c := range want {
			if colors[n] != c {
				t.Errorf("%s: color %q, want %q (tags %v colors %v)", n, colors[n], c, task.Tags, task.TagColors)
			}
		}
		b, err := json.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(b)), "color") || strings.Contains(string(b), "dark-red") {
			t.Errorf("colors in the JSON: %s", b)
		}
		return
	}
	t.Fatalf("no task tc in %v", gids(got))
}
