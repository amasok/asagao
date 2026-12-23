package sync

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asking Asana whether a task is under one to delete, when the cache lacks a task between
// the two (Issue #345).

// maxTreeReads bounds the requests of one pass over the outbox that ask for tasks' places.
// (Asana nests subtasks five deep.)
const maxTreeReads = 50

// treeReads is what one pass asked Asana about the places of tasks. The push lock guards
// it.
type treeReads struct {
	parents   map[string]string // by task ("" the top, or a task that cannot be read)
	n         int
	withdrawn []readmodel.Discard // the deletes taken back, not in the push's result yet
}

// errPlaceUnknown says that Asana did not tell where a task is: it is asked again by the
// next push.
var errPlaceUnknown = errors.New("where the task is in Asana is not known")

// readPlace reads task gid for its place. gone: Asana does not have it, or does not let it
// be read. Other errors are errPlaceUnknown, or one that stops the push (offline, rate
// limited, logged out).
func (s *Pusher) readPlace(ctx context.Context, gid string) (t *model.Task, gone bool, err error) {
	if s.tree.n >= maxTreeReads {
		return nil, false, errPlaceUnknown
	}
	s.tree.n++
	t, err = s.API.Task(ctx, gid)
	switch {
	case err == nil:
		return t, false, nil
	case isNotFound(err), isForbidden(err):
		return nil, true, nil
	case isNetworkError(err) || isRateLimited(err) || model.IsUnauthorized(err):
		return nil, false, err
	}
	return nil, false, errPlaceUnknown
}

// firstUnder is the first of tasks that Asana has under root (nil: none). When it cannot
// tell for one, and no other is there, the error is errPlaceUnknown.
func (s *Pusher) firstUnder(ctx context.Context, tasks []readmodel.TaskName, root string) (*readmodel.TaskName, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	top, gone, err := s.readPlace(ctx, root)
	if err != nil {
		return nil, err
	}
	if gone || top.NumSubtasks == 0 { // nothing to delete with it, or it cannot be deleted
		return nil, nil
	}
	var unknown error
	for i := range tasks {
		under, err := s.isUnder(ctx, tasks[i].GID, root)
		switch {
		case errors.Is(err, errPlaceUnknown):
			unknown = err
		case err != nil:
			return nil, err
		case under:
			return &tasks[i], nil
		}
	}
	return nil, unknown
}

// isUnder follows Asana's parents up from task gid. root can be read, and who can read a
// task can read those under it: one that cannot be read is not under root.
func (s *Pusher) isUnder(ctx context.Context, gid, root string) (bool, error) {
	seen := map[string]bool{}
	for g := gid; g != "" && !seen[g]; {
		if g == root {
			return true, nil
		}
		seen[g] = true
		parent, ok := s.tree.parents[g]
		if !ok {
			t, _, err := s.readPlace(ctx, g)
			if err != nil {
				return false, err
			}
			if t != nil && t.Parent != nil {
				parent = t.Parent.GID
			}
			if s.tree.parents == nil {
				s.tree.parents = map[string]string{}
			}
			s.tree.parents[g] = parent
		}
		g = parent
	}
	return false, nil
}

// waitsForMovesOut reports whether the delete op waits, with a note saying why, for a
// subtask moved out of the task whose move is not in Asana (not sent, failed, awaiting
// approval, ...): Asana would delete it with the task (Issue #341). It only waits for
// parent changes, which never wait for a delete. A move dropped instead of sent withdraws
// the delete (the store's dropSetParent). Where the cache cannot tell whether a subtask is
// in the task's tree, Asana is asked; while it cannot be, the delete waits.
func (s *Pusher) waitsForMovesOut(ctx context.Context, op outbox.Op, _ outbox.DeleteTask) (bool, error) {
	moves, err := s.Store.UnsentMovesOut(ctx, op.ID, op.TaskGID)
	if err != nil {
		return false, err
	}
	note := ""
	switch n := len(moves.Out); {
	case n == 1:
		note = kept(tDeleteWaits, moves.Out[0].Name)
	case n > 1:
		note = kept(tDeleteWaitsMore, moves.Out[0].Name, n-1)
	default:
		moved, err := s.firstUnder(ctx, moves.Unsure, op.TaskGID)
		if err == nil && moved != nil {
			note = kept(tDeleteWaits, moved.Name)
			break
		}
		if err == nil {
			var back *readmodel.TaskName
			if back, err = s.firstUnder(ctx, moves.Back, op.TaskGID); err == nil && back != nil {
				ds, err := s.Store.WithdrawDelete(ctx, op.ID, back.Name)
				s.tree.withdrawn = append(s.tree.withdrawn, ds...)
				return true, err
			}
		}
		if errors.Is(err, errPlaceUnknown) {
			note = kept(tDeleteUnsure, append(moves.Unsure, moves.Back...)[0].Name)
		} else if err != nil {
			return false, err
		}
	}
	if note != op.LastError && (note != "" || !op.Verify) { // (one to verify may have a note of its own)
		if err := s.Store.HoldOp(ctx, op.ID, note); err != nil {
			return false, err
		}
	}
	return note != "", nil
}
