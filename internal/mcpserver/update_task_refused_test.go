package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// An update of a task refused part way leaves nothing (Issue #387, openspec/changes/archive/2026-12-25-outbox-core
// proposal.md, 段 6a): not the cache, the outbox, an approval, nor the record.

// refuseRow makes the store refuse to queue an entry of kind (the last one of that kind the
// store is given), as a refusal the checks before the write cannot see.
func refuseRow(t *testing.T, st *store.Store, kind string) {
	t.Helper()
	editSQL(t, st, fmt.Sprintf(`CREATE TRIGGER refuse_row BEFORE INSERT ON outbox WHEN NEW.kind = '%s'
		BEGIN SELECT RAISE(ABORT, 'refused by the test'); END`, kind))
}

func TestRefusedUpdateLeavesNothing(t *testing.T) {
	for _, approve := range []bool{false, true} {
		for _, kind := range []string{"update_task", "add_tag", "remove_tag", "create_enum_option", "set_custom_field",
			"add_dependency", "remove_dependency", "add_follower", "remove_follower", "add_project", "remove_project"} {
			t.Run(fmt.Sprintf("%s approval=%v", kind, approve), func(t *testing.T) {
				s, st, path := everyArgServer(t, approve)
				refuseRow(t, st, kind)
				cs := connectEn(t, s)
				before := dbDump(t, st.Path())
				wantError(t, cs, "update_task", everyArg(), "refused by the test")
				if after := dbDump(t, st.Path()); after != before {
					t.Errorf("the store changed\n%s\nfrom\n%s", after, before)
				}
				for _, l := range auditLines(t, path) {
					if l["event"] == "queued" {
						t.Errorf("recorded as queued: %v", l)
					}
				}
			})
		}
	}
}

// The store's own refusal, which nothing before the write sees: a task made offline takes
// no project before it is sent, however good its name and tags are.
func TestRefusedProjectLeavesTheRestOfTheUpdate(t *testing.T) {
	s, st, _ := everyArgServer(t, false)
	cs := connectEn(t, s)
	var made WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "棚を買う", "project": "p1"}, &made)
	before := dbDump(t, st.Path())
	res := call(t, cs, "update_task", map[string]any{"gid": made.TaskGID, "name": "本棚を買う", "add_tags": []string{"新タグ"},
		"add_projects": []string{"家計"}}, nil)
	if !res.IsError {
		t.Fatal("the project was taken")
	}
	if after := dbDump(t, st.Path()); after != before {
		t.Errorf("the store changed\n%s\nfrom\n%s", after, before)
	}
}

// A batch's write refused part way leaves nothing of itself; the writes before it stay,
// unless the batch waits for approval: then all of it is taken back, as before.
func TestRefusedBatchUpdateLeavesNothingOfIt(t *testing.T) {
	for _, approve := range []bool{false, true} {
		t.Run(fmt.Sprint("approval=", approve), func(t *testing.T) {
			s, st, _ := everyArgServer(t, approve)
			if err := st.UpsertTasks(t.Context(), []asana.Task{{GID: "t4", Name: "前の件", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
				t.Fatal(err)
			}
			refuseRow(t, st, "set_custom_field")
			cs := connectEn(t, s)
			wantError(t, cs, "write_batch", map[string]any{"writes": []any{
				map[string]any{"op": "update_task", "args": map[string]any{"gid": "t4", "name": "前の件 (直した)"}},
				map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "name": "残らない名前",
					"custom_fields": map[string]any{"優先度": "高"}}},
			}}, "refused by the test")
			rows := queuedRows(t, st)
			if approve {
				if len(rows) != 0 {
					t.Errorf("left in the outbox: %v", rows)
				}
			} else if len(rows) != 1 || !strings.HasPrefix(rows[0], "update_task | t4 | ") {
				t.Errorf("rows = %v, want the first write's alone", rows)
			}
			if dump := dbDump(t, st.Path()); strings.Contains(dump, "残らない名前") {
				t.Errorf("part of the refused write is left:\n%s", dump)
			}
		})
	}
}
