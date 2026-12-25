package outbox

import (
	"cmp"
	"slices"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Sending some changes alone (Issue #331, openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md 2 章):
// what must be sent before them. Only the kinds known to be safe out of their order need
// less than everything queued before them; a kind not listed here, or not known, needs it
// all: a dependency nobody thought of must not lose data.

// needRule is what a change of a kind needs.
type needRule int

const (
	// needsEarlier: every earlier change of its place (the zero value: any kind not listed).
	needsEarlier needRule = iota
	// needsNamed: the earlier changes of the same task, those that make or attach what it
	// names, and the copies queued before it. (What makes something a change names, it needs
	// whatever its kind, and queued later too.)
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
	w.out.Send = w.inSendOrder(w.out.Send)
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
	// What makes what x names goes first even when it was queued later: a change made since is
	// kept in the entry already queued. The maker then does not wait for x.
	switch made, makes := w.makes(e, x) || attachesLater(e, x), w.makes(x, e) || attachesLater(x, e); {
	case made && !makes:
		return true
	case makes && !made:
		return false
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

// MadeOnlyBy is the gid, not of a thing sent yet, of what only sending op makes ("" nothing,
// or it is there already): the changes that name it cannot be kept without op (Issue #422).
// Not a tag made offline, which the next change that adds it makes.
func MadeOnlyBy(op Op) string {
	switch op.Kind {
	case KindAddTag:
		return ""
	case KindGitHubCreateDraft, KindGitHubCreateIssue, KindGitHubAddToProject:
		if gid.IsGitHubNew(op.TaskGID) {
			return op.TaskGID
		}
		return ""
	}
	if made := madeBy(&op); gid.IsLocal(made) {
		return made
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

// SetsAddedField returns the field e adds to a project when x sets a value of it ("" else):
// without e, x cannot be sent to a task that has the field only by that project (Issue
// #442).
func SetsAddedField(e, x Op) string {
	if e.Kind != KindAddFieldSetting || e.ID == x.ID || !attaches(&e, &x) {
		return ""
	}
	f, _ := e.Payload["field"].(string)
	return f
}

// attachesLater reports whether e adds to a project a field that x, a create, sets: the
// values given to a task made here are kept in its create, however late the field came.
func attachesLater(e, x *Op) bool {
	return e.Kind == KindAddFieldSetting && x.Kind == KindCreateTask && attaches(e, x)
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

// inSendOrder is ops in the order they were queued, but each after what it needs. Two may
// come to need each other through others: a section made later than the create kept in it
// needs a comment queued between them, which needs the create. Of these the first goes that
// waits for nothing it cannot do without (mustFollow): the oldest, whatever its kind, for a
// copy takes what was deleted before it if it goes ahead.
func (w *needsWalk) inSendOrder(ops []Op) []Op {
	slices.SortFunc(ops, func(a, b Op) int { return cmp.Compare(a.ID, b.ID) })
	needs := make([]int, len(ops)) // how many not placed yet each needs
	must := make([]int, len(ops))  // and of them, how many it must follow
	for i := range ops {
		for j := range ops {
			if w.needs(&ops[i], &ops[j]) {
				needs[i]++
				if w.mustFollow(&ops[i], &ops[j]) {
					must[i]++
				}
			}
		}
	}
	out, placed := make([]Op, 0, len(ops)), make([]bool, len(ops))
	for range ops {
		next, best := -1, 3
		for i := range ops {
			if placed[i] {
				continue
			}
			rank := 2
			switch {
			case needs[i] == 0:
				rank = 0
			case must[i] == 0:
				rank = 1
			}
			if rank < best {
				next, best = i, rank
			}
			if rank == 0 {
				break
			}
		}
		placed[next] = true
		out = append(out, ops[next])
		for i := range ops {
			if !placed[i] && w.needs(&ops[i], &ops[next]) {
				needs[i]--
				if w.mustFollow(&ops[i], &ops[next]) {
					must[i]--
				}
			}
		}
	}
	return out
}

// mustFollow reports whether x, which needs e, can never go before it: it names what e
// makes, is of the same task, or deletes the task (or the section) e takes one out of.
func (w *needsWalk) mustFollow(x, e *Op) bool {
	return w.makes(e, x) || attachesLater(e, x) || x.TaskGID != "" && x.TaskGID == e.TaskGID ||
		x.Kind == KindDeleteTask && movesOutOf(e, x.TaskGID) || x.Kind == KindDeleteSection && leavesSection(e, x.TaskGID)
}

// leavesSection reports whether e takes a task out of section: Asana deletes only an empty
// one.
func leavesSection(e *Op, section string) bool {
	var from any
	switch e.Kind {
	case KindMoveTask:
		from = e.Base["section"]
	case KindRemoveProject:
		from = e.Payload["section"]
	}
	return section != "" && from == section
}
