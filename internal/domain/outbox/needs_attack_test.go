package outbox

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// Needs over random outboxes (Issue #331): what it gives to send holds together.
func TestAttackNeedsRandom(t *testing.T) {
	kinds := []Kind{KindUpdateTask, KindAddComment, KindCreateTask, KindDeleteTask, KindSetParent,
		KindMoveTask, KindDuplicateTask, KindSetCustomField, "from_the_future"}
	states := []string{StatePending, StatePending, StatePending, StateConflict, StateFailed, StateSending, StateAwaitingApproval, StateSent}
	tasks := []string{"1", "2", "3", "local:a"}
	r := rand.New(rand.NewPCG(1, 2))
	for n := range 20000 {
		var ops []Op
		for i := range 1 + r.IntN(8) {
			op := Op{ID: int64(i + 1), Kind: kinds[r.IntN(len(kinds))], TaskGID: tasks[r.IntN(len(tasks))],
				State: states[r.IntN(len(states))], Payload: map[string]any{}, Base: map[string]any{}}
			if op.Kind == KindSetParent {
				op.Base["parent"], op.Payload["parent"] = tasks[r.IntN(len(tasks))], tasks[r.IntN(len(tasks))]
			}
			ops = append(ops, op)
		}
		id := int64(1 + r.IntN(len(ops)))
		got := Needs(ops, []int64{id})
		sent := map[int64]int{}
		for i, op := range got.Send {
			if _, twice := sent[op.ID]; twice || op.State != StatePending {
				t.Fatalf("%d: send %+v of %+v", n, got.Send, ops)
			}
			sent[op.ID] = i
		}
		if got.Stopped() {
			continue
		}
		for _, x := range got.Send {
			for _, e := range ops {
				w := needsWalk{refs: map[int64]map[string]bool{}}
				if w.makes(&x, &e) && !w.makes(&e, &x) && !(x.Kind == KindDeleteTask && movesOutOf(&e, x.TaskGID)) {
					if i, ok := sent[e.ID]; ok && i < sent[x.ID] {
						t.Fatalf("%d: #%d before #%d, which makes what it names: %+v", n, e.ID, x.ID, ops)
					}
					continue // (it waits for x)
				}
				// a delete never overtakes, nor leaves behind, a move out of its task
				if x.Kind == KindDeleteTask && movesOutOf(&e, x.TaskGID) && e.State != StateSent {
					if i, ok := sent[e.ID]; !ok || i > sent[x.ID] {
						t.Fatalf("%d: delete #%d before the move out #%d: %+v", n, x.ID, e.ID, ops)
					}
				}
				// a kind out of the list keeps everything before it: sent, or nothing is
				if needRules[x.Kind] == needsEarlier && e.ID < x.ID && e.State != StateSent &&
					!(x.Kind == KindSetParent && e.Kind == KindDeleteTask && e.TaskGID != x.TaskGID) {
					if _, ok := sent[e.ID]; !ok && (e.State == StatePending || MustArrive(e.Kind)) {
						t.Fatalf("%d: #%d goes without #%d: %+v", n, x.ID, e.ID, ops)
					}
				}
				// changes of one task keep their order
				if e.ID < x.ID && e.TaskGID == x.TaskGID && e.State == StatePending &&
					!(x.Kind == KindSetParent && e.Kind == KindDeleteTask && e.TaskGID != x.TaskGID) {
					if _, ok := sent[e.ID]; !ok {
						t.Fatalf("%d: #%d overtakes #%d of its task: %+v", n, x.ID, e.ID, ops)
					}
				}
			}
		}
		if i := slices.IndexFunc(ops, func(op Op) bool { return op.ID == id }); ops[i].State == StatePending {
			if _, ok := sent[id]; !ok {
				t.Fatalf("%d: the chosen #%d is not sent: %+v", n, id, ops)
			}
		}
	}
}
