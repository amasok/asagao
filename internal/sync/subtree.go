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

// maxTreeReads bounds the requests each of the two ways of asking makes for one delete:
// down from the task to delete, whose number does not depend on how many moves there are,
// and, only for a tree too large for that, up from the tasks moved.
const maxTreeReads = 50

// errPlaceUnknown says that Asana did not tell where a task is: it is asked again by the
// next push.
var errPlaceUnknown = errors.New("where the task is in Asana is not known")

// placeErr is err, of a request for a task's place, when it stops the push (offline, rate
// limited, logged out), else errPlaceUnknown.
func placeErr(err error) error {
	if isNetworkError(err) || isRateLimited(err) || model.IsUnauthorized(err) {
		return err
	}
	return errPlaceUnknown
}

// subtree is what Asana was asked about the tree of the task root, for one delete.
type subtree struct {
	s       *Pusher
	root    string
	read    bool
	under   map[string]bool // the tasks under root
	whole   bool            // under is all of them
	parents map[string]string
	hidden  map[string]bool // the tasks above those moved that Asana does not let be read
	ups     int
	// err is set once Asana failed (after the client's retries): it is not asked again for
	// this delete, however many moves there are.
	err error
}

// load reads the tasks under root, level by level.
func (t *subtree) load(ctx context.Context) error {
	if t.read || t.err != nil {
		return t.err
	}
	t.err = t.readDown(ctx)
	return t.err
}

func (t *subtree) readDown(ctx context.Context) error {
	t.under, t.parents, t.hidden = map[string]bool{}, map[string]string{}, map[string]bool{}
	top, err := t.s.API.Task(ctx, t.root)
	switch {
	case isNotFound(err), isForbidden(err): // nothing to delete, or it cannot be deleted
		t.read, t.whole = true, true
		return nil
	case err != nil:
		return placeErr(err)
	}
	var next []string // with subtasks not read yet
	if top.NumSubtasks > 0 {
		next = append(next, t.root)
	}
	for n := 1; len(next) > 0 && n < maxTreeReads; n++ {
		subs, err := t.s.API.Subtasks(ctx, next[0])
		if err != nil && !isNotFound(err) { // (404: deleted meanwhile, with what is under it)
			return placeErr(err)
		}
		next = next[1:]
		for _, sub := range subs {
			if !t.under[sub.GID] && sub.NumSubtasks > 0 {
				next = append(next, sub.GID)
			}
			t.under[sub.GID] = true
		}
	}
	t.read, t.whole = true, len(next) == 0
	return nil
}

// has reports whether Asana has task gid under root.
func (t *subtree) has(ctx context.Context, gid string) (bool, error) {
	if err := t.load(ctx); err != nil {
		return false, err
	}
	if t.whole {
		return t.under[gid], nil
	}
	seen := map[string]bool{}
	for g := gid; g != "" && !seen[g]; {
		if g == t.root || t.under[g] {
			return true, nil
		}
		seen[g] = true
		parent, ok := t.parents[g]
		if !ok {
			if t.hidden[g] || t.ups >= maxTreeReads {
				return false, errPlaceUnknown
			}
			t.ups++
			task, err := t.s.API.Task(ctx, g)
			switch {
			case isNotFound(err) && g == gid: // gone
			case isNotFound(err), isForbidden(err):
				t.hidden[g] = true
				return false, errPlaceUnknown
			case err != nil:
				t.err = placeErr(err)
				return false, t.err
			case task.Parent != nil:
				parent = task.Parent.GID
			}
			t.parents[g] = parent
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
	note, gone, err := s.whyDeleteWaits(ctx, op)
	if err != nil || gone {
		return gone, err
	}
	if note != op.LastError && (note != "" || !op.Verify) { // (one to verify may have a note of its own)
		if err := s.Store.HoldOp(ctx, op.ID, note); err != nil {
			return false, err
		}
	}
	return note != "", nil
}

// whyDeleteWaits is why the delete op waits ("": it does not). gone: it was taken back.
func (s *Pusher) whyDeleteWaits(ctx context.Context, op outbox.Op) (note string, gone bool, err error) {
	tree := subtree{s: s, root: op.TaskGID}
	outside := map[string]bool{} // by Asana
	for {
		// Read again after each time Asana was asked: a subtask may have been moved meanwhile.
		moves, err := s.Store.UnsentMovesOut(ctx, op.ID, op.TaskGID)
		if err != nil {
			return "", false, err
		}
		if n := len(moves.Out); n == 1 {
			return kept(tDeleteWaits, moves.Out[0].Name), false, nil
		} else if n > 1 {
			return kept(tDeleteWaitsMore, moves.Out[0].Name, n-1), false, nil
		}
		asked, unknown := false, ""
		for i, t := range append(moves.Unsure, moves.Back...) {
			if outside[t.GID] {
				continue
			}
			asked = true
			in, err := tree.has(ctx, t.GID)
			switch {
			case errors.Is(err, errPlaceUnknown):
				if unknown == "" {
					unknown = t.Name
				}
			case err != nil:
				return "", false, err
			case !in:
				outside[t.GID] = true
			case i < len(moves.Unsure):
				return kept(tDeleteWaits, t.Name), false, nil
			case unknown == "":
				ds, err := s.Store.WithdrawDelete(ctx, op.ID, t.Name)
				if errors.Is(err, readmodel.ErrNotFound) { // discarded meanwhile
					err = nil
				}
				s.withdrawn = append(s.withdrawn, ds...)
				return "", true, err
			}
		}
		if unknown != "" {
			return kept(tDeleteUnsure, unknown), false, nil
		}
		if !asked {
			return "", false, nil
		}
	}
}
