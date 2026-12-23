package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What a change to the desk replaced, kept with its activity row, and putting it back
// (Issue #329, openspec/changes/archive/2026-12-23-tui-leftovers/design-329.md). Only a field that is still
// what the change made it is put back: one changed since is somebody's later work.

// beforeField is one field of desk_activity.before. AfterHash is of what the change made it
// (valueHash), to tell whether it changed since. TooBig: neither is kept.
type beforeField struct {
	Field     string `json:"field"`
	Before    string `json:"before,omitempty"`
	AfterHash string `json:"after_hash,omitempty"`
	TooBig    bool   `json:"too_big,omitempty"`
}

// fieldValue is a field and its value, as text.
type fieldValue struct{ field, value string }

// taskFields are the fields of t a change of which can be put back.
func taskFields(t readmodel.DeskTaskRow) []fieldValue {
	return []fieldValue{
		{readmodel.DeskFieldName, t.Name},
		{readmodel.DeskFieldCompleted, strconv.FormatBool(t.Completed)},
		{readmodel.DeskFieldDueOn, t.DueOn},
		{readmodel.DeskFieldStartOn, t.StartOn},
		{readmodel.DeskFieldAssignee, t.Assignee},
		{readmodel.DeskFieldNotes, t.NotesMD},
	}
}

func commentFields(c readmodel.DeskCommentRow) []fieldValue {
	return []fieldValue{{readmodel.DeskFieldText, c.TextMD}}
}

// changedFields are the fields that differ between was and is (the same fields, both as
// read from the store), as a row keeps them.
func changedFields(was, is []fieldValue) []beforeField {
	var out []beforeField
	for i, f := range was {
		if f.value != is[i].value {
			out = append(out, beforeField{Field: f.field, Before: f.value, AfterHash: valueHash(is[i].value)})
		}
	}
	return out
}

func valueHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// encodeBefore is fs as desk_activity.before has it ("" for none): at most desk.MaxBefore
// bytes, the longest values left out until it is.
func encodeBefore(fs []beforeField) (string, error) {
	if len(fs) == 0 {
		return "", nil
	}
	fs = slices.Clone(fs)
	for {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false) // (Markdown is full of < > &)
		if err := e.Encode(fs); err != nil {
			return "", err
		}
		s := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
		longest := -1
		for i, f := range fs {
			if !f.TooBig && (longest < 0 || len(f.Before) > len(fs[longest].Before)) {
				longest = i
			}
		}
		if len(s) <= desk.MaxBefore || longest < 0 {
			return string(s), nil
		}
		fs[longest] = beforeField{Field: fs[longest].Field, TooBig: true}
	}
}

// trimBefore empties before of the oldest rows that have it while all of them are over
// desk.MaxBeforeTotal bytes. The rows stay.
func (w *deskWrite) trimBefore() error {
	_, err := w.exec(`UPDATE desk_activity SET before = '' WHERE octet_length(before) > 0 AND id <= (
		SELECT max(id) FROM (SELECT id, sum(octet_length(before)) OVER (ORDER BY id DESC) AS total
			FROM desk_activity WHERE octet_length(before) > 0) WHERE total > ?)`, desk.MaxBeforeTotal)
	return err
}

// DeskActivityBefore reads what activity row id changed, and what each field is now, as
// one state of the store. A row that keeps nothing (or is gone) has no Fields. For the
// TUI alone (app.Desk.Changed).
func (s *Store) DeskActivityBefore(ctx context.Context, id int64) (readmodel.DeskChanged, error) {
	var out readmodel.DeskChanged
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		row, err := readBefore(ctx, tx, id)
		out = row.changed
		return err
	})
	return out, err
}

// beforeRow is an activity row read to put its change back.
type beforeRow struct {
	target, comment string // the task, or the comment when the change is of one
	changed         readmodel.DeskChanged
}

func readBefore(ctx context.Context, q dbQuerier, id int64) (beforeRow, error) {
	var out beforeRow
	var action, kept string
	err := q.QueryRowContext(ctx, "SELECT action, target_gid, comment_gid, before FROM desk_activity WHERE id = ?", id).
		Scan(&action, &out.target, &out.comment, &kept)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	var fs []beforeField
	if kept == "" || termsafe.Unmarshal([]byte(kept), &fs) != nil { // (unreadable: as if not kept)
		return out, nil
	}
	var now []fieldValue
	if desk.Action(action) == desk.ActionEditComment {
		now, out.changed.Refused, err = commentNow(ctx, q, out.comment)
	} else {
		out.comment = ""
		now, out.changed.Refused, err = taskNow(ctx, q, out.target)
	}
	if err != nil {
		return out, err
	}
	for _, f := range fs {
		c := readmodel.DeskChangedField{Field: f.Field, Before: f.Before, TooBig: f.TooBig}
		i := slices.IndexFunc(now, func(v fieldValue) bool { return v.field == f.Field })
		if i < 0 && out.changed.Refused == nil {
			continue // (a field this version does not know)
		}
		if i >= 0 {
			c.Now = now[i].value
			c.Later = !f.TooBig && valueHash(c.Now) != f.AfterHash
		}
		out.changed.Fields = append(out.changed.Fields, c)
	}
	return out, nil
}

// taskNow is what the fields of task g are now, and why it cannot be written (refused),
// as writableTask says it.
func taskNow(ctx context.Context, q dbQuerier, g string) (now []fieldValue, refused, err error) {
	t, err := deskTaskRow(ctx, q, g)
	if errors.Is(err, ErrNotFound) {
		return nil, err, nil
	} else if err != nil {
		return nil, nil, err
	}
	return taskFields(t), sentError("task", g, t.SentTo, ""), nil
}

// commentNow is taskNow of comment g. (What else refuses it, writableComment says when it
// is put back.)
func commentNow(ctx context.Context, q dbQuerier, g string) (now []fieldValue, refused, err error) {
	c, err := deskCommentRow(ctx, q, g)
	if errors.Is(err, ErrNotFound) {
		return nil, err, nil
	} else if err != nil {
		return nil, nil, err
	}
	if refused = sentError("comment", g, c.SentTo, ""); refused == nil && !desk.IsAnchor(c.TaskGID) {
		if _, refused, err = taskNow(ctx, q, c.TaskGID); err != nil {
			return nil, nil, err
		}
	}
	return commentFields(c), refused, nil
}

// DeskUndoChange puts back those of fields that activity row id changed and that are still
// what it made them, compared in the write's transaction; the others stay as they are, and
// are told (readmodel.DeskUndone.Later). It is a change as any other: checked as one,
// logged with what it replaced (so that it can be put back too), and by its writer. With
// nothing to put back, nothing is written. Only the user in the TUI may
// (desk.CanUndoChange); readmodel.ErrNoBefore when nothing is kept.
func (s *Store) DeskUndoChange(ctx context.Context, id int64, fields []string, by string, now time.Time) (readmodel.DeskUndone, error) {
	var out readmodel.DeskUndone
	if !desk.CanUndoChange(by) {
		return out, desk.ErrUndoOnlyTUI
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		out = readmodel.DeskUndone{}
		row, err := readBefore(w.ctx, w.tx, id)
		if err != nil {
			return err
		}
		if row.changed.Refused != nil {
			return row.changed.Refused
		}
		if len(row.changed.Fields) == 0 {
			return readmodel.ErrNoBefore
		}
		var c desk.TaskChanges
		text := ""
		for _, f := range row.changed.Fields {
			switch {
			case f.Later:
				out.Later = append(out.Later, f.Field)
				continue
			case f.TooBig || !slices.Contains(fields, f.Field):
				continue
			}
			v := f.Before
			switch f.Field {
			case readmodel.DeskFieldName:
				c.Name = &v
			case readmodel.DeskFieldCompleted:
				done := v == "true"
				c.Completed = &done
			case readmodel.DeskFieldDueOn:
				c.DueOn = &v
			case readmodel.DeskFieldStartOn:
				c.StartOn = &v
			case readmodel.DeskFieldAssignee:
				c.Assignee = &v
			case readmodel.DeskFieldNotes:
				c.NotesMD = &v
			case readmodel.DeskFieldText:
				text = v
			}
			out.Restored = append(out.Restored, f.Field)
		}
		if len(out.Restored) == 0 {
			return nil
		}
		if row.comment == "" {
			var overwritten *readmodel.DeskTaskRow // (none: ReadChangedAt is not set)
			return w.updateTask(row.target, c, nil, &overwritten)
		}
		cm, at, err := w.writableComment(row.comment, true)
		if err != nil {
			return err
		}
		return w.editComment(cm, at, text)
	})
	if err != nil {
		return readmodel.DeskUndone{}, err
	}
	return out, nil
}
