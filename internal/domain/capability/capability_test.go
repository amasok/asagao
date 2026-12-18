package capability

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

func TestDeskTableIsTheDeskFields(t *testing.T) {
	d := Of(gid.PlaceDesk)
	if got := d.Fields(Task); !slices.Equal(got, desk.TaskFields) {
		t.Errorf("desk task fields = %v, want %v", got, desk.TaskFields)
	}
	if got := d.Fields(Project); !slices.Equal(got, desk.ProjectFields) {
		t.Errorf("desk project fields = %v, want %v", got, desk.ProjectFields)
	}
	// a local-only task has an assignee of its own (Issue #296); its dependencies come in 段 2
	if got := d.Unsupported(Task, FieldName, FieldAssignee, FieldDueOn, FieldTags, FieldDependencies); !slices.Equal(got, []string{FieldTags, FieldDependencies}) {
		t.Errorf("Unsupported keeps the given order and drops what the desk has: %v", got)
	}
	if got := d.Unsupported(Project, FieldOwner, FieldColor, FieldMembers); !slices.Equal(got, []string{FieldOwner, FieldMembers}) {
		t.Errorf("project: %v", got)
	}
	if d.Can(OpSend) || d.Can(OpFetch) || d.Can(OpGroupBy) || !d.Can(OpRestore) || !d.Can(OpEditKeepsFile) || !d.Can(OpAnyComment) {
		t.Error("the desk sends nothing, fetches nothing, groups by nothing; it keeps what it deletes and edits")
	}
}

func TestAsanaTableHasEverything(t *testing.T) {
	a := Of(gid.PlaceAsana)
	if u := a.Unsupported(Task, asanaTaskFields...); u != nil {
		t.Errorf("Asana lacks %v", u)
	}
	if u := a.Unsupported(Project, FieldOwner, FieldMembers, FieldArchived); u != nil {
		t.Errorf("Asana lacks %v", u)
	}
	if !a.Can(OpSend) || !a.Can(OpFetch) || !a.Can(OpGroupBy) || a.Can(OpRestore) || a.Can(OpAnyComment) {
		t.Error("Asana ops")
	}
}

// GitHub: an item's fields are sent (#106), nothing else is written; no fetch through
// Asana's ways; its projects' items group by their fields and have a page on the web (#105).
func TestGitHubTable(t *testing.T) {
	g := Of(gid.PlaceGitHub)
	if len(g.Fields(Task)) != 1 || !g.Has(Task, FieldCustomFields) || len(g.Fields(Project)) != 0 || !g.Can(OpSend) || g.Can(OpFetch) || g.Can(OpRestore) ||
		!g.Can(OpGroupBy) || !g.Can(OpWebPage) {
		t.Error("GitHub ops")
	}
}

func TestUnknownPlaceHasNothing(t *testing.T) {
	u := Of(gid.PlaceUnknown)
	if u.Place() != gid.PlaceUnknown || u.Has(Task, FieldName) || u.Can(OpSend) || u.Can(OpRestore) {
		t.Error("an unknown place must not be given anything")
	}
	if got := Of(gid.Place(42)).Place(); got != gid.PlaceUnknown {
		t.Errorf("a place this version does not know is unknown, got %v", got)
	}
}

func TestFieldsIsACopy(t *testing.T) {
	f := Of(gid.PlaceDesk).Fields(Task)
	f[0] = "x"
	if desk.TaskFields[0] == "x" {
		t.Fatal("Fields must not hand out the table itself")
	}
}
