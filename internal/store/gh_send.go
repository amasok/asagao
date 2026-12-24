package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Sending desk tasks to GitHub (Issue #106 段 3, design 8 章). A send is queued in one
// transaction: the right to send the task (item_links, desk → github, on a placeholder
// "gh:new:…"), a placeholder item in the project (shown with ⇡), the create
// (github.create_draft or github.create_issue) and the fields to set once made. GitHub's
// sender then makes it and re-points the placeholder to the item GitHub made
// (GitHubCreateMade): the desk task becomes a mark of it. A create discarded returns the
// task to the desk, as maybe on GitHub when it may have been made (undo below).

// random22 is 22 random characters of [a-z2-7] (110 bits): a placeholder's, or a marker's.
func random22() string {
	b := make([]byte, 14)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:gid.GitHubNewLen]
}

// keyGitHubID is the prefix of gh_state's keys of the placeholders re-pointed: id:<placeholder>
// is the item it became (what a caller holding the placeholder reads, RealGitHubID).
const keyGitHubID = "id:"

// keyGitHubMade is the prefix of gh_state's keys of the items a send made: made:<item> is
// when (formatTime). GitHub lists a new item in its project a little later (seen on the
// real GitHub: a sync right after the send did not get it), so a round of items that ends
// within GitHubSentKeep of the send keeps it (saveGitHubProjectTx).
const keyGitHubMade = "made:"

// QueueGitHubSend queues the send of desk task in.TaskGID to GitHub (see above). A task sent
// before (to GitHub or to Asana) is not sent again: the result is that send (Already). A
// task that may be on GitHub (a send that came back without knowing) is sent again only to
// the same project (and repository), looked for there first (its create is queued as one
// to verify, with its marker); a task that may be in Asana is refused (ErrDeskMaybeInAsana).
func (s *Store) QueueGitHubSend(ctx context.Context, in readmodel.GitHubSend, now time.Time) (readmodel.DeskSendResult, error) {
	var out readmodel.DeskSendResult
	if err := checkDeskGID("task", in.TaskGID); err != nil {
		return out, err
	}
	if in.Build == nil || !gid.IsGitHub(in.Project) || (in.Repo != "" && !outbox.ValidGitHubRepo(in.Repo)) {
		return out, errors.New("send to GitHub: no project, or no way to make the body")
	}
	err := s.deskTx(ctx, in.By, now, func(w *deskWrite) error {
		out = readmodel.DeskSendResult{Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
		plan, err := githubSendPlanTx(w.ctx, w.tx, in)
		if err != nil {
			return err
		}
		root, subs, target, maybe := plan.Root, plan.Subtasks, plan.target, plan.maybe
		// the user's tasks an agent may not send (Issue #296)
		if err := checkAgentGitHubSend(w.ctx, w.tx, in.By, plan.GitHubSendPlan); err != nil {
			return err
		}
		if plan.Already { // nothing is sent: the send before is given back
			out, err = previousSend(w.ctx, w.tx, root)
			return err
		}
		if in.Check != nil { // what was shown is what is queued: checked in this transaction
			if err := in.Check(plan.GitHubSendPlan); err != nil {
				return err
			}
		}
		if plan.gone { // maybe a draft of a project GitHub no longer has: it is not there
			if err := settleMaybeTx(w.ctx, w.tx, deskRef(root.GID), gid.PlaceGitHub, "", w.at); err != nil {
				return err
			}
		}
		title, body, err := in.Build(root, subs, target.Marker)
		if err != nil {
			return err
		}
		placeholder := gid.GitHubNewPrefix + random22()
		tj, err := json.Marshal(target)
		if err != nil {
			return err
		}
		vj, err := json.Marshal(map[string]string{"title": title, "body": body})
		if err != nil {
			return err
		}
		var claimed bool
		if maybe {
			claimed, err = reclaimMaybeTx(w.ctx, w.tx, deskRef(root.GID), gid.PlaceGitHub, placeholder, string(tj), string(vj), w.at)
		} else {
			claimed, err = claimSendTx(w.ctx, w.tx, deskRef(root.GID), gid.PlaceGitHub, placeholder, string(tj), string(vj), w.at)
		}
		if err != nil {
			return err
		}
		if !claimed {
			return fmt.Errorf("task %s is being sent already: %w", root.GID, ErrDeskSent)
		}
		for _, sub := range subs { // their names are lines of the body: they go with it
			ok, err := claimSendTx(w.ctx, w.tx, deskRef(sub.GID), gid.PlaceGitHub, placeholder, "", "", w.at)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("task %s is being sent already: %w", sub.GID, ErrDeskSent)
			}
		}
		typ := ghmodel.ItemDraft
		kind := outbox.KindGitHubCreateDraft
		if in.Repo != "" {
			typ, kind = ghmodel.ItemIssue, outbox.KindGitHubCreateIssue
		}
		if _, err := w.exec(`INSERT INTO gh_project_items(id, project_id, position, type, repo, title, author, pass, fetched_at)
			VALUES(?1, ?2, (SELECT COALESCE(max(position), 0) + 1 FROM gh_project_items WHERE project_id = ?2), ?3, ?4, ?5, '', ?6, ?7)`,
			placeholder, in.Project, typ, in.Repo, title, plan.pass, formatTime(now)); err != nil {
			return err
		}
		op := &Op{Kind: kind, TaskGID: placeholder, State: OpPending, Place: outbox.PlaceGitHub, CreatedAt: formatTime(now)}
		p := outbox.GitHubCreate{Project: in.Project, Repo: in.Repo, Title: title, Body: body, Marker: target.Marker,
			ItemName: title, By: in.By, Viewer: in.Viewer, From: root.GID, ServerAt: target.ServerAt}
		if err := outbox.SetPayload(op, p); err != nil {
			return err
		}
		if err := saveOp(w.ctx, w.tx, op); err != nil {
			return err
		}
		if maybe { // it may be there: looked for before it is made again
			if _, err := w.exec(`UPDATE outbox SET verify = 1, attempts = 1, sent_at = ?1, last_sent_at = ?1,
				last_error = ?3 WHERE id = ?2`, w.at, op.ID, tGitHubMaybeMade.In(i18n.Default())); err != nil {
				return err
			}
		}
		fields := in.Fields
		if in.Due != nil && root.DueOn != "" {
			due := *in.Due
			due.Value, due.Display = root.DueOn, root.DueOn
			fields = append(fields, due)
		}
		for _, f := range fields {
			f.Item, f.Project, f.By, f.Viewer, f.ItemName = placeholder, in.Project, in.By, in.Viewer, title
			q, err := queueGitHubFieldTx(w.ctx, w.tx, f, now)
			if err != nil {
				return err
			}
			if q.ID != 0 { // sent whatever GitHub set when the item was added
				if _, err := w.exec(`UPDATE outbox SET base = json_set(base, '$.`+outbox.GitHubBaseAny+`', json('true')) WHERE id = ?`,
					q.ID); err != nil {
					return err
				}
			}
		}
		for _, c := range plan.Comments {
			out.KeptLocal = append(out.KeptLocal, c.GID)
		}
		out.TaskGID = placeholder
		out.Moved = append(out.Moved, readmodel.DeskMove{From: root.GID, To: placeholder})
		return w.log(desk.ActionSend, root.GID, root.ProjectGID, root.Name)
	})
	if err != nil {
		return readmodel.DeskSendResult{}, err
	}
	return out, nil
}

// PlanGitHubSend is what QueueGitHubSend(in) would send now (a dry run): read as it reads
// it, refused as it refuses (the project not kept, a task or a subtask maybe sent
// elsewhere), writing nothing.
func (s *Store) PlanGitHubSend(ctx context.Context, in readmodel.GitHubSend) (readmodel.GitHubSendPlan, error) {
	if err := checkDeskGID("task", in.TaskGID); err != nil {
		return readmodel.GitHubSendPlan{}, err
	}
	if !gid.IsGitHub(in.Project) || (in.Repo != "" && !outbox.ValidGitHubRepo(in.Repo)) {
		return readmodel.GitHubSendPlan{}, errors.New("send to GitHub: no project")
	}
	var plan githubSendPlan
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		plan, err = githubSendPlanTx(ctx, tx, in)
		if err != nil || plan.Already {
			return err
		}
		if err := checkAgentGitHubSend(ctx, tx, in.By, plan.GitHubSendPlan); err != nil { // Issue #296
			return err
		}
		// The pull requests linked are not carried to GitHub (Issue #263, design 5.3).
		plan.Pulls, err = shownPullsOfTx(ctx, tx, append([]string{plan.Root.GID}, subtaskGIDs(plan.Subtasks)...))
		return err
	})
	return plan.GitHubSendPlan, err
}

// githubSendPlan is what a send to GitHub sends (githubSendPlanTx), with what queueing it
// needs: the project's pass, where it goes (its marker), whether it is looked for first
// (maybe) and whether it was maybe on a project GitHub no longer has (gone: it is let go).
type githubSendPlan struct {
	readmodel.GitHubSendPlan
	pass   string
	target readmodel.GitHubSendTarget
	maybe  bool
	gone   bool
}

// githubSendPlanTx reads what sending in.TaskGID to GitHub sends, refusing what cannot be
// sent: the one reading of both the dry run (PlanGitHubSend) and the send
// (QueueGitHubSend), which writes nothing.
func githubSendPlanTx(ctx context.Context, q dbQuerier, in readmodel.GitHubSend) (githubSendPlan, error) {
	var plan githubSendPlan
	root, err := deskTaskRow(ctx, q, in.TaskGID)
	if err != nil {
		return plan, err
	}
	plan.Root = root
	if root.SentTo != "" {
		plan.Already = true
		return plan, nil
	}
	if isPlacedRoot(root) {
		return plan, errPlacedSend(root)
	}
	if err := q.QueryRowContext(ctx, "SELECT pass FROM gh_projects WHERE id = ? AND id <> ''", in.Project).Scan(&plan.pass); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return plan, readmodel.ErrGitHubProjectNotKept
		}
		return plan, err
	}
	state, dst, rawTarget, err := sendState(ctx, q, deskRef(root.GID))
	if err != nil {
		return plan, err
	}
	plan.target = readmodel.GitHubSendTarget{Project: in.Project, Repo: in.Repo, Marker: random22()}
	plan.maybe = state == sendMaybe
	if plan.maybe && dst == gid.PlaceGitHub {
		// Maybe a draft of a project GitHub no longer has: it is not there.
		if plan.gone, err = goneGitHubMaybe(ctx, q, rawTarget); err != nil {
			return plan, err
		}
		plan.maybe = !plan.gone
	}
	if plan.maybe {
		var old readmodel.GitHubSendTarget
		if dst != gid.PlaceGitHub {
			return plan, fmt.Errorf("task %s: %w", root.GID, ErrDeskMaybeInAsana)
		}
		// It is looked for where it may be: a draft in its project, an issue in its
		// repository (added then to the project asked for).
		if termsafe.Unmarshal([]byte(rawTarget), &old) != nil || old.Repo != in.Repo || old.Repo == "" && old.Project != in.Project ||
			!gid.IsRandom22(old.Marker) {
			return plan, fmt.Errorf("task %s: %w", root.GID, readmodel.ErrDeskMaybeOnGitHub)
		}
		plan.target = old
		plan.target.Project = in.Project
	}
	if plan.Subtasks, err = githubSubtasks(ctx, q, root.GID); err != nil {
		return plan, err
	}
	cs, err := deskCommentsOf(ctx, q, append([]string{root.GID}, subtaskGIDs(plan.Subtasks)...))
	if err != nil {
		return plan, err
	}
	for _, c := range cs {
		if c.SentTo == "" {
			plan.Comments = append(plan.Comments, c)
		}
	}
	return plan, nil
}

// githubSubtasks are the subtasks of desk task g sent with it to GitHub (as its checklist),
// each after its parent: those not sent on their own before (nor theirs). One that may be
// in Asana is refused (ErrDeskMaybeInAsana), as for a send to Asana.
func githubSubtasks(ctx context.Context, q dbQuerier, g string) ([]readmodel.DeskSubtask, error) {
	all, err := deskDescendants(ctx, q, g)
	if err != nil {
		return nil, err
	}
	kids := map[string][]readmodel.DeskTaskRow{}
	for _, t := range all {
		kids[t.ParentGID] = append(kids[t.ParentGID], t)
	}
	var out []readmodel.DeskSubtask
	var walk func(parent string, depth int) error
	walk = func(parent string, depth int) error {
		for _, t := range kids[parent] {
			if t.SentTo != "" { // sent on its own before: a mark, or on its way
				continue
			}
			if t.MaybeInAsanaSince != "" {
				return fmt.Errorf("task %s: %w", t.GID, readmodel.DeskMaybeError(t))
			}
			out = append(out, readmodel.DeskSubtask{DeskTaskRow: t, Depth: depth})
			if err := walk(t.GID, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return out, walk(g, 0)
}

func subtaskGIDs(subs []readmodel.DeskSubtask) []string {
	out := make([]string, len(subs))
	for i, s := range subs {
		out[i] = s.GID
	}
	return out
}

// RealGitHubID is the item placeholder ("gh:new:…") became, or placeholder itself while it
// is not made (any other id is given back as it is).
func (s *Store) RealGitHubID(ctx context.Context, placeholder string) (string, error) {
	return realGitHubIDOf(ctx, s.db, placeholder)
}

func realGitHubIDOf(ctx context.Context, q dbQuerier, placeholder string) (string, error) {
	if !gid.IsGitHubNew(placeholder) {
		return placeholder, nil
	}
	var real string
	err := q.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = ?", keyGitHubID+placeholder).Scan(&real)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !gid.IsGitHub(real)) {
		return placeholder, nil
	}
	return real, err
}

// isGitHubCreate reports whether k makes something on GitHub (a draft, an issue).
func isGitHubCreate(k Kind) bool {
	return k == outbox.KindGitHubCreateDraft || k == outbox.KindGitHubCreateIssue
}

// isGitHubMarked reports whether what k makes is found again by the marker its body ends
// with: a create, or a comment.
func isGitHubMarked(k Kind) bool { return isGitHubCreate(k) || k == outbox.KindGitHubAddComment }

// isGitHubSend reports whether k is one of a desk task's send to GitHub.
func isGitHubSend(k Kind) bool { return isGitHubCreate(k) || k == outbox.KindGitHubAddToProject }

// BeginGitHubCreate marks GitHub's pending entry checked (a create, a comment, or an add to
// a project, as the sender read and checked it) as being sent at now; serverAt (GitHub's
// time, from its last answer) is kept as when it was first sent, and the look for it starts
// again from the newest. false: it is no longer pending, or no longer what was checked (the
// next send checks it as it is then).
func (s *Store) BeginGitHubCreate(ctx context.Context, checked Op, serverAt, now time.Time) (bool, error) {
	var begun bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := pendingGitHubOpTx(ctx, tx, checked)
		if err != nil || op == nil || !isGitHubSend(op.Kind) && !isGitHubMarked(op.Kind) {
			return err
		}
		if op.Kind == outbox.KindGitHubAddComment {
			p, err := outbox.PayloadOf[outbox.GitHubAddComment](*op)
			if err != nil {
				return err
			}
			if p.ServerAt == "" && op.SentAt == "" && !serverAt.IsZero() { // not known: none (looked for to the end)
				p.ServerAt = serverAt.UTC().Format(time.RFC3339)
			}
			p.Cursor, p.Seen = "", 0
			if err := savePayload(ctx, tx, op, p); err != nil {
				return err
			}
		}
		if isGitHubCreate(op.Kind) {
			p, err := outbox.PayloadOf[outbox.GitHubCreate](*op)
			if err != nil {
				return err
			}
			if p.ServerAt == "" {
				if serverAt.IsZero() {
					serverAt = now
				}
				p.ServerAt = serverAt.UTC().Format(time.RFC3339)
			}
			p.Cursor, p.Seen = "", 0
			if err := savePayload(ctx, tx, op, p); err != nil {
				return err
			}
		}
		begun, err = beginCountedTx(ctx, tx, op, true, now)
		return err
	})
	return begun && err == nil, err
}

// SetGitHubCreateLook records how far the look for the marker of create (or comment) id got
// (cursor, and how many were looked at), for the next send to go on from.
func (s *Store) SetGitHubCreateLook(ctx context.Context, id int64, cursor string, seen int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil || op.Place != outbox.PlaceGitHub || !isGitHubMarked(op.Kind) || op.State != OpPending {
			return err
		}
		if op.Kind == outbox.KindGitHubAddComment {
			p, err := outbox.PayloadOf[outbox.GitHubAddComment](*op)
			if err != nil {
				return err
			}
			p.Cursor, p.Seen = cursor, seen
			return savePayload(ctx, tx, op, p)
		}
		p, err := outbox.PayloadOf[outbox.GitHubCreate](*op)
		if err != nil {
			return err
		}
		p.Cursor, p.Seen = cursor, seen
		return savePayload(ctx, tx, op, p)
	})
}

// GitHubCreateMade records what GitHub made for entry id (sent, or found by its marker):
// made.ID is a draft's item, an issue (create_issue: the entry becomes the issue's
// add_to_project, pending), or the item an issue was added as (add_to_project). An item
// re-points the placeholder (the cache's item, the fields waiting for it, the desk task:
// a mark of it now) and the entry goes.
func (s *Store) GitHubCreateMade(ctx context.Context, id int64, made ghmodel.Made, now time.Time) error {
	if !gid.IsGitHub(gid.GitHubPrefix + made.ID) {
		return fmt.Errorf("GitHub made %q, not a node id", made.ID)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Place != outbox.PlaceGitHub || !isGitHubSend(op.Kind) {
			return fmt.Errorf("outbox entry %d is not a send to GitHub", id)
		}
		real := gid.GitHubPrefix + made.ID
		if op.Kind == outbox.KindGitHubCreateIssue {
			p, err := outbox.PayloadOf[outbox.GitHubCreate](*op)
			if err != nil {
				return err
			}
			add := outbox.GitHubAddToProject{Project: p.Project, Content: real, Repo: p.Repo, Number: made.Number, Marker: p.Marker,
				ItemName: p.ItemName, By: p.By, Viewer: p.Viewer, From: p.From}
			if op.ApprovalID != "" {
				// An approval's create stays as approved (sent; its copy and signature are
				// of it): adding the issue made to the project is the push's own next step,
				// a new entry of no approval (Issue #246 段 4).
				next := &Op{Kind: outbox.KindGitHubAddToProject, TaskGID: op.TaskGID, TaskName: op.TaskName, State: OpPending,
					Place: outbox.PlaceGitHub, CreatedAt: op.CreatedAt, Base: map[string]any{}}
				if err := savePayload(audit.Internal(ctx), tx, next, add); err != nil {
					return err
				}
				if err := finishSentTx(ctx, tx, op.ID); err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `UPDATE gh_project_items SET content_id = ?, number = ?, state = 'OPEN' WHERE id = ?`,
					real, made.Number, op.TaskGID)
				return err
			}
			op.Kind = outbox.KindGitHubAddToProject
			op.State, op.LastError = OpPending, ""
			if err := outbox.SetPayload(op, add); err != nil {
				return err
			}
			if err := saveOpAs(ctx, tx, op, outbox.EventFollow); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE outbox SET kind = ?, verify = 0, attempts = 0 WHERE id = ?`, op.Kind, id); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE gh_project_items SET content_id = ?, number = ?, state = 'OPEN' WHERE id = ?`,
				real, made.Number, op.TaskGID)
			return err
		}
		return completeGitHubSendTx(ctx, tx, op, real, now)
	})
}

// completeGitHubSendTx re-points op's placeholder to item real (made by op) and drops op.
func completeGitHubSendTx(ctx context.Context, tx *sql.Tx, op *Op, real string, now time.Time) error {
	placeholder := op.TaskGID
	if !gid.IsGitHubNew(placeholder) {
		return fmt.Errorf("outbox entry %d is not on a placeholder", op.ID)
	}
	var project, from string
	if op.Kind == outbox.KindGitHubAddToProject {
		p, _ := outbox.BestEffortPayload[outbox.GitHubAddToProject](*op)
		project, from = p.Project, p.From
	} else {
		p, _ := outbox.BestEffortPayload[outbox.GitHubCreate](*op)
		project, from = p.Project, p.From
	}
	var have int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM gh_project_items WHERE id = ?", real).Scan(&have); err != nil {
		return err
	}
	if have > 0 { // a sync fetched it meanwhile
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_project_items WHERE id = ?", placeholder); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE gh_project_items SET id = ?1,
			pass = COALESCE((SELECT pass FROM gh_projects WHERE id = ?2 AND id <> ''), pass) WHERE id = ?3`,
		real, project, placeholder); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox SET task_gid = ? WHERE place = 'github' AND task_gid = ? AND id <> ?",
		real, placeholder, op.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, keyGitHubID+placeholder, real); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, keyGitHubMade+real, formatTime(now)); err != nil {
		return err
	}
	if err := deskGitHubSent(ctx, tx, placeholder, from, real, now); err != nil {
		return err
	}
	return finishSentTx(ctx, tx, op.ID) // (an approval's is kept as sent until its approval is done)
}

// deskGitHubSent makes the desk tasks sent as placeholder marks of real (GitHub's item, or
// issue): the task sent (from) keeps nothing (its notes are the body; its comments move to
// its memo task), its subtasks keep their notes in theirs (only their names were sent).
func deskGitHubSent(ctx context.Context, tx *sql.Tx, placeholder, from, real string, now time.Time) error {
	rows, err := deskTasksSentToGitHubAs(ctx, tx, placeholder)
	if err != nil || len(rows) == 0 {
		return err
	}
	w := systemWrite(ctx, tx, now)
	for _, t := range rows {
		kept := ""
		if t.GID != from {
			kept = t.NotesMD
		}
		if err := w.markSentIn(t, gid.PlaceGitHub, real, kept, desk.ActionSent); err != nil {
			return err
		}
	}
	return nil
}

// letGoneGitHubMaybeTx lets desk task src (maybe on GitHub, its target rawTarget) go back
// to the desk when it cannot be there: a draft of a project GitHub no longer has (its row
// kept as missing). gone: it is returned (sent as any task then).
func letGoneGitHubMaybeTx(ctx context.Context, tx *sql.Tx, src linkRef, rawTarget, at string) (gone bool, err error) {
	if gone, err = goneGitHubMaybe(ctx, tx, rawTarget); err != nil || !gone {
		return false, err
	}
	return true, settleMaybeTx(ctx, tx, src, gid.PlaceGitHub, "", at)
}

// goneGitHubMaybe reports whether a task maybe on GitHub (its target rawTarget) cannot be
// there: a draft of a project GitHub no longer has (its row kept as missing).
func goneGitHubMaybe(ctx context.Context, q dbQuerier, rawTarget string) (bool, error) {
	var t readmodel.GitHubSendTarget
	if termsafe.Unmarshal([]byte(rawTarget), &t) != nil || !gid.IsGitHub(t.Project) || t.Repo != "" {
		return false, nil
	}
	var missing string
	switch err := q.QueryRowContext(ctx, "SELECT missing FROM gh_projects WHERE id = ?", t.Project).Scan(&missing); {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil // not synced: it may still be there
	case err != nil:
		return false, err
	}
	return missing != "", nil
}

// returnGitHubSendTx returns to the desk what op (a create, discarded) was sending: the
// task sent is local again, maybe on GitHub (since) when the create may have been made, its
// target keeping the marker and when it was first sent (looked for when it is sent again);
// its subtasks are local again. The placeholder item and the fields waiting for it go.
func returnGitHubSendTx(ctx context.Context, tx *sql.Tx, op *Op, now time.Time) error {
	placeholder := op.TaskGID
	if !gid.IsGitHubNew(placeholder) {
		return nil
	}
	p, _ := outbox.BestEffortPayload[outbox.GitHubCreate](*op)
	w := systemWrite(ctx, tx, now)
	since := ""
	if op.Verify || op.Attempts > 1 || op.State == OpSending {
		since = op.SentAt
		if since == "" {
			since = w.at
		}
	}
	target := ""
	if gid.IsRandom22(p.Marker) {
		tj, err := json.Marshal(readmodel.GitHubSendTarget{Project: p.Project, Repo: p.Repo, Marker: p.Marker, ServerAt: p.ServerAt})
		if err != nil {
			return err
		}
		target = string(tj)
	}
	rows, err := deskTasksSentToGitHubAs(ctx, tx, placeholder)
	if err != nil {
		return err
	}
	for _, t := range rows {
		maybe, tgt := "", ""
		if t.GID == p.From {
			maybe, tgt = since, target
		}
		if err := returnSendTx(ctx, tx, deskRef(t.GID), maybe, tgt, w.at); err != nil {
			return err
		}
		if t.GID == p.From {
			if err := w.log(desk.ActionReturn, t.GID, t.ProjectGID, t.Name); err != nil {
				return err
			}
		}
	}
	return dropPlaceholderTx(ctx, tx, op)
}

// dropPlaceholderTx deletes op's placeholder item and the entries waiting for it (but op).
func dropPlaceholderTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	if err := dropQueuedWhere(ctx, tx, "place = 'github' AND task_gid = ? AND id <> ?", op.TaskGID, op.ID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM gh_project_items WHERE id = ?", op.TaskGID)
	return err
}

// checkGitHubCreateEntry is the check of the entries that make a draft or an issue: the
// repository, the title, and the body, whose marker is put back.
func checkGitHubCreateEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	v := outbox.FieldStr(*c.next, k)
	switch k {
	case "repo":
		return checkGitHubRepoTx(ctx, tx, v)
	case "title":
		if err := outbox.CheckGitHubTitle(v); err != nil || v != outbox.GitHubTitle(outbox.StripGitHubMarkers(v)) {
			return editErr(tEditBadChoice, k, v)
		}
		c.names["item_name"] = v
	case "body":
		marker := outbox.FieldStr(c.op, "marker")
		body, err := outbox.GitHubMarkedBody(outbox.GitHubEditableBody(v, marker), marker)
		if err != nil {
			return err
		}
		c.names["body"] = body
	}
	return nil
}

func init() {
	// A create dropped: the desk task is local again (maybe on GitHub when it may be there).
	undoCreate := func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.GitHubCreate) error {
		return returnGitHubSendTx(ctx, tx, op, time.Time{})
	}
	registerUndo(outbox.KindGitHubCreateDraft, undoCreate)
	registerUndo(outbox.KindGitHubCreateIssue, undoCreate)
	registerEditor(entryEditor{
		keys:  noKeys,
		check: checkGitHubCreateEntry,
		refresh: refreshMade(func(ctx context.Context, tx *sql.Tx, op Op) error {
			p, _ := outbox.BestEffortPayload[outbox.GitHubCreate](op)
			return setGitHubItemTitleTx(ctx, tx, op.TaskGID, p.Title, p.Repo)
		}),
		apply: notPutBack,
	}, outbox.KindGitHubCreateDraft, outbox.KindGitHubCreateIssue)
	// An add to the project dropped: the issue is made, so the desk task is a mark of it (it
	// is added to the project on GitHub, by hand).
	registerUndo(outbox.KindGitHubAddToProject, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.GitHubAddToProject) error {
		if !gid.IsGitHub(p.Content) {
			return returnGitHubSendTx(ctx, tx, op, time.Time{})
		}
		if err := deskGitHubSent(ctx, tx, op.TaskGID, p.From, p.Content, time.Time{}); err != nil {
			return err
		}
		return dropPlaceholderTx(ctx, tx, op)
	})
}
