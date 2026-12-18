package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Putting right what the outbox did to the desk without it knowing (Issue #99, design.md
// 5 章 "片付けの見回り"), and settling the tasks that may be in Asana.
//
// An asagao process started before the desk existed (an MCP server or a TUI left running
// across the upgrade) sends the outbox without the desk's hooks: a desk task it sent stays
// "being sent" (sent_to "local:..."), though sync_state has its Asana gid. SettleDeskSends
// re-points those; a desk row whose send has left no trace (no mapping, no entry) goes
// back to the desk, as maybe in Asana, for the check below to decide.

// deskSettlePlan is what SettleDeskSends changes.
type deskSettlePlan struct {
	tasksSent    map[string]string // local → real
	tasksLost    []string          // local: no mapping, no create queued
	commentsSent map[string]string // local comments created in Asana: local → real
	commentsLost []string          // local comments with no trace
}

func (p deskSettlePlan) empty() bool {
	return len(p.tasksSent) == 0 && len(p.tasksLost) == 0 && len(p.commentsSent) == 0 && len(p.commentsLost) == 0
}

// planDeskSettle reads in q what SettleDeskSends changes. It changes nothing.
func planDeskSettle(ctx context.Context, q dbQuerier) (deskSettlePlan, error) {
	p := deskSettlePlan{tasksSent: map[string]string{}, commentsSent: map[string]string{}}
	locals, err := deskLocalRefs(ctx, q, deskSentTaskRefs[0])
	if err != nil {
		return p, err
	}
	for _, l := range locals {
		real, err := resultOf(ctx, q, resultPrefixTask, l)
		if err != nil {
			return p, err
		}
		if real != "" {
			p.tasksSent[l] = real
			continue
		}
		var n int
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE task_gid = ? AND kind IN (?, ?)",
			l, OpCreateTask, OpDuplicateTask).Scan(&n); err != nil {
			return p, err
		}
		if n == 0 {
			p.tasksLost = append(p.tasksLost, l)
		}
	}
	locals, err = deskLocalRefs(ctx, q, deskSentCommentRefs[0])
	if err != nil {
		return p, err
	}
	for _, l := range locals {
		real, err := resultOf(ctx, q, resultPrefixStory, l)
		if err != nil {
			return p, err
		}
		if real != "" {
			p.commentsSent[l] = real
			continue
		}
		ops, err := opsWhere(ctx, q, payloadIs(func(c outbox.AddComment) bool { return c.StoryGID == l }), "kind = ?", OpAddComment)
		if err != nil {
			return p, err
		}
		if len(ops) == 0 {
			p.commentsLost = append(p.commentsLost, l)
		}
	}
	return p, nil
}

func deskLocalRefs(ctx context.Context, q dbQuerier, query string) ([]string, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// resultOf returns the Asana gid recorded for local (a mapping of prefix), "" for none.
func resultOf(ctx context.Context, q dbQuerier, prefix, local string) (string, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", prefix+local).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SettleDeskSends re-points the desk tasks and comments being sent whose send an older
// process finished, and returns to the desk (as maybe in Asana) the ones whose send left
// no trace. It reads in a read-only transaction first and takes the write lock only when
// there is something to change (as PruneResults: a busy store leaves it for next time).
// It returns how many it changed.
func (s *Store) SettleDeskSends(ctx context.Context, now time.Time) (int, error) {
	n, err := s.settleDeskSends(ctx, now)
	if isBusy(err) {
		n, err = s.settleDeskSends(ctx, now)
	}
	if isBusy(err) {
		return 0, nil
	}
	return n, err
}

func (s *Store) settleDeskSends(ctx context.Context, now time.Time) (int, error) {
	var plan deskSettlePlan
	if err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		plan, err = planDeskSettle(ctx, tx)
		return err
	}); err != nil || plan.empty() {
		return 0, err
	}
	n := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = deskSettle(ctx, tx, now)
		return err
	})
	return n, err
}

// deskSettleTx is SettleDeskSends in a write transaction (a reset, before the outbox and
// the mappings go).
func deskSettleTx(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := deskSettle(ctx, tx, now)
	return err
}

func deskSettle(ctx context.Context, tx *sql.Tx, now time.Time) (int, error) {
	plan, err := planDeskSettle(ctx, tx)
	if err != nil {
		return 0, err
	}
	n := 0
	for local, real := range plan.tasksSent {
		if err := deskTaskSent(ctx, tx, local, real); err != nil {
			return n, err
		}
		n++
	}
	for _, local := range plan.tasksLost {
		if err := deskReturnLost(ctx, tx, local, now); err != nil {
			return n, err
		}
		n++
	}
	for local, real := range plan.commentsSent {
		if err := deskCommentSent(ctx, tx, local, real); err != nil {
			return n, err
		}
		n++
	}
	for _, local := range plan.commentsLost {
		// no trace of its send: it may have been added (an older process sent it)
		if err := deskReturnComment(ctx, tx, local, desk.ActionReturnLost, deskTime(now), now); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// deskReturnLost returns the desk tasks being sent as local, whose send left no trace:
// whether Asana made it is not known, so they are marked maybe in Asana since they were
// sent.
func deskReturnLost(ctx context.Context, tx *sql.Tx, local string, now time.Time) error {
	rows, err := deskTasksSentAs(ctx, tx, local)
	if err != nil {
		return err
	}
	w := systemWrite(ctx, tx, now)
	for _, t := range rows {
		since := t.SentAt
		if since == "" {
			since = w.at
		}
		if err := w.returnTask(t, nil, since, desk.ActionReturnLost); err != nil {
			return err
		}
	}
	return nil
}

// --- maybe in Asana ---

// DeskMaybeSends returns the desk tasks that may be in Asana (maybe_in_asana_since), with
// where to look for each. A subtask sent with its parent is ready once its parent is
// settled: under the parent's Asana task, or not at all (Clear) when the parent is back
// on the desk for sure; until then it is left out.
func (s *Store) DeskMaybeSends(ctx context.Context) ([]readmodel.DeskMaybe, error) {
	var out []readmodel.DeskMaybe
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumns+
			" FROM desk_tasks WHERE "+deskMaybeInAsana("desk_tasks")+" ORDER BY rowid")
		if err != nil {
			return err
		}
		taken, err := deskLocalRefs(ctx, tx, "SELECT DISTINCT "+sentDst("t")+" FROM desk_tasks t WHERE "+
			sentToAsanaIn("t", sendDone)+" AND "+sentDst("t")+" <> ''")
		if err != nil {
			return err
		}
		for _, t := range rows {
			m, ready, err := deskMaybeOf(ctx, tx, t)
			if err != nil {
				return err
			}
			if ready {
				m.Query.Taken = taken
				out = append(out, m)
			}
		}
		return nil
	})
	return out, err
}

func deskMaybeOf(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow) (readmodel.DeskMaybe, bool, error) {
	m := readmodel.DeskMaybe{GID: t.GID, Name: t.Name}
	since, err := time.Parse(time.RFC3339Nano, t.MaybeInAsanaSince)
	if err != nil {
		return m, true, nil // no idea since when: nothing to look for
	}
	var target readmodel.DeskSendTarget
	if err := termsafe.Unmarshal([]byte(t.SendTarget), &target); err != nil {
		m.Clear = true
		return m, true, nil
	}
	var sv readmodel.DeskSentValues
	if termsafe.Unmarshal([]byte(t.SentValues), &sv) == nil && sv.Name != "" {
		m.Query.Name = sv.Name
	} else {
		m.Query.Name = t.Name
	}
	m.Query.Since = since
	switch {
	case target.ParentDesk != "":
		p, err := deskTaskRow(ctx, q, target.ParentDesk)
		switch {
		case errors.Is(err, ErrNotFound):
			m.Clear = true
		case err != nil:
			return m, false, err
		case p.SentTo != "" && !gid.IsLocal(p.SentTo):
			m.Query.Parent = p.SentTo
		case p.SentTo == "" && p.MaybeInAsanaSince == "":
			m.Clear = true // its parent is not in Asana: it cannot be under it
		default:
			return m, false, nil // its parent is not settled yet
		}
	case target.Parent != "":
		parent, err := resolveLocal(ctx, q, target.Parent)
		if err != nil {
			return m, false, err
		}
		if gid.IsLocal(parent) {
			var n int
			if err := q.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE task_gid = ? AND kind IN (?, ?)",
				parent, OpCreateTask, OpDuplicateTask).Scan(&n); err != nil {
				return m, false, err
			}
			if n > 0 {
				return m, false, nil // its Asana parent is not created yet
			}
			// No create queued, no Asana gid recorded: the parent was never made in Asana,
			// so it cannot be under it (not left waiting for ever).
			m.Clear = true
			return m, true, nil
		}
		m.Query.Parent = parent
	case target.Project != "":
		m.Query.Project = target.Project
	case target.MyTasks:
		m.Query.Assignee, m.Query.Workspace = target.Assignee, target.Workspace
	default:
		m.Clear = true
	}
	return m, true, nil
}

// resolveLocal is the Asana gid recorded for local task g, or g itself.
func resolveLocal(ctx context.Context, q dbQuerier, g string) (string, error) {
	if gid.IsGitHubNew(g) { // a desk task being sent to GitHub: the item it became
		return realGitHubIDOf(ctx, q, g)
	}
	if !gid.IsLocal(g) {
		return g, nil
	}
	real, err := resultOf(ctx, q, resultPrefixTask, g)
	if err != nil || real == "" {
		return g, err
	}
	return real, nil
}

// DeskSettleMaybe records what was found in Asana for desk task g that may be there:
// found.GID is the Asana task it was found as (it becomes a mark of it; what was changed
// on the desk after it came back, its description and comments, moves to its memo task),
// "" when it is not in Asana (it is simply local again). With found.Several, it was the
// earliest of several, which the activity says.
func (s *Store) DeskSettleMaybe(ctx context.Context, g string, found readmodel.SentTask, by string, now time.Time) error {
	real := found.GID
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		t, err := deskTaskRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if t.MaybeInAsanaSince == "" || t.SentTo != "" {
			return nil // settled meanwhile
		}
		if real == "" {
			if err := settleMaybeTx(w.ctx, w.tx, deskRef(g), gid.PlaceAsana, "", w.at); err != nil {
				return err
			}
			return w.log(desk.ActionMaybeCleared, g, t.ProjectGID, t.Name)
		}
		// Another desk task was sent as it, or settled as it meanwhile (two of one name
		// checked at once): it is not this one's too (Issue #118).
		var taken int
		dst := sentDst("d")
		if err := w.tx.QueryRowContext(w.ctx, `SELECT count(*) FROM desk_tasks d WHERE d.gid <> ?1 AND `+
			sentToAsanaIn("d", sendSending, sendDone)+` AND `+dst+` <> ''
			AND (`+dst+` = ?2 OR EXISTS (SELECT 1 FROM sync_state s WHERE s.key = ?3 || `+dst+` AND s.value = ?2))`,
			g, real, resultPrefixTask).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return readmodel.ErrDeskSentTaken
		}
		action := desk.ActionSent
		if found.Several {
			action = desk.ActionSentEarliest
		}
		var sv readmodel.DeskSentValues
		_ = termsafe.Unmarshal([]byte(t.SentValues), &sv)
		fields, err := keptFieldsNow(w.ctx, w.tx, t, sv) // (the values not sent, and changed since)
		if err != nil {
			return err
		}
		kept := keptOf(t)
		if kept != "" && fields != "" {
			kept += "\n\n"
		}
		return w.markSentKeeping(t, real, kept+fields, action)
	})
}

// keptOf is what desk task t, found in Asana, has that the Asana task does not: the
// values it was sent with (sent_values) against the desk's now. A value written back
// when the send came back (changed in the cache meanwhile) differs as much as one edited
// on the desk since; with no sent values to compare, everything is kept.
func keptOf(t readmodel.DeskTaskRow) string {
	var sv readmodel.DeskSentValues
	if err := termsafe.Unmarshal([]byte(t.SentValues), &sv); err != nil {
		sv = readmodel.DeskSentValues{}
	}
	return desk.KeptNotes(i18n.Default(), desk.Kept{
		SentName: sv.Name, Name: t.Name,
		SentNotesMD: sv.NotesMD, NotesMD: t.NotesMD,
		SentDueOn: sv.DueOn, DueOn: t.DueOn,
		SentStartOn: sv.StartOn, StartOn: t.StartOn,
		SentCompleted: sv.Completed, Completed: t.Completed,
		SentSubtype: sv.ResourceSubtype, Subtype: t.ResourceSubtype,
	})
}
