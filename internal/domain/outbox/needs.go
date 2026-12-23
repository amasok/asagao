package outbox

import (
	"cmp"
	"slices"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Sending some changes alone (Issue #331, openspec/changes/tui-leftovers/design-331.md 2 章):
// what must be sent before them. Only the kinds known to be safe out of their order need
// less than everything queued before them; a kind not listed here, or not known, needs it
// all: a dependency nobody thought of must not lose data.

// needRule is what a change of a kind needs.
type needRule int

const (
	// needsEarlier: every earlier change of its place (the zero value: any kind not listed).
	needsEarlier needRule = iota
	// needsNamed: the earlier changes of the same task, those that make or attach what it
	// names, and the copies queued before it.
	needsNamed
	// needsItem: the earlier changes of the same item of GitHub (or, a comment, on the same
	// issue: they would change places).
	needsItem
)

// needRules are the kinds that need less than needsEarlier. (TestEveryKindHasANeedRule
// says which kinds are meant not to be here.)
var needRules = map[Kind]needRule{
	KindUpdateTask:       needsNamed,
	KindSetCustomField:   needsNamed,
	KindAddComment:       needsNamed,
	KindUpdateStory:      needsNamed,
	KindDeleteStory:      needsNamed,
	KindUploadAttachment: needsNamed,
	KindDeleteAttachment: needsNamed,
	KindAddFollower:      needsNamed,
	KindRemoveFollower:   needsNamed,
	KindAddTimeEntry:     needsNamed,
	KindUpdateTimeEntry:  needsNamed,
	KindDeleteTimeEntry:  needsNamed,
	KindCreateTask:       needsNamed,

	KindGitHubSetField:     needsItem,
	KindGitHubAddComment:   needsItem,
	KindGitHubCreateDraft:  needsItem,
	KindGitHubCreateIssue:  needsItem,
	KindGitHubAddToProject: needsItem,
}

// MustArrive reports whether what needs a change of kind k may only be sent once that one
// is done: a change that makes something, or that is not safe out of its order. The others
// are gone past when they are in conflict, failed or await approval, as a push of
// everything does.
func MustArrive(k Kind) bool {
	switch k {
	case KindCreateTask, KindGitHubCreateDraft, KindGitHubCreateIssue, KindGitHubAddToProject:
		return true
	}
	return needRules[k] == needsEarlier
}

// Needed is what sending some changes alone comes to (Needs).
type Needed struct {
	// Send are the changes chosen and those needed first, in the order they are sent.
	Send []Op
	// Blocked are changes needed first that a push does not send now (in conflict, failed,
	// awaiting approval, of a state not known): while there are any, nothing is sent.
	Blocked []Op
	// Sending are changes needed first that a push is sending now: nothing is sent either.
	Sending []Op
}

// Stopped reports whether nothing is to be sent.
func (n Needed) Stopped() bool { return len(n.Blocked) > 0 || len(n.Sending) > 0 }

// Needs says what sending the changes ids of ops alone takes: ops are every change of the
// outbox that is not in its place yet, whatever its state, in the order they were queued.
// Of ids, those that are not pending are left out.
func Needs(ops []Op, ids []int64) Needed {
	w := needsWalk{ops: ops, refs: map[int64]map[string]bool{}, in: map[int64]bool{}}
	for i := range ops {
		if ops[i].State == StatePending && slices.Contains(ids, ops[i].ID) {
			w.add(i)
		}
	}
	for len(w.queue) > 0 { // what is needed by what is needed, too
		x := &ops[w.queue[0]]
		w.queue = w.queue[1:]
		for i := range ops {
			e := &ops[i]
			switch {
			case w.in[e.ID] || e.State == StateSent:
			case w.needs(x, e), x.ApprovalID != "" && x.ApprovalID == e.ApprovalID && x.SentTo() == e.SentTo():
				// (an approval is sent whole)
				w.add(i)
			}
		}
	}
	w.out.Send = inSendOrder(w.out.Send)
	return w.out
}

// NeedsFirst reports whether x needs e, sent before, to have arrived.
func NeedsFirst(x, e Op) bool {
	w := needsWalk{refs: map[int64]map[string]bool{}}
	return w.needs(&x, &e)
}

type needsWalk struct {
	ops   []Op
	refs  map[int64]map[string]bool // what each change names, once asked
	in    map[int64]bool            // decided on
	queue []int                     // to be sent, what they need not looked at yet
	out   Needed
}

func (w *needsWalk) add(i int) {
	op := w.ops[i]
	w.in[op.ID] = true
	switch {
	case op.State == StatePending:
		w.out.Send = append(w.out.Send, op)
		w.queue = append(w.queue, i)
	case op.State == StateSending:
		w.out.Sending = append(w.out.Sending, op)
	case MustArrive(op.Kind) || op.State != StateConflict && op.State != StateFailed && op.State != StateAwaitingApproval:
		w.out.Blocked = append(w.out.Blocked, op)
	}
}

// needs reports whether x needs e first.
func (w *needsWalk) needs(x, e *Op) bool {
	if x.ID == e.ID || x.SentTo() != e.SentTo() {
		return false
	}
	// Asana deletes a task with what is still under it: the delete waits for the changes that
	// move a subtask out, queued after it too (Issue #341), and these never wait for a delete.
	if x.Kind == KindDeleteTask && movesOutOf(e, x.TaskGID) {
		return true
	}
	if e.ID > x.ID {
		return false
	}
	if x.Kind == KindSetParent && e.Kind == KindDeleteTask && e.TaskGID != x.TaskGID {
		return false
	}
	same := x.TaskGID != "" && x.TaskGID == e.TaskGID
	switch needRules[x.Kind] {
	case needsNamed:
		return same || w.makes(e, x) || attaches(e, x) || e.Kind == KindDuplicateTask && !stuck(e)
	case needsItem:
		return same || sameIssue(x, e)
	}
	// (a kind of a newer version goes by its place: GitHub's changes never need more than
	// their item's)
	return x.SentTo() != gid.PlaceGitHub || same
}

// stuck reports a change no push sends until the user does something about it.
func stuck(op *Op) bool {
	return op.State == StateConflict || op.State == StateFailed || op.State == StateAwaitingApproval
}

// movesOutOf reports whether e takes a subtask out from under task.
func movesOutOf(e *Op, task string) bool {
	if e.Kind != KindSetParent || task == "" || e.TaskGID == task {
		return false
	}
	from, _ := e.Base["parent"].(string)
	to, _ := e.Payload["parent"].(string)
	return from == task && to != task
}

// makes reports whether e makes something x names: x cannot be sent before.
func (w *needsWalk) makes(e, x *Op) bool {
	made := madeBy(e)
	if !gid.IsLocal(made) {
		return false
	}
	refs, ok := w.refs[x.ID]
	if !ok {
		refs = namedBy(x)
		w.refs[x.ID] = refs
	}
	return refs[made]
}

// madeBy is the local gid of what sending e makes ("" nothing).
func madeBy(e *Op) string {
	str := func(k string) string { s, _ := e.Payload[k].(string); return s }
	switch e.Kind {
	case KindCreateTask, KindDuplicateTask, KindCreateSection, KindCreateEnumOption:
		return e.TaskGID
	case KindAddTag: // (one made offline is made with its first task)
		return str("tag")
	case KindAddComment:
		return str("story_gid")
	case KindUploadAttachment:
		return str("attachment")
	case KindAddTimeEntry:
		return str("entry")
	case KindCreateStatus:
		return str("status")
	}
	return ""
}

// namedBy are the gids x names: its tasks, its payload's gids and custom field values.
func namedBy(x *Op) map[string]bool {
	out := map[string]bool{}
	var add func(v any)
	add = func(v any) {
		switch v := v.(type) {
		case string:
			if gid.IsLocal(v) {
				out[v] = true
			}
		case []string:
			for _, s := range v {
				add(s)
			}
		case []any:
			for _, e := range v {
				add(e)
			}
		}
	}
	add(TaskDeps(*x))
	for _, k := range gidKeys[x.Kind] {
		add(x.Payload[k])
	}
	for _, v := range fieldValuesOf(x) {
		add(v)
	}
	return out
}

// fieldValuesOf are the custom field values x sets (field gid → value).
func fieldValuesOf(x *Op) map[string]any {
	switch x.Kind {
	case KindSetCustomField:
		if f, _ := x.Payload["field"].(string); f != "" {
			return map[string]any{f: x.Payload["value"]}
		}
	case KindCreateTask, KindUpdateTask:
		fields, _ := x.Payload["custom_fields"].(map[string]any)
		return fields
	}
	return nil
}

// attaches reports whether e adds a field x sets to a project (or takes it out of one), or
// an option to it.
func attaches(e, x *Op) bool {
	switch e.Kind {
	case KindAddFieldSetting, KindRemoveFieldSetting, KindCreateEnumOption:
	default:
		return false
	}
	f, _ := e.Payload["field"].(string)
	_, sets := fieldValuesOf(x)[f]
	return f != "" && sets
}

// sameIssue reports whether x and e are comments on the same issue or pull request, which
// may be an item of several projects.
func sameIssue(x, e *Op) bool {
	if x.Kind != KindGitHubAddComment || e.Kind != KindGitHubAddComment {
		return false
	}
	a, _ := x.Payload["content"].(string)
	b, _ := e.Payload["content"].(string)
	return a != "" && a == b
}

// inSendOrder is ops in the order they were queued, but a delete after the changes that
// move a subtask out of its task.
func inSendOrder(ops []Op) []Op {
	after := map[int64]int64{}
	for i := range ops {
		at := ops[i].ID
		if ops[i].Kind == KindDeleteTask {
			for j := range ops {
				if movesOutOf(&ops[j], ops[i].TaskGID) {
					at = max(at, ops[j].ID)
				}
			}
		}
		after[ops[i].ID] = at
	}
	slices.SortFunc(ops, func(a, b Op) int {
		if c := cmp.Compare(after[a.ID], after[b.ID]); c != 0 {
			return c
		}
		if a.ID == after[a.ID] { // (the change it waits for, then the delete)
			return -1
		}
		if b.ID == after[b.ID] {
			return 1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return ops
}
