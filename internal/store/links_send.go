package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// The sends of one place's things to another (item_links' 'sent' rows, Issue #106 段 2,
// design 1 章 移行 31; place design 1 章). For now only the desk's tasks, comments and
// projects sent to Asana. A row's state:
//
//   - sending: being sent; dst_id is the placeholder ("local:..."; "" for a desk project
//     being created), since is when it began (a desk project: its claim) and checks how
//     often it was looked for.
//   - done: sent; dst_id is the real id. A desk project's since is the right to make its
//     sections (DeskClaimProjectSections).
//   - maybe: it came back, but may be there (since: from when). Not sent again until it is
//     settled (DeskSettleMaybe).
//   - returned: it came back for sure; target, sent_values, sent_at and returned_at stay.
//
// The rows are written here only; desk*.go reads them through the columns and conditions
// below, which keep the names the desk's own columns had (sent_to, maybe_in_asana_since,
// …), so that its rows (readmodel.Desk*Row) and their JSON (export, backups) stay as they
// were.

// The states of a 'sent' row.
const (
	sendSending  = "sending"
	sendDone     = "done"
	sendMaybe    = "maybe"
	sendReturned = "returned"
)

// linkRef is a thing in a place: one end of a link.
type linkRef struct {
	place gid.Place
	id    string
}

// deskRef is desk gid g as one end of a link.
func deskRef(g string) linkRef { return linkRef{place: gid.PlaceDesk, id: g} }

// sentOf is the condition (on item_links as sl) of the 'sent' row of the desk row alias
// (a desk table's name, or its alias in the query).
func sentOf(alias string) string {
	return "sl.kind = 'sent' AND sl.src_place = 'desk' AND sl.src_id = " + alias + ".gid"
}

// sentColumn is a column of the desk row alias read from its 'sent' row: expr (on sl), or
// zero when it has none.
func sentColumn(alias, expr, zero string) string {
	return "COALESCE((SELECT " + expr + " FROM item_links sl WHERE " + sentOf(alias) + "), " + zero + ")"
}

// What the desk's columns were, from the 'sent' row: sent_to is the id it was sent as
// while it is sending or done; maybe_in_asana_since is since while it is maybe.
const (
	sentToExpr = "CASE WHEN sl.state IN ('sending', 'done') THEN sl.dst_id ELSE '' END"
	maybeExpr  = "CASE WHEN sl.state = 'maybe' THEN sl.since ELSE '' END"
)

// deskTaskSendColumns are sent_to, sent_at, send_target, sent_values,
// maybe_in_asana_since, returned_at and the place it may be in of the desk task alias.
func deskTaskSendColumns(alias string) string {
	return strings.Join([]string{
		sentColumn(alias, sentToExpr, "''"),
		sentColumn(alias, "sl.sent_at", "''"),
		sentColumn(alias, "sl.target", "''"),
		sentColumn(alias, "sl.sent_values", "''"),
		sentColumn(alias, maybeExpr, "''"),
		sentColumn(alias, "sl.returned_at", "''"),
		sentColumn(alias, "CASE WHEN sl.state = 'maybe' THEN sl.dst_place ELSE '' END", "''"),
	}, ", ")
}

// deskCommentSendColumns are sent_to, maybe_in_asana_since, sent_at, who sent it (a thread
// comment's sent_values) and returned_at of the desk comment alias.
func deskCommentSendColumns(alias string) string {
	return strings.Join([]string{
		sentColumn(alias, sentToExpr, "''"),
		sentColumn(alias, maybeExpr, "''"),
		sentColumn(alias, "sl.sent_at", "''"),
		sentColumn(alias, "CASE WHEN json_valid(sl.sent_values) THEN json_extract(sl.sent_values, '$.by') END", "''"),
		sentColumn(alias, "CASE WHEN sl.state = 'returned' THEN sl.returned_at ELSE '' END", "''"),
	}, ", ")
}

// deskProjectSendColumns are sent_to, sending_since and send_checks of the desk project
// alias.
func deskProjectSendColumns(alias string) string {
	return strings.Join([]string{
		sentColumn(alias, sentToExpr, "''"),
		sentColumn(alias, "CASE WHEN sl.state IN ('sending', 'done') THEN sl.since ELSE '' END", "''"),
		sentColumn(alias, "CASE WHEN sl.state = 'sending' THEN sl.checks ELSE 0 END", "0"),
	}, ", ")
}

// sendIn is the condition that the desk row alias has a 'sent' row in one of states.
func sendIn(alias string, states ...string) string {
	return "EXISTS (SELECT 1 FROM item_links sl WHERE " + sentOf(alias) + " AND sl.state IN ('" + strings.Join(states, "', '") + "'))"
}

// deskNotSent is the condition that the desk row alias is neither sent nor being sent
// (what sent_to = ” was): with no 'sent' row, or one maybe or returned.
func deskNotSent(alias string) string { return "NOT " + sendIn(alias, sendSending, sendDone) }

// deskSentOrSending is what sent_to <> ” was.
func deskSentOrSending(alias string) string { return sendIn(alias, sendSending, sendDone) }

// deskNotDone is the condition that the desk row alias is not sent (it may be being sent):
// what sent_to = ” OR sent_to LIKE 'local:%' was.
func deskNotDone(alias string) string { return "NOT " + sendIn(alias, sendDone) }

// deskMaybeInAsana is the condition that the desk row alias may be in Asana: what
// maybe_in_asana_since <> ” was (a send to GitHub that came back without knowing is
// looked for on GitHub, when it is sent there again: not in Asana).
func deskMaybeInAsana(alias string) string { return sentToAsanaIn(alias, sendMaybe) }

// deskSentToGitHubAs is the condition (one parameter: the id) that the desk row alias is
// sent or being sent to GitHub as that id (a placeholder "gh:new:…", or the item).
func deskSentToGitHubAs(alias string) string {
	return alias + ".gid IN (SELECT sl.src_id FROM item_links sl WHERE sl.dst_place = 'github' AND sl.dst_id = ?" +
		" AND sl.kind = 'sent' AND sl.src_place = 'desk' AND sl.state IN ('sending', 'done'))"
}

// sendState is the state of src's 'sent' row, where it went and its target ("" for none).
func sendState(ctx context.Context, q dbQuerier, src linkRef) (state string, dst gid.Place, target string, err error) {
	var place string
	err = q.QueryRowContext(ctx, `SELECT state, dst_place, target FROM item_links
		WHERE kind = 'sent' AND src_place = ? AND src_id = ?`, src.place.String(), src.id).Scan(&state, &place, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return "", gid.PlaceUnknown, "", nil
	}
	dst, _ = gid.ParsePlace(place)
	return state, dst, target, err
}

// reclaimMaybeTx takes again the right to send src, maybe in place dst (an earlier send came
// back without knowing), to dst as placeholder: it is looked for there before it is made
// again. since stays when it was. claimed is false when src is not maybe in dst.
func reclaimMaybeTx(ctx context.Context, tx *sql.Tx, src linkRef, dst gid.Place, placeholder, target, values, at string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE item_links SET dst_id = ?1, state = 'sending', target = ?2, sent_values = ?3,
			since = CASE WHEN since <> '' THEN since ELSE ?4 END, checks = 0, sent_at = ?4, returned_at = '', updated_at = ?4
		WHERE kind = 'sent' AND src_place = ?5 AND src_id = ?6 AND state = 'maybe' AND dst_place = ?7`,
		placeholder, target, values, at, src.place.String(), src.id, dst.String())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// deskSentAs is the condition (one parameter: the id) that the desk row alias is sent or
// being sent to Asana as that id: what sent_to = ? was.
// It looks the id up by item_links_dst, not row by row: a create sent to Asana looks for
// the desk rows sent as it every time.
func deskSentAs(alias string) string {
	return alias + ".gid IN (SELECT sl.src_id FROM item_links sl WHERE sl.dst_place = 'asana' AND sl.dst_id = ?" +
		" AND sl.kind = 'sent' AND sl.src_place = 'desk' AND sl.state IN ('sending', 'done'))"
}

// sentDst is the dst_id of the send of the desk row alias ("" for none).
func sentDst(alias string) string { return sentColumn(alias, "sl.dst_id", "''") }

// sentToAsanaIn is the condition that the desk row alias is sent to Asana, in one of
// states.
func sentToAsanaIn(alias string, states ...string) string {
	return "EXISTS (SELECT 1 FROM item_links sl WHERE " + sentOf(alias) + " AND sl.dst_place = 'asana' AND sl.state IN ('" +
		strings.Join(states, "', '") + "'))"
}

// deskSendingToAsana is the condition that the desk row alias is being sent to Asana as a
// local gid ("local:...").
func deskSendingToAsana(alias string) string {
	return sentToAsanaIn(alias, sendSending) + " AND substr(" + sentDst(alias) + ", 1, " + strconv.Itoa(len(LocalPrefix)) +
		") = '" + LocalPrefix + "'"
}

// claimSendTx takes the right to send src to place dst as placeholder (sending since at),
// with where it goes (target) and the values sent (JSON): claimed is false when src is
// sent, being sent or maybe there already (only a thing never sent, or returned, can be).
func claimSendTx(ctx context.Context, tx *sql.Tx, src linkRef, dst gid.Place, placeholder, target, values, at string) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, target, sent_values,
			since, checks, sent_at, returned_at, created_at, updated_at)
		VALUES('sent', ?1, ?2, ?3, ?4, 'sending', ?5, ?6, ?7, 0, ?7, '', ?7, ?7)
		ON CONFLICT(src_place, src_id) WHERE kind = 'sent'
		DO UPDATE SET dst_place = excluded.dst_place, dst_id = excluded.dst_id, state = 'sending', target = excluded.target,
			sent_values = excluded.sent_values, since = excluded.since, checks = 0, sent_at = excluded.sent_at,
			returned_at = '', updated_at = excluded.updated_at
		WHERE item_links.state = 'returned'`,
		src.place.String(), src.id, dst.String(), placeholder, target, values, at)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// repointSendTx records that src (being sent, or maybe there) is in place dst as real
// (done), whatever its row said.
func repointSendTx(ctx context.Context, tx *sql.Tx, src linkRef, dst gid.Place, real, at string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, created_at, updated_at)
		VALUES('sent', ?1, ?2, ?3, ?4, 'done', ?5, ?5)
		ON CONFLICT(src_place, src_id) WHERE kind = 'sent'
		DO UPDATE SET dst_place = excluded.dst_place, dst_id = excluded.dst_id, state = 'done', since = '', checks = 0,
			updated_at = excluded.updated_at`,
		src.place.String(), src.id, dst.String(), real, at)
	return err
}

// returnSendTx records that the send of src (being sent) came back at at: maybe there
// since maybeSince, or (maybeSince "") returned. target, when not "", replaces where it
// was to go.
func returnSendTx(ctx context.Context, tx *sql.Tx, src linkRef, maybeSince, target, at string) error {
	state := sendReturned
	if maybeSince != "" {
		state = sendMaybe
	}
	_, err := tx.ExecContext(ctx, `UPDATE item_links SET state = ?1, dst_id = '', since = ?2, checks = 0, returned_at = ?3,
			target = CASE WHEN ?4 <> '' THEN ?4 ELSE target END, updated_at = ?3
		WHERE kind = 'sent' AND src_place = ?5 AND src_id = ?6 AND state = 'sending'`,
		state, maybeSince, at, target, src.place.String(), src.id)
	return err
}

// settleMaybeTx records what was found of src, maybe there: real (done), or ("") not
// there (returned).
func settleMaybeTx(ctx context.Context, tx *sql.Tx, src linkRef, dst gid.Place, real, at string) error {
	if real != "" {
		return repointSendTx(ctx, tx, src, dst, real, at)
	}
	_, err := tx.ExecContext(ctx, `UPDATE item_links SET state = 'returned', since = '', updated_at = ?
		WHERE kind = 'sent' AND src_place = ? AND src_id = ? AND state = 'maybe'`, at, src.place.String(), src.id)
	return err
}

// retrySendTx takes again the send of src begun at old (being sent, not found): it
// begins at at, looked for no more. ok is false when another call took it over.
func retrySendTx(ctx context.Context, tx *sql.Tx, src linkRef, old, at string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE item_links SET since = ?, checks = 0, updated_at = ?
		WHERE kind = 'sent' AND src_place = ? AND src_id = ? AND state = 'sending' AND since = ?`,
		at, at, src.place.String(), src.id, old)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// sendCheckedTx records that src, being sent, was looked for once more.
func sendCheckedTx(ctx context.Context, tx *sql.Tx, src linkRef, at string) error {
	_, err := tx.ExecContext(ctx, `UPDATE item_links SET checks = checks + 1, updated_at = ?
		WHERE kind = 'sent' AND src_place = ? AND src_id = ? AND state = 'sending'`, at, src.place.String(), src.id)
	return err
}

// holdSentTx moves the since of src (done) from old to hold: a right held on it (a desk
// project's sections; "" lets it go). ok is false when since was not old.
func holdSentTx(ctx context.Context, tx *sql.Tx, src linkRef, old, hold, at string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE item_links SET since = ?, updated_at = ?
		WHERE kind = 'sent' AND src_place = ? AND src_id = ? AND state = 'done' AND since = ?`,
		hold, at, src.place.String(), src.id, old)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// dropSendTx deletes the 'sent' row of src (src is deleted: a desk row, or a desk comment
// sent).
func dropSendTx(ctx context.Context, tx *sql.Tx, src linkRef) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM item_links WHERE kind = 'sent' AND src_place = ? AND src_id = ?",
		src.place.String(), src.id)
	return err
}

// sentRow is a 'sent' row as a desk row's backup holds it (put back by restoreSendTx).
type sentRow struct {
	state, dstID, target, values, since, sentAt, returnedAt string
	checks                                                  int
}

// restoreSendTx puts back the 'sent' row of src (to Asana, or GitHub by its id or its
// target), unless it has one: a desk row
// put back keeps what was sent of it, so that it is not sent twice.
func restoreSendTx(ctx context.Context, tx *sql.Tx, src linkRef, r sentRow, at string) error {
	if r.state == "" {
		return nil
	}
	// Where it was sent: GitHub's ids and targets are "gh:…" (Issue #106 段 3).
	dst := gid.PlaceAsana
	if strings.HasPrefix(r.dstID, "gh:") || readmodel.SendTargetOnGitHub(r.target) {
		dst = gid.PlaceGitHub
	}
	if r.state == sendSending {
		// Not put back as being sent: its placeholder may be another's (a line written by
		// hand), whose re-pointing would take it too. Whether it went is looked for in
		// Asana first, as for any send that came back without knowing.
		r.state, r.dstID = sendMaybe, ""
		if r.since == "" {
			r.since = at
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, target,
			sent_values, since, checks, sent_at, returned_at, created_at, updated_at)
		VALUES('sent', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		src.place.String(), src.id, dst.String(), r.dstID, r.state, r.target, r.values, r.since, r.checks, r.sentAt, r.returnedAt, at, at)
	return err
}

// deskTaskSentRow is the 'sent' row of desk task t as its columns say (as 移行 31 moves
// them): what a backup of it holds.
func deskTaskSentRow(t readmodel.DeskTaskRow) sentRow {
	r := sentRow{state: deskSentState(t.SentTo, t.MaybeInAsanaSince, t.ReturnedAt),
		target: t.SendTarget, values: t.SentValues, sentAt: t.SentAt, returnedAt: t.ReturnedAt}
	switch r.state {
	case sendSending:
		r.dstID, r.since = t.SentTo, t.SentAt
	case sendDone:
		r.dstID = t.SentTo
	case sendMaybe:
		r.since = t.MaybeInAsanaSince
	}
	return r
}

// deskSentState is the state of a desk row's send from what its columns were (in the
// order of 移行 31: sending, done, maybe, returned): "" for none.
func deskSentState(sentTo, maybeSince, returnedAt string) string {
	switch {
	case gid.IsLocal(sentTo), gid.IsGitHubNew(sentTo):
		return sendSending
	case sentTo != "":
		return sendDone
	case maybeSince != "":
		return sendMaybe
	case returnedAt != "":
		return sendReturned
	}
	return ""
}
