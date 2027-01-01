package sync

import (
	"context"
	"errors"
	"net/http"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending several entries in one request (#28).
//
// Changes to many tasks at once (e.g. completing or moving the tasks selected in the TUI)
// queue one entry per task. Entries next to each other in the queue that only change a
// task that already exists in Asana go out together, up to model.MaxBatchActions in one
// POST /batch: updates (fields, custom fields), moves to a section, and adding or removing
// a tag, a follower, a project or a dependency. Each of them is harmless to repeat, which
// matters because the client retries a batch that got a 5xx.
//
// Anything else ends the group and is sent on its own as before: creates, comments,
// attachments, status updates (later entries use their result), an entry to be checked in
// Asana first (verify), and an entry that refers to something created offline (a local
// gid: its create must go first). A group never holds two entries for the same task, so
// the changes to one task still reach Asana in the order they were made.
//
// What Asana answers to each request is handled like the answer to that entry sent on its
// own (entryPass): conflicts, 404 (dropGone), 4xx, 429 and 401. A request it answers with
// 400 is sent again on its own, which gives the same answer with what it means (e.g. a
// custom field value in a form Asana does not take). When the batch as a whole fails
// (offline, 429, 401, a 5xx after the retries), every entry in it is handled as if its own
// request had failed so: Asana may or may not have applied it. A batch Asana refuses, or
// whose answer cannot be read, is sent again one entry at a time.

// batchEntry is an entry that can be sent in a POST /batch with others.
type batchEntry struct {
	op    outbox.Op // as re-read from the store
	task  string    // the task it changes (an Asana gid)
	write model.BatchWrite
	// project and section are set for KindMoveTask so sendBatch can refresh section order.
	project string
	section string
	// check compares the entry with the task in Asana before sending it (updates, custom
	// fields): the conflicting values, or nil to send it. nil: not compared.
	check func(op outbox.Op, server *model.Task) (map[string]any, error)
	// refresh: read the task again after sending (a move: the answer has no task).
	refresh bool
}

// batchGroup returns the entries at the start of ops (as listed when the pass began) that
// can be sent together, at most model.MaxBatchActions. Fewer than two are not worth a batch.
func (s *Pusher) batchGroup(ctx context.Context, ops []outbox.Op) ([]batchEntry, error) {
	var group []batchEntry
	tasks := map[string]bool{}
	for _, snapshot := range ops {
		if len(group) == model.MaxBatchActions {
			break
		}
		// Re-read like entryPass.begin: an earlier entry may have rewritten this one.
		op, err := s.Store.GetOp(ctx, snapshot.ID)
		if errors.Is(err, readmodel.ErrNotFound) {
			break
		}
		if err != nil {
			return nil, err
		}
		// (an approval's entry is sent alone, checked first: Issue #246, design-send.md 1.2;
		// so is one whose answer was cut short, so that it does not take others with it)
		if op.State != outbox.StatePending || op.Verify || op.Kind != snapshot.Kind || op.ApprovalID != "" || cutBefore(*op) {
			break
		}
		e, ok, err := s.batchEntryFor(ctx, *op)
		if err != nil {
			return nil, err
		}
		if !ok || tasks[e.task] {
			break // sent on its own; a second change to a task waits for the first
		}
		tasks[e.task] = true
		group = append(group, e)
	}
	return group, nil
}

// batchEntryFor builds the request for op if it can go out in a batch (ok).
func (s *Pusher) batchEntryFor(ctx context.Context, op outbox.Op) (e batchEntry, ok bool, err error) {
	task := op.TaskGID
	if !localgid.IsServer(task) || outbox.CheckAsanaOnly(op) != nil {
		return e, false, nil // a local or desk gid: sent (or refused) on its own
	}
	e = batchEntry{op: op, task: task}
	build := handlers[op.Kind].batch
	if build == nil {
		return e, false, nil
	}
	ok, err = build(s, ctx, op, &e)
	return e, ok && err == nil, err
}

// realGID reports whether gid is set and an Asana gid (not one created offline, nor a
// local-only one: gid.IsServer).
func realGID(gid string) bool { return localgid.IsServer(gid) }

// batchSent is what sending one entry of a batch gave (as send returns it).
type batchSent struct {
	out outcome
	err error
}

// pushBatch sends group (see batchGroup) and records what happened to each entry like
// entry does. again lists the entries to handle once more right away (one that changed just
// before it was sent, or to check Asana after a 5xx). An error stops the push, after every
// entry has been recorded (or put back, when nothing was sent yet).
func (p *entryPass) pushBatch(ctx context.Context, group []batchEntry) (again map[int64]bool, err error) {
	live, again, err := p.takeBatch(ctx, group)
	if err != nil {
		return nil, err
	}
	results := p.s.sendBatch(ctx, live)
	var stop error
	for i, e := range live {
		a, err := p.handleOutcome(ctx, e.op, results[i].out, results[i].err, false)
		if err = p.answerCut(ctx, e.op, err); err != nil {
			if stop == nil {
				stop = err
			}
			continue
		}
		again[e.op.ID] = a
	}
	return again, stop
}

// takeBatch marks the entries of group as being sent, their attempts counted (live), and
// puts back those that changed meanwhile (again). On an error none is taken: nothing was
// sent, so those already marked are put back as they were.
func (p *entryPass) takeBatch(ctx context.Context, group []batchEntry) (live []batchEntry, again map[int64]bool, err error) {
	s := p.s
	again = map[int64]bool{}
	var taken []outbox.Op // live, as before it was marked
	defer func() {
		if err == nil {
			return
		}
		for _, op := range taken {
			err = errors.Join(err, s.Store.CancelCountedSend(context.WithoutCancel(ctx), op.ID, op.SentAt))
		}
	}()
	for _, e := range group {
		if ok, err := s.Store.BeginSend(ctx, e.op.ID, s.clock()); err != nil {
			return nil, nil, err
		} else if !ok {
			continue
		}
		before := e.op
		cancel := func() error { return s.Store.CancelSend(context.WithoutCancel(ctx), before.ID, before.SentAt) }
		// Read it again now that it is "sending", as entryPass.begin does: one changed since
		// the group was formed (an edit joined to it) is not sent with the group, but put back
		// and handled from the start, all its checks included. (No entry here is verified, so
		// the sent_at BeginSend sets is not used.)
		op, err := s.Store.GetOp(ctx, e.op.ID)
		if errors.Is(err, readmodel.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, errors.Join(err, cancel())
		}
		if !outbox.SameChange(e.op, *op) {
			if err := cancel(); err != nil {
				return nil, nil, err
			}
			again[e.op.ID] = true
			continue
		}
		e.op = *op
		if err := s.Store.CountAttempt(ctx, e.op.ID, s.clock()); err != nil {
			return nil, nil, errors.Join(err, cancel())
		}
		e.op.Attempts++
		live, taken = append(live, e), append(taken, before)
	}
	return live, again, nil
}

// sendBatch sends entries (already marked "sending") and returns what each gave.
func (s *Pusher) sendBatch(ctx context.Context, entries []batchEntry) []batchSent {
	results := make([]batchSent, len(entries))
	alone := make([]bool, len(entries)) // to send on its own instead
	for i := range entries {
		alone[i] = len(entries) == 1
	}

	// Compare with the tasks in Asana first (one more batch, reading).
	var check []string
	for i, e := range entries {
		if e.check != nil && !alone[i] {
			check = append(check, e.task)
		}
	}
	server := map[string]*model.Task{}
	if len(check) > 0 {
		tasks, _, err := s.API.TasksByGID(ctx, check)
		switch {
		case err == nil:
		case isTemporary(err) || model.IsUnauthorized(err):
			// Nothing was sent: each is handled as if its own read had failed so.
			for i := range results {
				results[i].err = err
			}
			return results
		default: // e.g. an answer that cannot be read: each is sent on its own, as before
			for i := range alone {
				alone[i] = true
			}
		}
		for i := range tasks {
			server[tasks[i].GID] = &tasks[i]
		}
	}
	var writes []model.BatchWrite
	var sentIdx []int // the entry of each write
	for i, e := range entries {
		if alone[i] {
			continue
		}
		if e.check != nil {
			t := server[e.task]
			if t == nil { // not shown to us (gone, or no access): sent alone, it tells which
				alone[i] = true
				continue
			}
			conflicts, err := e.check(e.op, t)
			if err != nil {
				results[i].err = err
				continue
			}
			if conflicts != nil {
				results[i] = batchSent{conflicted, s.Store.MarkOpConflict(ctx, e.op.ID, conflicts)}
				continue
			}
		}
		writes = append(writes, e.write)
		sentIdx = append(sentIdx, i)
	}

	type movedSection struct{ project, section string }
	var moved []string
	var movedSections []movedSection
	addMovedSection := func(project, section string) {
		if section == "" {
			return
		}
		for _, ms := range movedSections {
			if ms.project == project && ms.section == section {
				return
			}
		}
		movedSections = append(movedSections, movedSection{project, section})
	}
	if len(writes) > 0 {
		answers, err := s.API.Batch(ctx, writes)
		switch {
		case err == nil:
		case isTemporary(err) || model.IsUnauthorized(err):
			// Asana may have applied any of them: each is handled as if its own request
			// had failed so.
			for _, i := range sentIdx {
				results[i].err = err
			}
			if isNetworkError(err) || isRateLimited(err) || model.IsUnauthorized(err) {
				// The push stops here: the entries still to be sent alone wait too (not
				// sent, as if their own request had failed so).
				for i := range alone {
					if alone[i] {
						results[i].err, alone[i] = err, false
					}
				}
			}
		default: // the batch was refused, or its answer could not be read: one by one
			for _, i := range sentIdx {
				alone[i] = true
			}
		}
		for k, a := range answers {
			i, e := sentIdx[k], entries[sentIdx[k]]
			var apiErr *model.Error
			switch {
			case a.Err == nil:
				if err := s.Store.CompleteOp(ctx, e.op.ID); err != nil {
					results[i].err = sentNotSaved(err)
					continue
				}
				if a.Task != nil {
					s.refresh(ctx, *a.Task)
				} else if e.refresh {
					moved = append(moved, e.task)
				}
				if e.section != "" {
					addMovedSection(e.project, e.section)
				}
			case errors.As(a.Err, &apiErr) && apiErr.Status == http.StatusBadRequest:
				alone[i] = true // sent alone, the answer says what it means (e.g. pushCustomField)
			default:
				results[i].err = a.Err
			}
		}
	}
	for i, e := range entries {
		if alone[i] {
			results[i].out, results[i].err = s.send(ctx, e.op)
		}
	}
	if len(moved) > 0 { // else the next sync refreshes them
		if tasks, _, err := s.API.TasksByGID(ctx, moved); err == nil {
			for _, t := range tasks {
				s.refresh(ctx, t)
			}
		}
	}
	for _, ms := range movedSections {
		s.refreshSectionOrderAfterMove(ctx, ms.project, ms.section)
	}
	return results
}
