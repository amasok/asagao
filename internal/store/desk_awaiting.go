package store

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The tasks awaiting the user's reply (Issue #282, design 2 章・5.3): the incomplete
// local-only tasks shown, and the threads of the incomplete Asana tasks in the cache, whose
// last counted comment (desk.CountsForReply, written in the SQL below) counts as an
// agent's (desk.AwaitsReply; who it counts as: replyByExpr) and was not said to need no
// reply (desk_comments.reply_waived_at, Issue #326). Nothing else is kept: it is read from
// the comments each time.

// awaitingByMax is how much of who an awaiting comment counts as is kept (characters).
const awaitingByMax = 64

// replyByExpr is who desk comment c counts as (design 2 章 数える書き手): who sent it, while its send
// to Asana is sending, done or maybe; who wrote it otherwise.
var replyByExpr = "COALESCE(NULLIF(" + sentColumn("c",
	"CASE WHEN sl.state IN ('sending', 'done', 'maybe') AND json_valid(sl.sent_values) THEN json_extract(sl.sent_values, '$.by') END",
	"''") + ", ''), c.created_by)"

// awaitingQuery reads, for every candidate (an incomplete local-only task shown, or an
// incomplete Asana task in the cache with a thread, not being deleted), its last counted
// comment: by created_at, then rowid, through the index desk_comments_task. only reads
// the candidate of one gid (an argument before each part of cand).
func awaitingQuery(only bool) string {
	var deskOnly, anchorOnly string
	if only {
		deskOnly, anchorOnly = " AND t.gid = ?", " AND a.gid = ?"
	}
	return `WITH cand(gid, born) AS (
  SELECT t.gid, t.created_at FROM desk_tasks t WHERE t.completed = 0 AND ` + deskTaskShown + deskOnly + `
  UNION ALL
  SELECT a.gid, '' FROM desk_anchors a JOIN tasks k ON k.gid = a.gid
   WHERE a.kind = ? AND k.completed = 0 AND k.gid NOT IN ` + deletedTasks + anchorOnly + `),
last AS (
  SELECT cand.gid AS gid,
         (SELECT c.rowid FROM desk_comments c
           WHERE c.task_gid = cand.gid AND c.source_by = '' AND c.created_by <> ? AND c.created_at <> cand.born
           ORDER BY c.created_at DESC, c.rowid DESC LIMIT 1) AS rid
  FROM cand)
SELECT c.task_gid, c.created_at, ` + replyByExpr + `, substr(c.text_md, 1, ?), c.gid, c.changed_at, c.reply_waived_at,
  (SELECT count(*) FROM desk_comments n WHERE n.task_gid = c.task_gid)
FROM last JOIN desk_comments c ON c.rowid = last.rid`
}

// DeskAwaitingReplies returns the tasks awaiting the user's reply: local-only tasks and
// Asana tasks' threads, the newest question first.
func (s *Store) DeskAwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error) {
	var out []readmodel.AwaitingReply
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskAwaitingReplies(ctx, tx, "")
		return err
	})
	return out, err
}

// DeskAwaitingReplyOf reads whether task g (desk:… or an Asana task's gid) awaits the
// user's reply (ok), as DeskAwaitingReplies would.
func (s *Store) DeskAwaitingReplyOf(ctx context.Context, g string) (readmodel.AwaitingReply, bool, error) {
	var out []readmodel.AwaitingReply
	if g == "" {
		return readmodel.AwaitingReply{}, false, nil
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskAwaitingReplies(ctx, tx, g)
		return err
	})
	if err != nil || len(out) == 0 {
		return readmodel.AwaitingReply{}, false, err
	}
	return out[0], true, nil
}

// DeskWaiveReply writes that the agent's comment shown needs no reply (waive), or that it
// does after all, for by (desk.CanWaiveReply), at now. In the same transaction it reads the
// task's last counted comment again: when that is not shown's any more, or its text was
// edited since, or it is not an agent's, or the task has more or fewer comments than shown
// had (one written with a clock behind is not the last), nothing is written and changed is
// true. No activity row is kept (nothing was said), but the desk's revision is raised: a running TUI reads it.
func (s *Store) DeskWaiveReply(ctx context.Context, shown readmodel.AwaitingReply, waive bool, by string, now time.Time) (out readmodel.AwaitingReply, changed bool, err error) {
	out = shown
	if !desk.CanWaiveReply(by) {
		return out, false, desk.ErrOnlyTUI
	}
	if err := checkDeskGID("comment", shown.Comment); err != nil {
		return out, false, err
	}
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		last, err := deskLastAgentComments(w.ctx, w.tx, shown.TaskGID)
		if err != nil {
			return err
		}
		if len(last) == 0 || last[0].Comment != shown.Comment || last[0].ChangedAt != shown.ChangedAt || last[0].Text != shown.Text ||
			last[0].Comments != shown.Comments {
			changed = true
			return nil
		}
		if out = last[0]; (out.WaivedAt != "") == waive {
			return nil
		}
		out.WaivedAt = ""
		if waive {
			out.WaivedAt = w.at
		}
		if _, err := w.exec("UPDATE desk_comments SET reply_waived_at = ? WHERE gid = ?", out.WaivedAt, out.Comment); err != nil {
			return err
		}
		return w.bumpRev()
	})
	return out, changed, err
}

// deskAwaitingReplies reads the tasks awaiting the user's reply (only that of gid only,
// when not ""), the newest question first: not those the user said need none.
func deskAwaitingReplies(ctx context.Context, q dbQuerier, only string) ([]readmodel.AwaitingReply, error) {
	last, err := deskLastAgentComments(ctx, q, only)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(last, func(a readmodel.AwaitingReply) bool { return a.WaivedAt != "" }), nil
}

// deskLastAgentComments reads the tasks whose last counted comment is an agent's (only that
// of gid only, when not ""), the newest first, with those that need no reply (WaivedAt).
func deskLastAgentComments(ctx context.Context, q dbQuerier, only string) ([]readmodel.AwaitingReply, error) {
	args := []any{}
	if only != "" {
		args = append(args, only)
	}
	args = append(args, anchorKindTask)
	if only != "" {
		args = append(args, only)
	}
	args = append(args, desk.BySystem, anchorLastTextMax)
	rows, err := deskRows(ctx, q, func(scan func(...any) error) (readmodel.AwaitingReply, error) {
		var a readmodel.AwaitingReply
		err := scan(&a.TaskGID, &a.At, &a.By, &a.Text, &a.Comment, &a.ChangedAt, &a.WaivedAt, &a.Comments)
		return a, err
	}, awaitingQuery(only != ""), args...)
	if err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, a := range rows {
		if !desk.AwaitsReply(a.By) {
			continue
		}
		a.By = cutRunes(desk.OneLine(a.By), awaitingByMax)
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].TaskGID < out[j].TaskGID
	})
	return out, nil
}

// cutRunes is s cut to at most n characters.
func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
