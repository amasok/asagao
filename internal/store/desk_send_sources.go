package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/amasok/asagao/internal/readmodel"
)

// The local-only tasks an approval's creates send (Issue #296, openspec/changes/
// archive/2026-12-18-desk-assignee design-tui.md 7.6): the screens show their own assignee and the
// prerequisites they leave on the desk. (item_links is read through links_send.go's
// conditions and columns, ADR 0012.)

// DeskSendSources returns, for each of placeholders ("local:…", an approval's creates)
// that a local-only task is being sent as, that task: its assignee and how many
// prerequisites it has on the desk (whether sent, being sent or not: the approval knows
// which of them it sends with it). A placeholder no local task is being sent as is not in
// it.
func (s *Store) DeskSendSources(ctx context.Context, placeholders []string) (map[string]readmodel.DeskSendSource, error) {
	out := map[string]readmodel.DeskSendSource{}
	if len(placeholders) == 0 {
		return out, nil
	}
	js, err := json.Marshal(placeholders)
	if err != nil {
		return nil, err
	}
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+sentDst("t")+`, t.gid, t.assignee, t.assignee_by,
			(SELECT count(*) FROM desk_task_deps dd JOIN desk_tasks db ON db.gid = dd.dependency_gid
				WHERE dd.task_gid = t.gid)
			FROM desk_tasks t
			WHERE `+sendIn("t", sendSending)+` AND `+sentDst("t")+` IN (SELECT value FROM json_each(?))`, string(js))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p string
			var v readmodel.DeskSendSource
			if err := rows.Scan(&p, &v.GID, &v.Assignee, &v.AssigneeBy, &v.Deps); err != nil {
				return err
			}
			out[p] = v
		}
		return rows.Err()
	})
	return out, err
}
