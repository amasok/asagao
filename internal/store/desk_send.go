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
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// subtypeToSend is the type a desk task of kind s is created with in Asana: "" (Asana's
// default) for an ordinary task, milestone for a milestone.
func subtypeToSend(s string) string {
	if desk.SubtypeOf(s) == desk.SubtypeMilestone {
		return desk.SubtypeMilestone
	}
	return ""
}

// Sending local-only tasks and projects to Asana (Issue #99, design.md 5 章 "上げる流れ",
// "手元のプロジェクトを上げる流れ").

// ErrDeskMaybeInAsana is readmodel.ErrDeskMaybeInAsana.
var ErrDeskMaybeInAsana = readmodel.ErrDeskMaybeInAsana

// checkSendTarget reports what is wrong with where a send goes: exactly one of a project
// (and its section), a parent or my tasks (with its workspace and assignee).
func checkSendTarget(t readmodel.DeskSendTarget) error {
	n := 0
	for _, set := range []bool{t.Project != "", t.Parent != "", t.MyTasks} {
		if set {
			n++
		}
	}
	switch {
	case n != 1:
		return errors.New("send_to_asana needs one of project, parent or my_tasks")
	case t.Section != "" && t.Project == "":
		return errors.New("send_to_asana: section needs project")
	case t.MyTasks && (t.Workspace == "" || t.Assignee == ""):
		return errors.New("send_to_asana: my_tasks needs the workspace and the user")
	case gid.IsDesk(t.Project) || gid.IsDesk(t.Section) || gid.IsDesk(t.Parent):
		return fmt.Errorf("send_to_asana: the destination must be in Asana: %w", ErrNotDesk)
	}
	return nil
}

// DeskSendTask sends local-only task in.TaskGID to Asana, in one transaction: the right
// to send it is taken by a conditional write of its send (claimSendTx: never sent, or
// returned), each task sent (it, and its subtasks with IncludeSubtasks) is created in the
// cache as a "local:" task with its create queued (the description converted by
// in.TaskNotes, a subtask under its parent's local task, completed ones completed), with
// IncludeComments its comments are queued too, and their sends (item_links) record what
// they were sent as (the local gid, when, where to, the values). Subtasks left out become
// top-level tasks, kept on the desk.
//
// A task sent before (a second call) is not sent again: the result is that send, with
// Already set. A task that may be in Asana already (maybe_in_asana_since) is refused with
// ErrDeskMaybeInAsana until that is settled.
func (s *Store) DeskSendTask(ctx context.Context, in readmodel.DeskSend, by string, now time.Time) (readmodel.DeskSendResult, error) {
	var out readmodel.DeskSendResult
	if err := checkDeskGID("task", in.TaskGID); err != nil {
		return out, err
	}
	if in.TaskNotes == nil || in.Comment == nil {
		return out, errors.New("send_to_asana: no rich text conversion")
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		out = readmodel.DeskSendResult{Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
		root, err := deskTaskRow(w.ctx, w.tx, in.TaskGID)
		if err != nil {
			return err
		}
		if root.SentTo != "" { // sent before: that send, wherever this one was to go
			out, err = previousSend(w.ctx, w.tx, root)
			return err
		}
		if p := in.PlacedAt; p != nil && (root.ProjectGID != p.Project || root.SectionGID != p.Section || root.ParentGID != p.Parent) {
			// the destination was where it was placed, and it has been moved since (Issue #157)
			return fmt.Errorf("task %s: %w", root.GID, readmodel.ErrDeskPlaceChanged)
		}
		if err := checkSendTarget(in.Target); err != nil {
			return err
		}
		if root.MaybeInAsanaSince != "" {
			// Maybe on GitHub, in a project GitHub no longer has: it is not there.
			gone, err := letGoneGitHubMaybeTx(w.ctx, w.tx, deskRef(root.GID), root.SendTarget, w.at)
			if err != nil {
				return err
			}
			if !gone {
				return fmt.Errorf("task %s: %w", root.GID, readmodel.DeskMaybeError(root))
			}
		}
		shown, plan, leftOut, err := planSendTx(w.ctx, w.tx, root, in)
		if err != nil {
			return err
		}
		send := shown.Tasks
		in.Target = shown.Target
		for _, sub := range send[1:] {
			if sub.MaybeInAsanaSince != "" {
				return fmt.Errorf("task %s: %w", sub.GID, readmodel.DeskMaybeError(sub))
			}
		}
		// an agent may not send a task the user must check (Issue #296, design.md 4.2):
		// once in Asana, completing it there would end the wait without the user
		if err := w.checkAgentWrites(send, desk.AgentWrite{Send: true}); err != nil {
			return err
		}
		if in.Check != nil { // what was shown is what is queued: checked in this transaction
			if err := in.Check(shown); err != nil {
				return err
			}
		}
		out.DroppedFields, out.SubtaskProjects = plan.dropped, plan.subProj
		localOf := map[string]string{}
		for i, t := range send {
			// its kind goes with it (Issue #293): a milestone is created as one in Asana
			nt := task.NewTask{Name: t.Name, DueOn: t.DueOn, StartOn: t.StartOn, Subtype: subtypeToSend(t.ResourceSubtype)}
			if t.NotesMD != "" {
				nt.HTMLNotes, nt.Notes = in.TaskNotes(t.NotesMD)
			}
			target := readmodel.DeskSendTarget{ParentDesk: t.ParentGID}
			if i == 0 {
				target = in.Target
				nt.ProjectGID, nt.SectionGID, nt.ParentGID = target.Project, target.Section, target.Parent
				if target.MyTasks {
					nt.WorkspaceGID, nt.AssigneeGID = target.Workspace, target.Assignee
				}
			} else {
				nt.ParentGID = localOf[t.ParentGID]
			}
			local, err := createTaskTx(w.ctx, w.tx, nt, t.Completed, now)
			if errors.Is(err, task.ErrMilestoneStart) { // (only from a backup restored as it was)
				return i18n.Errorf(tSendMilestoneStart, t.GID, t.Name, err)
			}
			if err != nil {
				return fmt.Errorf("task %s (%s): %w", t.GID, t.Name, err)
			}
			if err := plan.apply(w.ctx, w.tx, t.GID, local); err != nil {
				return fmt.Errorf("task %s (%s): %w", t.GID, t.Name, err)
			}
			tj, err := json.Marshal(target)
			if err != nil {
				return err
			}
			vj, err := json.Marshal(readmodel.DeskSentValues{Name: nt.Name, HTMLNotes: nt.HTMLNotes, Notes: nt.Notes,
				Completed: t.Completed, DueOn: nt.DueOn, StartOn: nt.StartOn, NotesMD: t.NotesMD,
				ResourceSubtype: desk.SubtypeOf(t.ResourceSubtype),
				Fields:          plan.sentFields(t.GID), KeptFields: plan.kept[t.GID]})
			if err != nil {
				return err
			}
			claimed, err := claimSendTx(w.ctx, w.tx, deskRef(t.GID), gid.PlaceAsana, local, string(tj), string(vj), w.at)
			if err != nil {
				return err
			}
			if !claimed {
				return fmt.Errorf("task %s is being sent already: %w", t.GID, ErrDeskSent)
			}
			localOf[t.GID] = local
			out.Moved = append(out.Moved, readmodel.DeskMove{From: t.GID, To: local})
		}
		cs, err := deskCommentsOf(w.ctx, w.tx, taskGIDs(send))
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.SentTo != "" {
				continue
			}
			if !in.IncludeComments || c.MaybeInAsanaSince != "" { // maybe added already: not twice
				out.KeptLocal = append(out.KeptLocal, c.GID)
				continue
			}
			html, plain, err := in.Comment(c.TextMD, c.CreatedBy)
			if err != nil {
				return err
			}
			story := newLocalGID()
			if err := addCommentLocal(w.ctx, w.tx, story, localOf[c.TaskGID], plain, html, in.Author, now); err != nil {
				return err
			}
			claimed, err := claimSendTx(w.ctx, w.tx, deskRef(c.GID), gid.PlaceAsana, story, "", "", w.at)
			if err != nil {
				return err
			}
			if !claimed {
				return fmt.Errorf("comment %s is being sent already: %w", c.GID, ErrDeskSent)
			}
		}
		for _, t := range leftOut {
			if err := w.makeTopLevel(t); err != nil {
				return err
			}
			out.KeptLocal = append(out.KeptLocal, t.GID)
		}
		// the links between the tasks sent go as Asana's dependencies (Issue #296,
		// design-send.md 6.2), after their creates
		if out.DependenciesSent, err = w.queueSentDeps(localOf, nil, now); err != nil {
			return err
		}
		out.TaskGID = localOf[root.GID]
		return w.log(desk.ActionSend, root.GID, root.ProjectGID, root.Name)
	})
	if err != nil {
		return readmodel.DeskSendResult{}, err
	}
	return out, nil
}

// planSendTx is what sending root as in says sends, read from q: the one reading of it,
// for the send itself and for what a confirmation shows. fields is how the custom fields go
// (as plan says them), leftOut the subtasks a send without them leaves on the desk. A task
// placed on Asana (Issue #151 段 4) goes with its subtasks, as it is shown.
func planSendTx(ctx context.Context, q dbQuerier, root readmodel.DeskTaskRow, in readmodel.DeskSend) (plan readmodel.DeskSendPlan,
	fields fieldPlan, leftOut []readmodel.DeskTaskRow, err error) {
	plan.Target = in.Target
	// An Asana parent still "local:" (its create queued) is recorded by its Asana gid
	// when that is known: the mapping may be pruned or reset before this send settles.
	if plan.Target.Parent, err = resolveLocal(ctx, q, in.Target.Parent); err != nil {
		return plan, fields, nil, err
	}
	subs, err := deskDescendants(ctx, q, root.GID)
	if err != nil {
		return plan, fields, nil, err
	}
	withSubs := in.IncludeSubtasks || isPlacedRoot(root)
	plan.Tasks = []readmodel.DeskTaskRow{root}
	skip := map[string]bool{}
	for _, sub := range subs {
		switch {
		case skip[sub.ParentGID]:
			skip[sub.GID] = true
		case !withSubs:
			skip[sub.GID] = true
			if sub.ParentGID == root.GID && sub.SentTo == "" {
				leftOut = append(leftOut, sub)
			}
		case sub.SentTo != "": // sent on its own before: a mark, or on its way
			skip[sub.GID] = true
		default:
			plan.Tasks = append(plan.Tasks, sub)
		}
	}
	gids := taskGIDs(plan.Tasks)
	cs, err := deskCommentsOf(ctx, q, gids)
	if err != nil {
		return plan, fields, nil, err
	}
	for _, c := range cs {
		if c.SentTo == "" && c.MaybeInAsanaSince == "" { // (maybe added already: not twice)
			plan.Comments = append(plan.Comments, c)
		}
	}
	if fields, err = planSendFields(ctx, q, plan.Tasks, plan.Target, in.WithSubtaskFields); err != nil {
		return plan, fields, nil, err
	}
	for _, t := range plan.Tasks {
		for _, v := range fields.values[t.GID] {
			plan.Fields = append(plan.Fields, readmodel.DeskSentField{TaskGID: t.GID, FieldGID: v.field, Field: v.name,
				Display: v.display, Text: v.text, API: v.api})
		}
	}
	plan.DroppedFields, plan.SubtaskProjects = fields.dropped, fields.subProj
	plan.Deps, err = deskDepRows(ctx, q, gids)
	return plan, fields, leftOut, err
}

// DeskPlanSends returns what each of ins would send (DeskSendTask), all as the desk is at
// one moment. It refuses nothing the send would refuse but a task that is not there.
func (s *Store) DeskPlanSends(ctx context.Context, ins ...readmodel.DeskSend) ([]readmodel.DeskSendPlan, error) {
	var out []readmodel.DeskSendPlan
	for _, in := range ins {
		if err := checkDeskGID("task", in.TaskGID); err != nil {
			return nil, err
		}
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		for _, in := range ins {
			root, err := deskTaskRow(ctx, tx, in.TaskGID)
			if err != nil {
				return err
			}
			p, _, _, err := planSendTx(ctx, tx, root, in)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// makeTopLevel makes subtask t a top-level task of its project's first section, last in
// it, with its subtasks (a subtask left out of its parent's send stays on the desk).
func (w *deskWrite) makeTopLevel(t readmodel.DeskTaskRow) error {
	section, err := w.firstSection(t.ProjectGID)
	if err != nil {
		return err
	}
	if _, err := w.exec(`UPDATE desk_tasks SET parent_gid = '', section_gid = ?1, changed_at = ?2, changed_by = ?3,
		position = (SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?4 AND section_gid = ?1 AND parent_gid = '')
		WHERE gid = ?5`, section, w.at, w.by, t.ProjectGID, t.GID); err != nil {
		return err
	}
	return w.log(desk.ActionSetParent, t.GID, t.ProjectGID, t.Name)
}

// previousSend is the result of the send that took root before: where it and its
// subtasks went (by their Asana gids once created), and the comments that stayed on the
// desk (on them, or moved to their memo tasks).
func previousSend(ctx context.Context, q dbQuerier, root readmodel.DeskTaskRow) (readmodel.DeskSendResult, error) {
	out := readmodel.DeskSendResult{Already: true, Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
	subs, err := deskDescendants(ctx, q, root.GID)
	if err != nil {
		return out, err
	}
	var sent []string
	for _, t := range append([]readmodel.DeskTaskRow{root}, subs...) {
		if t.SentTo == "" {
			continue
		}
		to, err := resolveLocal(ctx, q, t.SentTo)
		if err != nil {
			return out, err
		}
		out.Moved = append(out.Moved, readmodel.DeskMove{From: t.GID, To: to})
		sent = append(sent, t.GID)
	}
	if len(out.Moved) > 0 {
		out.TaskGID = out.Moved[0].To
	}
	for _, g := range sent {
		cs, err := deskRows(ctx, q, scanDeskComment, `SELECT `+deskCommentColumns+` FROM desk_comments
			WHERE `+deskNotSent("desk_comments")+` AND (task_gid = ?1 OR task_gid IN (SELECT gid FROM desk_tasks WHERE memo_for = ?1))
			ORDER BY created_at, rowid`, g)
		if err != nil {
			return out, err
		}
		for _, c := range cs {
			out.KeptLocal = append(out.KeptLocal, c.GID)
		}
	}
	return out, nil
}

// DeskSendRows returns what sending local-only task g would send (for a dry run): it and,
// with includeSubtasks, its subtasks not sent yet, and their comments not sent yet.
func (s *Store) DeskSendRows(ctx context.Context, g string, includeSubtasks bool) (readmodel.DeskRows, error) {
	ps, err := s.DeskPlanSends(ctx, readmodel.DeskSend{TaskGID: g, IncludeSubtasks: includeSubtasks})
	if err != nil {
		return readmodel.DeskRows{}, err
	}
	return readmodel.DeskRows{Tasks: ps[0].Tasks, Comments: ps[0].Comments}, nil
}

// --- projects ---

// DeskPlanProjectSend returns what sending local project g would send, all as the desk is
// at one moment.
func (s *Store) DeskPlanProjectSend(ctx context.Context, g string) (readmodel.DeskProjectSendPlan, error) {
	var out readmodel.DeskProjectSendPlan
	if err := checkDeskGID("project", g); err != nil {
		return out, err
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		p, err := deskProjectRow(ctx, tx, g)
		if err != nil {
			return err
		}
		out, err = planProjectSendTx(ctx, tx, p)
		return err
	})
	return out, err
}

// planProjectSendTx is DeskPlanProjectSend of project p in q. Its tasks go to the Asana
// project an earlier send made, when there is one (their Target).
func planProjectSendTx(ctx context.Context, q dbQuerier, p readmodel.DeskProjectRow) (readmodel.DeskProjectSendPlan, error) {
	out := readmodel.DeskProjectSendPlan{Name: p.Name, SentTo: p.SentTo}
	var err error
	if p.SentTo != "" {
		err = q.QueryRowContext(ctx, "SELECT team_gid FROM projects WHERE gid = ?", p.SentTo).Scan(&out.SentToTeam)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
	}
	if out.Sections, err = deskSections(ctx, q, p.GID); err != nil {
		return out, err
	}
	roots, err := deskProjectToSend(ctx, q, p.GID)
	if err != nil {
		return out, err
	}
	var gids []string
	for _, t := range roots {
		sp, _, _, err := planSendTx(ctx, q, t, readmodel.DeskSend{TaskGID: t.GID,
			Target: readmodel.DeskSendTarget{Project: p.SentTo}, IncludeSubtasks: true})
		if err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, sp)
		gids = append(gids, taskGIDs(sp.Tasks)...)
	}
	if out.Deps, err = deskDepRows(ctx, q, gids); err != nil {
		return out, err
	}
	out.Links, err = deskProjectLinks(ctx, q, p.GID)
	return out, err
}

// deskProjectToSend returns the top-level tasks of local project g still on the desk (not
// sent, nor being sent, nor maybe in Asana; not a memo), in their order.
func deskProjectToSend(ctx context.Context, q dbQuerier, g string) ([]readmodel.DeskTaskRow, error) {
	return deskRows(ctx, q, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
		WHERE t.project_gid = ? AND t.parent_gid = '' AND NOT `+sendIn("t", sendSending, sendDone, sendMaybe)+` AND t.memo_for = ''
		ORDER BY COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.position, t.rowid`, g)
}

// DeskClaimProjectSend takes the right to create local project g in Asana (design.md 5 章
// "手元のプロジェクトを上げる流れ" 1): a conditional update writes sending_since (now) when it
// is empty. Otherwise the claim says how far an earlier send got: created in Asana (SentTo),
// being created by another call (InProgress: claimed less than desk.ProjectRetryAfter ago
// and not looked for yet), or not known (Unknown: look for it since Since).
func (s *Store) DeskClaimProjectSend(ctx context.Context, g string, by string, now time.Time) (readmodel.DeskProjectClaim, error) {
	return s.DeskClaimProjectSendShown(ctx, g, nil, by, now)
}

// DeskClaimProjectSendShown is DeskClaimProjectSend that gives check (nil: none) what the
// send sends, in the same transaction: an error refuses it, nothing taken. It is not asked
// while another call is creating the project (InProgress).
func (s *Store) DeskClaimProjectSendShown(ctx context.Context, g string, check func(readmodel.DeskProjectSendPlan) error,
	by string, now time.Time) (readmodel.DeskProjectClaim, error) {
	var out readmodel.DeskProjectClaim
	if err := checkDeskGID("project", g); err != nil {
		return out, err
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		out = readmodel.DeskProjectClaim{Name: p.Name, SentTo: p.SentTo, Checks: p.SendChecks}
		shown := func() error {
			if check == nil {
				return nil
			}
			plan, err := planProjectSendTx(w.ctx, w.tx, p)
			if err != nil {
				return err
			}
			return check(plan)
		}
		if p.SentTo != "" {
			return shown()
		}
		if p.SendingSince == "" {
			if err := shown(); err != nil {
				return err
			}
			claimed, err := claimSendTx(w.ctx, w.tx, deskRef(g), gid.PlaceAsana, "", "", "", w.at)
			if err != nil || !claimed {
				out.InProgress = true
				return err
			}
			out.Claimed, out.Since = true, now
			return nil
		}
		since, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil {
			since = time.Time{}
		}
		out.Since = since
		if p.SendChecks == 0 && now.Sub(since) < desk.ProjectRetryAfter {
			out.InProgress = true
			return nil
		}
		out.Unknown = true
		return shown()
	})
	return out, err
}

// DeskRetryProjectSend takes the right to create local project g in Asana again, after
// an earlier try whose result is not known (since) was looked for enough without being
// found: only one caller gets it (the conditional update on since).
func (s *Store) DeskRetryProjectSend(ctx context.Context, g string, since time.Time, by string, now time.Time) (bool, error) {
	won := false
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		old, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil || !old.Equal(since) || p.SentTo != "" {
			return nil
		}
		won, err = retrySendTx(w.ctx, w.tx, deskRef(g), p.SendingSince, w.at)
		return err
	})
	return won, err
}

// DeskProjectSendFailed records that creating local project g in Asana (claimed at since)
// failed: when it surely made nothing (unknown false) the claim is let go, so that it can
// be sent again; otherwise it stays, and the project was looked for once more (send_checks).
func (s *Store) DeskProjectSendFailed(ctx context.Context, g string, since time.Time, unknown bool, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		old, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil || !old.Equal(since) || p.SentTo != "" {
			return nil // another call took it over
		}
		if unknown {
			return sendCheckedTx(w.ctx, w.tx, deskRef(g), w.at)
		}
		return returnSendTx(w.ctx, w.tx, deskRef(g), "", "", w.at)
	})
}

// DeskProjectSent records that local project g was created in Asana as real: its tasks
// are sent next, one by one (DeskSendTask); once all of them are, the project is a mark
// (DeskProjects leaves it out). Its memo tasks, which are never sent, move to 作業メモ.
// The Asana tasks listed in it by reference (Issue #313, design.md 8 章) are taken off in
// the same transaction (by desk.BySystem); DeskProjectSentWith keeps them, for a send that
// puts them in the Asana project too (DeskDropProjectLinks takes them off afterwards).
func (s *Store) DeskProjectSent(ctx context.Context, g, real string, by string, now time.Time) error {
	return s.DeskProjectSentWith(ctx, g, real, false, by, now)
}

// DeskProjectSentWith is DeskProjectSent; keepLinks leaves the references of g as they are.
func (s *Store) DeskProjectSentWith(ctx context.Context, g, real string, keepLinks bool, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if p.SentTo != "" {
			if p.SentTo != real {
				return fmt.Errorf("local project %s was sent as %s already", g, p.SentTo)
			}
			return nil
		}
		if err := repointSendTx(w.ctx, w.tx, deskRef(g), gid.PlaceAsana, real, w.at); err != nil {
			return err
		}
		if err := w.logRow(activityRow{action: desk.ActionSendProject, target: g, project: g, name: p.Name, sentTo: real}); err != nil {
			return err
		}
		if !keepLinks {
			if _, err := w.dropProjectLinks(g, nil); err != nil {
				return err
			}
		}
		return w.moveMemosOut(g)
	})
}

// DeskDropProjectLinks takes the Asana tasks tasks (nil: every one) off local project g,
// which was sent to Asana (DeskProjectSentWith kept them), by desk.BySystem; it returns
// those taken off. A project not sent is refused (DeskUnlink takes them off one on the
// desk).
func (s *Store) DeskDropProjectLinks(ctx context.Context, g string, tasks []string, by string, now time.Time) ([]readmodel.DeskLinkRow, error) {
	var out []readmodel.DeskLinkRow
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if p.SentTo == "" || gid.IsLocal(p.SentTo) {
			return fmt.Errorf("local project %s is not sent to Asana", g)
		}
		out, err = w.dropProjectLinks(g, tasks)
		return err
	})
	return out, err
}

// dropProjectLinks takes the Asana tasks tasks (nil: every one) off local project g as
// desk.BySystem (asagao does it, design.md 8 章: unlink_task by system).
func (w *deskWrite) dropProjectLinks(g string, tasks []string) ([]readmodel.DeskLinkRow, error) {
	if tasks == nil {
		links, err := deskRows(w.ctx, w.tx, func(scan func(...any) error) (string, error) {
			var t string
			return t, scan(&t)
		}, "SELECT task_gid FROM desk_links WHERE project_gid = ? ORDER BY rowid", g)
		if err != nil {
			return nil, err
		}
		tasks = links
	}
	by := w.by
	w.by = desk.BySystem
	defer func() { w.by = by }()
	var out []readmodel.DeskLinkRow
	for _, t := range tasks {
		r, _, err := w.unlink(t, g)
		if err != nil {
			return nil, err
		}
		out = append(out, r...)
	}
	return out, nil
}

// moveMemosOut moves the memo tasks of local project g (sent to Asana now) with their
// subtasks to where placeFor puts a task of a sent project (作業メモ, made when there is
// none): a memo task is never sent, and a sent project takes no new task, so left in it
// it would keep the project on the sidebar for ever.
func (w *deskWrite) moveMemosOut(g string) error {
	memos, err := deskRows(w.ctx, w.tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
		WHERE t.project_gid = ? AND t.parent_gid = '' AND t.memo_for <> '' AND `+deskNotSent("t")+`
		ORDER BY COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.position, t.rowid`, g)
	if err != nil {
		return err
	}
	for _, m := range memos {
		project, section, err := w.placeFor(g)
		if err != nil {
			return err
		}
		if _, err := w.exec(`UPDATE desk_tasks SET project_gid = ?1, section_gid = ?2,
			position = (SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?1 AND section_gid = ?2 AND parent_gid = '')
			WHERE gid = ?3`, project, section, m.GID); err != nil {
			return err
		}
		if err := w.moveDescendants(m.GID, project); err != nil {
			return err
		}
		if err := w.log(desk.ActionMoveTask, m.GID, project, m.Name); err != nil {
			return err
		}
	}
	return nil
}

// DeskClaimProjectSections takes the right to make the sections of local project g in
// the Asana project it was created as, so that two processes sending it at once do not
// both make them: sending_since (empty once the project was created) holds the claim, and
// a claim older than desk.ProjectSectionsHold (its process gone) is taken over. ok is
// false while another call holds it; token is what DeskProjectSectionsDone lets go.
func (s *Store) DeskClaimProjectSections(ctx context.Context, g string, by string, now time.Time) (token string, ok bool, err error) {
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if p.SentTo == "" {
			return fmt.Errorf("local project %s is not created in Asana yet", g)
		}
		if p.SendingSince != "" {
			held, err := time.Parse(time.RFC3339Nano, p.SendingSince)
			if err == nil && now.Sub(held) < desk.ProjectSectionsHold {
				return nil // another call is making them
			}
		}
		held, err := holdSentTx(w.ctx, w.tx, deskRef(g), p.SendingSince, w.at, w.at)
		if held {
			token, ok = w.at, true
		}
		return err
	})
	return token, ok, err
}

// DeskProjectSectionsDone lets go of the right DeskClaimProjectSections took (token),
// unless another call took it over meanwhile.
func (s *Store) DeskProjectSectionsDone(ctx context.Context, g, token string, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		_, err := holdSentTx(w.ctx, w.tx, deskRef(g), token, "", w.at)
		return err
	})
}

// DeskProjectSendRows returns what sending local project g sends: its sections, and its
// top-level tasks still on the desk (not sent, nor being sent, nor maybe in Asana), in
// their order. Tasks lists every task of the project shown on the desk or sent, for the
// progress (Tasks with sent_to set are done).
func (s *Store) DeskProjectSendRows(ctx context.Context, g string) (sections []readmodel.DeskSectionRow, toSend, all []readmodel.DeskTaskRow, err error) {
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		if _, err := deskProjectRow(ctx, tx, g); err != nil {
			return err
		}
		if sections, err = deskSections(ctx, tx, g); err != nil {
			return err
		}
		if toSend, err = deskProjectToSend(ctx, tx, g); err != nil {
			return err
		}
		all, err = deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumns+" FROM desk_tasks WHERE project_gid = ? AND memo_for = '' ORDER BY rowid", g)
		return err
	})
	return sections, toSend, all, err
}
