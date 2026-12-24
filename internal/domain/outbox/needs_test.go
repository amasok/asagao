package outbox

import (
	"slices"
	"testing"
)

// Every kind is known to be safe out of its order, or needs everything before it: a new
// kind must be decided on.
func TestEveryKindHasANeedRule(t *testing.T) {
	all := []Kind{ // needs every earlier change of Asana's
		KindDuplicateTask, KindMoveTask, KindDeleteTask, KindSetParent, KindAddDependency, KindRemoveDependency,
		KindRenameSection, KindCreateSection, KindDeleteSection, KindInsertSection, KindMoveMySection,
		KindUpdateTag, KindDeleteTag, KindAddTag, KindRemoveTag, KindAddProject, KindRemoveProject,
		KindCreateStatus, KindUpdateProject, KindUpdateProjectBrief, KindMarkNotification,
		KindCreateEnumOption, KindAddFieldSetting, KindRemoveFieldSetting,
	}
	for _, k := range AllKinds() {
		if _, listed := needRules[k]; listed == slices.Contains(all, k) {
			t.Errorf("%s: listed %v, everything before it %v", k, listed, !listed)
		}
	}
	for k := range needRules {
		if !k.Known() {
			t.Errorf("%s is not a kind", k)
		}
	}
	if needRules["a_new_kind"] != needsEarlier || !MustArrive("a_new_kind") {
		t.Error("a kind not known does not need everything before it")
	}
}

// What only one change makes goes with it when it is taken out (Issue #422): every kind
// that makes or creates something is decided on.
func TestMadeOnlyBy(t *testing.T) {
	type p = map[string]any
	const item = "gh:new:abcdefghijklmnopqrstuv"
	made := map[Kind]string{KindCreateTask: "local:t", KindDuplicateTask: "local:t", KindCreateSection: "local:t", KindCreateEnumOption: "local:t",
		KindAddComment: "local:c", KindUploadAttachment: "local:a", KindAddTimeEntry: "local:e", KindCreateStatus: "local:u",
		KindGitHubCreateDraft: item, KindGitHubCreateIssue: item, KindGitHubAddToProject: item}
	for _, k := range AllKinds() {
		op := Op{Kind: k, TaskGID: "local:t", Payload: p{"tag": "local:g", "story_gid": "local:c", "attachment": "local:a", "entry": "local:e", "status": "local:u"}}
		if made[k] == item {
			op.TaskGID = item
		}
		if got := MadeOnlyBy(op); got != made[k] {
			t.Errorf("%s makes %q, want %q", k, got, made[k])
		}
	}
	if got := MadeOnlyBy(Op{Kind: KindCreateSection, TaskGID: "12"}); got != "" {
		t.Errorf("a section there already: %q", got)
	}
}

func TestNeeds(t *testing.T) {
	type p = map[string]any
	op := func(id int64, k Kind, task string, payload p) Op {
		return Op{ID: id, Kind: k, TaskGID: task, Payload: payload, State: StatePending, Place: "asana"}
	}
	in := func(o Op, state State) Op { o.State = state; return o }
	apv := func(o Op, id string) Op { o.ApprovalID = id; return o }
	gh := func(id int64, k Kind, item string, payload p) Op {
		o := op(id, k, item, payload)
		o.Place = PlaceGitHub
		return o
	}
	out := func(id int64, task, from, to string) Op {
		o := op(id, KindSetParent, task, p{"parent": to})
		o.Base = p{"parent": from}
		return o
	}
	name, due := p{"name": "x"}, p{"due_on": "2026-12-25"}

	for _, c := range []struct {
		name                   string
		ops                    []Op
		ids                    []int64
		send, blocked, sending []int64
	}{
		{name: "one alone", ids: []int64{2}, send: []int64{2},
			ops: []Op{op(1, KindUpdateTask, "1", name), op(2, KindUpdateTask, "2", due), op(3, KindUpdateTask, "2", name)}},
		{name: "the same task in its order", ids: []int64{3}, send: []int64{1, 3},
			ops: []Op{op(1, KindUpdateTask, "1", name), op(2, KindUpdateTask, "2", due), op(3, KindAddComment, "1", nil)}},
		{name: "a comment on a task made here, the middle left", ids: []int64{3}, send: []int64{1, 2, 3},
			ops: []Op{op(1, KindCreateTask, "local:a", name), op(2, KindUpdateTask, "local:a", due), op(3, KindAddComment, "local:a", nil), op(4, KindUpdateTask, "local:a", name)}},
		{name: "a subtask's create needs its parent's", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{op(1, KindCreateTask, "local:a", name), op(2, KindCreateTask, "local:b", p{"parent": "local:a"})}},
		{name: "a create in a section made here", ids: []int64{3}, send: []int64{1, 3},
			ops: []Op{op(1, KindCreateSection, "local:s", p{"project": "9"}), op(2, KindUpdateTask, "5", due), op(3, KindCreateTask, "local:b", p{"section": "local:s"})}},
		{name: "an option made here as a value", ids: []int64{4}, send: []int64{1, 2, 4},
			ops: []Op{op(1, KindAddFieldSetting, "9", p{"field": "f"}), op(2, KindCreateEnumOption, "local:o", p{"field": "f"}),
				op(3, KindRemoveFieldSetting, "9", p{"field": "g"}), op(4, KindSetCustomField, "5", p{"field": "f", "value": "local:o"})}},
		{name: "options in a create's fields", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{op(1, KindCreateEnumOption, "local:o", p{"field": "f"}), op(2, KindCreateTask, "local:b", p{"custom_fields": p{"g": []any{"local:o"}}})}},
		{name: "an edit of a comment made here", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{op(1, KindAddComment, "1", p{"story_gid": "local:c"}), op(2, KindUpdateStory, "", p{"story": "local:c"})}},
		{name: "a move needs everything before it", ids: []int64{3}, send: []int64{1, 2, 3},
			ops: []Op{op(1, KindUpdateTask, "1", name), op(2, KindMoveTask, "2", p{"section": "8"}), op(3, KindMoveTask, "3", p{"insert_after": "2"})}},
		{name: "so does a change of the moved task", ids: []int64{3}, send: []int64{1, 2, 3},
			ops: []Op{op(1, KindUpdateTask, "1", name), op(2, KindMoveTask, "2", nil), op(3, KindUpdateTask, "2", due)}},
		{name: "a kind not known", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{op(1, KindUpdateTask, "1", name), op(2, "new_kind", "2", nil)}},
		{name: "empty gids are not the same", ids: []int64{2}, send: []int64{2},
			ops: []Op{op(1, KindUpdateTask, "", name), op(2, KindUpdateTask, "", due)}},

		{name: "a copy goes before what is changed after it", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{op(1, KindDuplicateTask, "local:d", p{"source": "2"}), op(2, KindUpdateTask, "2", due)}},
		{name: "a failed copy does not stop the others", ids: []int64{2}, send: []int64{2},
			ops: []Op{in(op(1, KindDuplicateTask, "local:d", p{"source": "2"}), StateFailed), op(2, KindUpdateTask, "2", due)}},
		{name: "but stops what is on the copy", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(op(1, KindDuplicateTask, "local:d", p{"source": "2"}), StateFailed), op(2, KindUpdateTask, "local:d", due)}},

		{name: "a conflict on the same task is gone past", ids: []int64{2}, send: []int64{2},
			ops: []Op{in(op(1, KindUpdateTask, "1", due), StateConflict), op(2, KindAddComment, "1", nil)}},
		{name: "a failed create is not", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(op(1, KindCreateTask, "local:a", name), StateFailed), op(2, KindAddComment, "local:a", nil)}},
		{name: "nor a failed move, for a delete", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(op(1, KindMoveTask, "1", nil), StateFailed), op(2, KindDeleteTask, "2", nil)}},
		{name: "one being sent", ids: []int64{2}, send: []int64{2}, sending: []int64{1},
			ops: []Op{in(op(1, KindUpdateTask, "1", name), StateSending), op(2, KindUpdateTask, "1", due)}},
		{name: "a state not known stops", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(op(1, KindUpdateTask, "1", name), "new_state"), op(2, KindUpdateTask, "1", due)}},
		{name: "one sent already is nothing to wait for", ids: []int64{2}, send: []int64{2},
			ops: []Op{in(op(1, KindMoveTask, "1", nil), StateSent), op(2, KindDeleteTask, "1", nil)}},
		{name: "only pending ones are chosen", ids: []int64{1, 2, 9}, send: []int64{2},
			ops: []Op{in(op(1, KindUpdateTask, "1", name), StateConflict), op(2, KindUpdateTask, "2", due)}},

		{name: "a delete needs the subtask moved out before it", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{out(1, "c", "p", "q"), op(2, KindDeleteTask, "p", nil)}},
		{name: "and the one moved out after it, sent first", ids: []int64{1}, send: []int64{2, 3, 1},
			ops: []Op{op(1, KindDeleteTask, "p", nil), op(2, KindUpdateTask, "c", name), out(3, "c", "p", "")}},
		{name: "a move out that failed", ids: []int64{1}, send: []int64{1}, blocked: []int64{2},
			ops: []Op{op(1, KindDeleteTask, "p", nil), in(out(2, "c", "p", ""), StateFailed)}},
		{name: "a move out awaiting approval", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(out(1, "c", "p", ""), StateAwaitingApproval), op(2, KindDeleteTask, "p", nil)}},
		{name: "a move out does not wait for the delete", ids: []int64{2}, send: []int64{2},
			ops: []Op{op(1, KindDeleteTask, "p", nil), out(2, "c", "p", "")}},

		// a change made since is kept in the entry already queued, which then names what a later
		// one makes
		{name: "a create moved into a section made later", ids: []int64{3}, send: []int64{2, 1, 3},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"section": "local:s"}), op(2, KindCreateSection, "local:s", p{"project": "9"}), op(3, KindAddComment, "local:a", nil)}},
		{name: "that section alone", ids: []int64{2}, send: []int64{2},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"section": "local:s"}), op(2, KindCreateSection, "local:s", p{"project": "9"})}},
		{name: "with a comment between them", ids: []int64{1}, send: []int64{3, 1, 2},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"section": "local:s"}), op(2, KindAddComment, "local:a", nil), op(3, KindCreateSection, "local:s", p{"project": "9"})}},
		{name: "a move under a parent made later", ids: []int64{1}, send: []int64{2, 1},
			ops: []Op{out(1, "c", "p", "local:n"), op(2, KindCreateTask, "local:n", name)}},
		{name: "under a copy made later, after what the copy takes", ids: []int64{1}, send: []int64{2, 3, 1},
			ops: []Op{out(1, "c", "p", "local:d"), op(2, KindUpdateTask, "5", due), op(3, KindDuplicateTask, "local:d", p{"source": "5"})}},
		{name: "an option made later in a create", ids: []int64{1}, send: []int64{2, 1},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"custom_fields": p{"f": "local:o"}}), op(2, KindCreateEnumOption, "local:o", p{"field": "f"})}},
		{name: "a field added later that a create sets", ids: []int64{1}, send: []int64{2, 1},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"custom_fields": p{"f": "5"}}), op(2, KindAddFieldSetting, "9", p{"field": "f"})}},
		{name: "a section made later that failed", ids: []int64{1}, send: []int64{1}, blocked: []int64{2},
			ops: []Op{op(1, KindCreateTask, "local:a", p{"section": "local:s"}), in(op(2, KindCreateSection, "local:s", nil), StateFailed)}},
		{name: "a tag made offline is made by its first task's", ids: []int64{1}, send: []int64{1},
			ops: []Op{op(1, KindAddTag, "1", p{"tag": "local:t"}), op(2, KindAddTag, "2", p{"tag": "local:t"})}},

		{name: "an approval is sent whole", ids: []int64{3}, send: []int64{1, 2, 3},
			ops: []Op{apv(op(1, KindUpdateTask, "1", name), "A"), apv(op(2, KindUpdateTask, "2", name), "A"), op(3, KindAddComment, "2", nil)}},
		{name: "an approval not given yet", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{apv(in(op(1, KindCreateTask, "local:a", name), StateAwaitingApproval), "A"), op(2, KindUpdateTask, "local:a", due)}},

		{name: "GitHub: the item's own", ids: []int64{4}, send: []int64{2, 4},
			ops: []Op{op(1, KindMoveTask, "1", nil), gh(2, KindGitHubSetField, "gh:PVTI_a", nil), gh(3, KindGitHubSetField, "gh:PVTI_b", nil), gh(4, KindGitHubSetField, "gh:PVTI_a", nil)}},
		{name: "GitHub: a field of what is made", ids: []int64{2}, send: []int64{2}, blocked: []int64{1},
			ops: []Op{in(gh(1, KindGitHubCreateDraft, "gh:new:a", nil), StateFailed), gh(2, KindGitHubSetField, "gh:new:a", nil)}},
		{name: "GitHub: comments on one issue of two projects", ids: []int64{2}, send: []int64{1, 2},
			ops: []Op{gh(1, KindGitHubAddComment, "gh:PVTI_a", p{"content": "gh:I_1"}), gh(2, KindGitHubAddComment, "gh:PVTI_b", p{"content": "gh:I_1"}), gh(3, KindGitHubAddComment, "gh:PVTI_b", p{"content": "gh:I_1"})}},
		{name: "Asana does not wait for GitHub", ids: []int64{2}, send: []int64{2},
			ops: []Op{gh(1, KindGitHubSetField, "x", nil), op(2, KindDeleteTask, "x", nil)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Needs(c.ops, c.ids)
			for _, x := range []struct {
				what string
				got  []Op
				want []int64
			}{{"send", got.Send, c.send}, {"blocked", got.Blocked, c.blocked}, {"sending", got.Sending, c.sending}} {
				var ids []int64
				for _, o := range x.got {
					ids = append(ids, o.ID)
				}
				if !slices.Equal(ids, x.want) {
					t.Errorf("%s = %v, want %v", x.what, ids, x.want)
				}
			}
			if got.Stopped() != (len(c.blocked)+len(c.sending) > 0) {
				t.Errorf("stopped = %v", got.Stopped())
			}
		})
	}
}
