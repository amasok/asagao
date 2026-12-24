package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending a thread comment to its Asana task as an Asana comment (Issue #151 段 4, design 7
// 章). It is queued as the add_comment of a local story, in one write with its 'sent' row
// (sent_values: what is sent and as whom), and stays in the thread once sent (done, a
// record of what was sent): deskCommentSent. When the add_comment is discarded it comes
// back returned, or maybe (it was sent): the sync looks for it (DeskMaybeComments).

// ErrNotThreadComment refuses to send alone a comment that is not of a thread (a local-only
// task's goes with its task).
var ErrNotThreadComment = errors.New("only a comment of an Asana task's local thread is sent alone; a local-only task's comments go to Asana with the task (send_to_asana)")

// threadSent is what a thread comment's 'sent' row keeps of its send (sent_values).
type threadSent struct {
	Text string `json:"text"`
	HTML string `json:"html"`
	Me   string `json:"me"`
	By   string `json:"by"`
}

// DeskSendComment queues thread comment in.GID to be sent to its Asana task (in the cache)
// as an Asana comment. One sent or being sent already is not sent twice: its send is
// returned (Already). One that may be in Asana is refused (ErrDeskMaybeInAsana) until the
// sync settles it. An agent's send by itself (in.Auto) is counted in the same transaction:
// past desk.MaxAgentSendsPerHour (desk.MaxAgentSendsPerTaskHour to one task) in the last
// hour it is refused with *readmodel.AgentSendLimitError.
func (s *Store) DeskSendComment(ctx context.Context, in readmodel.DeskCommentSend, by string, now time.Time) (readmodel.DeskCommentSent, error) {
	var out readmodel.DeskCommentSent
	if err := checkDeskGID("comment", in.GID); err != nil {
		return out, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		c, err := deskCommentRow(w.ctx, w.tx, in.GID)
		if err != nil {
			return err
		}
		if !desk.IsAnchor(c.TaskGID) {
			return fmt.Errorf("comment %s: %w", in.GID, ErrNotThreadComment)
		}
		out = readmodel.DeskCommentSent{GID: c.GID, TaskGID: c.TaskGID}
		switch st := c.SendState(); st {
		case readmodel.CommentSending, readmodel.CommentSent:
			out.StoryGID, out.State, out.Already = c.SentTo, st, true
			return nil
		case readmodel.CommentMaybe:
			return fmt.Errorf("comment %s: %w", in.GID, ErrDeskMaybeInAsana)
		}
		name, err := w.anchorTask(c.TaskGID) // in the cache, not being deleted
		if err != nil {
			return err
		}
		if in.Check != nil {
			if err := in.Check(c, name); err != nil {
				return err
			}
		}
		action := desk.ActionSendComment
		if in.Auto {
			if err := w.checkAgentSends(c.TaskGID, now); err != nil {
				return err
			}
			action = desk.ActionSendCommentAuto
		}
		story := newLocalGID()
		if err := addCommentLocal(w.ctx, w.tx, story, c.TaskGID, in.Text, in.HTML, in.Author, now); err != nil {
			return err
		}
		vals, err := json.Marshal(threadSent{Text: in.Text, HTML: in.HTML, Me: in.Me, By: by})
		if err != nil {
			return err
		}
		claimed, err := claimSendTx(w.ctx, w.tx, deskRef(c.GID), gid.PlaceAsana, story, "", string(vals), w.at)
		if err != nil {
			return err
		}
		if !claimed {
			return fmt.Errorf("comment %s is being sent already: %w", c.GID, ErrDeskSent)
		}
		out.StoryGID, out.State = story, readmodel.CommentSending
		return w.logRow(activityRow{action: action, target: c.TaskGID, name: name, comment: c.GID})
	})
	if err != nil {
		return readmodel.DeskCommentSent{}, err
	}
	return out, nil
}

// DeskThreadComment reads thread comment g, with the name of its Asana task (as the desk
// last saw it). ErrNotThreadComment for a local-only task's comment.
func (s *Store) DeskThreadComment(ctx context.Context, g string) (readmodel.DeskCommentRow, string, error) {
	var c readmodel.DeskCommentRow
	var name string
	if err := checkDeskGID("comment", g); err != nil {
		return c, "", err
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		if c, err = deskCommentRow(ctx, tx, g); err != nil {
			return err
		}
		if !desk.IsAnchor(c.TaskGID) {
			return fmt.Errorf("comment %s: %w", g, ErrNotThreadComment)
		}
		name, err = anchorName(ctx, tx, c.TaskGID)
		return err
	})
	return c, name, err
}

// checkAgentSends refuses one more send by an agent by itself to Asana task task at now
// past the limits of the last hour, counted from the activity rows (those of the last hour
// are kept: deskWrite.log), sends that came back included.
func (w *deskWrite) checkAgentSends(task string, now time.Time) error {
	from := now.Add(-time.Hour)
	rows, err := w.tx.QueryContext(w.ctx, `SELECT at, target_gid FROM desk_activity WHERE action = ? AND at >= ?`,
		string(desk.ActionSendCommentAuto), deskTime(from.Add(-time.Second)))
	if err != nil {
		return err
	}
	defer rows.Close()
	var all, mine []time.Time
	for rows.Next() {
		var at, target string
		if err := rows.Scan(&at, &target); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339Nano, at)
		if err != nil || !t.After(from) {
			continue
		}
		all = append(all, t)
		if target == task {
			mine = append(mine, t)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	next := func(ts []time.Time) time.Time { // when the oldest counted leaves the hour
		first := ts[0]
		for _, t := range ts[1:] {
			if t.Before(first) {
				first = t
			}
		}
		return first.Add(time.Hour)
	}
	if len(all) >= desk.MaxAgentSendsPerHour {
		return &readmodel.AgentSendLimitError{Next: next(all)}
	}
	if len(mine) >= desk.MaxAgentSendsPerTaskHour {
		return &readmodel.AgentSendLimitError{PerTask: true, Next: next(mine)}
	}
	return nil
}

// DeskMaybeComments returns the thread comments that may be in Asana (they came back after
// they were sent), with what was sent, and the Asana stories other comments were found to be.
func (s *Store) DeskMaybeComments(ctx context.Context) ([]readmodel.DeskMaybeComment, error) {
	var out []readmodel.DeskMaybeComment
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT c.gid, c.task_gid, `+sentColumn("c", "sl.sent_values", "''")+`, `+
			sentColumn("c", "sl.since", "''")+`, `+sentColumn("c", "sl.returned_at", "''")+`
			FROM desk_comments c WHERE `+maybeInAsanaOf("c")+` ORDER BY c.created_at, c.rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m readmodel.DeskMaybeComment
			var vals string
			if err := rows.Scan(&m.GID, &m.TaskGID, &vals, &m.Since, &m.ReturnedAt); err != nil {
				return err
			}
			if !desk.IsAnchor(m.TaskGID) {
				continue // a local-only task's comment: not looked for (deskReturnComment)
			}
			var v threadSent
			if json.Unmarshal([]byte(vals), &v) != nil {
				continue // nothing to look for with: stays maybe (it may be deleted)
			}
			m.Text, m.HTML, m.Me = v.Text, v.HTML, v.Me
			out = append(out, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		used, err := sentStoriesTx(ctx, tx)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Taken = used
		}
		return nil
	})
	return out, err
}

// DeskSettleMaybeComment records what was found in Asana of thread comment g, maybe there:
// story (it is sent, as that story: done), or ("") not there (returned: it may be sent
// again). Nothing changes when g is no longer maybe.
func (s *Store) DeskSettleMaybeComment(ctx context.Context, g, story string, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		c, err := deskCommentRow(w.ctx, w.tx, g)
		if errors.Is(err, ErrNotFound) {
			return nil // deleted meanwhile
		}
		if err != nil {
			return err
		}
		if c.SendState() != readmodel.CommentMaybe || !desk.IsAnchor(c.TaskGID) {
			return nil
		}
		if story != "" {
			taken, err := storyTakenTx(w.ctx, w.tx, story)
			if err != nil {
				return err
			}
			if taken {
				return nil // another comment was found to be it meanwhile: looked for again next sync
			}
		}
		if err := settleMaybeTx(w.ctx, w.tx, deskRef(g), gid.PlaceAsana, story, w.at); err != nil {
			return err
		}
		action := desk.ActionSent
		if story == "" {
			action = desk.ActionMaybeCleared
		}
		name, err := anchorName(w.ctx, w.tx, c.TaskGID)
		if err != nil {
			return err
		}
		return w.log(action, c.TaskGID, "", name)
	})
}
