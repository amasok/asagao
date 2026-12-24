package tui

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// The actions a local-only task or project has, read from the capability table, are the
// ones design.md 4 章 lists (the table that was kept here before Issue #108), and an Asana
// one lacks none.
func TestActionNeedsMatchTheDesign(t *testing.T) {
	offered := []string{"add_task", "add_subtask", "complete", "edit", "due", "move",
		"comment", "comment_editor", "set_parent", "delete_task", "send_to_asana", "copy_to_local",
		"ask_agent", // (Issue #173: a local-only task is asked about too)
		"copy_link", // (Issue #287: its gid is copied)
		"link_pull", // (a local-only task's PRs were linked in the detail already; Issue #326 only names it)
		"assignee"}  // (Issue #296: its own assignee, me / AI / none)
	projectHidden := []string{"statuses", "write_status", "members", "project_fields", "task_from_template",
		"duplicate_project", "project_from_template", "overview", "tag_filter", "field_filter",
		"tags", "manage_tags", "edit_fields", "append_field", "like", "followers", "projects", "images", "browser"}
	for _, a := range (&Model{}).actions() {
		hidden := lacks(gid.PlaceDesk, a.id)
		if lacks(gid.PlaceAsana, a.id) {
			t.Errorf("%s: an Asana task or project lacks it", a.id)
		}
		var want bool
		switch {
		case a.group == groupTask:
			want = !slices.Contains(offered, a.id)
		default:
			want = slices.Contains(projectHidden, a.id)
		}
		if a.id == "copy_to_local" || a.id == "local_thread" {
			continue // deskHides leaves it to its own ready
		}
		if hidden != want {
			t.Errorf("%s (%v): hidden on the desk %v, want %v", a.id, a.group, hidden, want)
		}
	}
}
