package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/domain/timetrack"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

// The entries of things that are not tasks a person changes (Issue #294 段 4b, openspec/
// changes/approval-edit-batch design-fields.md 2・3 章): a project's fields and brief, a
// status update, a section, a tag, an option of a field, a section of My Tasks, time, and
// GitHub's fields and sends. Each value is checked here as its write checks it (in the
// transaction that writes it), and the cache made to show the entry as it is now: what it
// did undone (as when it is discarded) and its kind's entries applied again, or, for a
// thing it creates, the thing itself written again.

var (
	tEditNoMySection = i18n.New("マイタスクのセクション %s はありません", "My Tasks has no section %s")
	tEditGitHubLogin = i18n.New("GitHub のログインが変わったため、この行は書き換えられません (外すことはできます)",
		"GitHub's login changed: this entry cannot be changed (it can be taken out)")
	tEditNoRepo  = i18n.New("リポジトリ %s はキャッシュにありません", "repository %s is not in the cache")
	tEditNoGHFld = i18n.New("GitHub のフィールド %s はキャッシュのプロジェクトにありません", "GitHub's field %s is not in the cached project")
	tEditBothPos = i18n.New("前と後の両方は指定できません", "before and after cannot both be given")
	tEditNeedPos = i18n.New("セクションを移す先 (前か後) を 1 つ選んでください", "choose where the section goes (before or after one)")
)

// objectKeys are the keys entry op changes of a thing that is not a task (approval.FieldKey'd,
// by the kind of thing), for its payload keys ks: nil for a kind of a task's.
func objectKeys(op Op, ks []string) []string {
	var prefix string
	switch op.Kind {
	case OpUpdateProject:
		prefix = "project."
	case OpUpdateTag:
		prefix = "tag."
	case OpUpdateBrief:
		if p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op); p.Delete {
			return []string{"brief.text", "brief.title"}
		}
		prefix = "brief."
	case OpCreateSection, OpRenameSection, OpInsertSection, OpDeleteSection:
		var out []string
		for _, k := range ks {
			switch {
			case k == "name" && op.Kind != OpInsertSection:
				out = append(out, "section.name")
			case k == "before" || k == "after":
				out = append(out, "section.position")
			}
		}
		if op.Kind == OpDeleteSection {
			out = []string{"section.name", "section.position"}
		}
		if out == nil {
			out = []string{}
		}
		slices.Sort(out)
		return slices.Compact(out)
	case OpAddTimeEntry, OpUpdateTimeEntry, OpDeleteTimeEntry:
		return []string{"time:" + outbox.FieldStr(op, "entry")}
	case OpMoveMySection:
		return []string{"my_section"}
	default:
		return nil
	}
	out := []string{}
	for _, k := range ks {
		if k != "workspace" {
			out = append(out, prefix+approval.FieldKey(k))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// objectWorkspaceTx is the workspace of the thing entry op changes ("" when not known or
// a task's: editWorkspaceTx reads it).
func objectWorkspaceTx(ctx context.Context, tx *sql.Tx, op Op) (ws string, err error) {
	switch op.Kind {
	case OpUpdateProject, OpCreateStatus, OpUpdateBrief:
		err = scanIfAny(tx.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", op.TaskGID), &ws)
	case OpCreateSection, OpInsertSection:
		err = scanIfAny(tx.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", outbox.FieldStr(op, "project")), &ws)
	case OpRenameSection:
		err = scanIfAny(tx.QueryRowContext(ctx, "SELECT p.workspace_gid FROM sections s JOIN projects p ON p.gid = s.project_gid WHERE s.gid = ?", op.TaskGID), &ws)
	case OpUpdateTag, OpMoveMySection, OpCreateEnumOption:
		ws = outbox.FieldStr(op, "workspace")
	}
	return ws, err
}

// isObjectKind reports whether entry kind k changes a thing that is not a task (stage 4b).
func isObjectKind(k Kind) bool {
	switch k {
	case OpUpdateProject, OpUpdateTag, OpRenameSection, OpInsertSection, OpUpdateBrief, OpUpdateTimeEntry,
		OpMoveMySection, outbox.KindGitHubSetField, OpCreateSection, OpCreateStatus, OpAddTimeEntry,
		OpCreateEnumOption, outbox.KindGitHubCreateDraft, outbox.KindGitHubCreateIssue, outbox.KindGitHubAddComment:
		return true
	}
	return false
}

// onePosition makes a section's entry op hold at most one position: before or after set
// (upd) puts the other away, and one set empty is put away (a section created at the end).
// It returns upd, drop and touched as they become.
func onePosition(op Op, upd map[string]any, drop, touched []string) (map[string]any, []string, []string) {
	away := func(k string) {
		delete(upd, k)
		touched = slices.DeleteFunc(touched, func(t string) bool { return t == k })
		if outbox.FieldStr(op, k) != "" {
			if !slices.Contains(drop, k) {
				drop = append(drop, k)
			}
			touched = append(touched, k)
		}
	}
	b, _ := upd["before"].(string)
	if a, _ := upd["after"].(string); b != "" && a != "" {
		return upd, drop, touched // (both: refused when checked)
	}
	for _, pair := range [][2]string{{"before", "after"}, {"after", "before"}} {
		v, set := upd[pair[0]]
		s, ok := v.(string)
		switch {
		case !set || !ok: // (another type: refused when checked)
		case s == "":
			away(pair[0])
		default:
			away(pair[1])
		}
	}
	return upd, drop, touched
}

// checkObjectFieldTx checks payload key k (value v, its text s) of entry next (op changed)
// of a thing that is not a task, writing in names the names it shows of it; handled: k is
// one of those (else checkEntryTx checks it).
func checkObjectFieldTx(ctx context.Context, tx *sql.Tx, a editedApproval, ws string, op Op, next *Op, k string,
	v any, names map[string]any) (bool, error) {
	s, _ := v.(string)
	sectionKind := op.Kind == OpCreateSection || op.Kind == OpInsertSection
	gh := op.Kind == outbox.KindGitHubCreateDraft || op.Kind == outbox.KindGitHubCreateIssue
	switch {
	case op.Kind == OpUpdateProject && (k == "start_on" || k == "due_on"):
		if v == nil {
			return true, nil
		}
		return true, project.ValidateFields(map[string]any{k: v})
	case k == "owner":
		if s == "" {
			return true, nil
		}
		_, err := checkPersonTx(ctx, tx, ws, s)
		return true, err
	case op.Kind == OpMoveMySection && k == "section":
		var name string
		err := tx.QueryRowContext(ctx, "SELECT name FROM my_task_sections WHERE gid = ? AND (?2 = '' OR workspace_gid = ?2)", s, ws).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return true, editErr(tEditNoMySection, s)
		}
		names["section_name"] = name
		return true, err
	case sectionKind && (k == "before" || k == "after"):
		if s == "" {
			return true, nil
		}
		other := "after"
		if k == "after" {
			other = "before"
		}
		if outbox.FieldStr(*next, other) != "" {
			return true, editErr(tEditBothPos)
		}
		if s == op.TaskGID {
			return true, editErr(tEditSelf)
		}
		proj, _, err := sectionOfTx(ctx, tx, s)
		if err != nil {
			return true, err
		}
		if proj == "" || proj != outbox.FieldStr(*next, "project") {
			return true, editErr(tEditNoSection, s)
		}
		if gid.IsLocal(s) {
			return true, localOfOthersTx(ctx, tx, a, s)
		}
		return true, nil
	case k == "status_type":
		if !project.IsStatusType(s) {
			return true, editErr(tEditBadChoice, k, s)
		}
		return true, nil
	case k == "color":
		var err error
		if op.Kind == OpUpdateTag {
			_, err = tag.NormalizeColor(s)
		} else {
			_, err = project.NormalizeColor(s)
		}
		if err != nil {
			return true, editErr(tEditBadChoice, k, s)
		}
		return true, nil
	case k == "name" && (sectionKind || op.Kind == OpRenameSection || op.Kind == OpUpdateTag || op.Kind == OpCreateEnumOption):
		return true, desk.CheckSectionName(strings.TrimSpace(s))
	case k == "duration_minutes":
		if n := intValue(v); n <= 0 || n > timetrack.MaxMinutes {
			return true, editErr(tEditBadChoice, k, strconv.Itoa(n))
		}
		return true, nil
	case k == "entered_on":
		if _, err := time.Parse(time.DateOnly, s); err != nil {
			return true, editErr(tEditBadChoice, k, s)
		}
		return true, nil
	case gh && k == "repo":
		return true, checkGitHubRepoTx(ctx, tx, s)
	case gh && k == "title":
		if err := outbox.CheckGitHubTitle(s); err != nil || s != outbox.GitHubTitle(outbox.StripGitHubMarkers(s)) {
			return true, editErr(tEditBadChoice, k, s)
		}
		names["item_name"] = s
		return true, nil
	case gh && k == "body":
		marker := outbox.FieldStr(op, "marker")
		body, err := outbox.GitHubMarkedBody(outbox.GitHubEditableBody(s, marker), marker)
		if err != nil {
			return true, err
		}
		names["body"] = body
		return true, nil
	case op.Kind == outbox.KindGitHubAddComment && k == "body":
		marker := outbox.FieldStr(op, "marker")
		body, err := outbox.GitHubCommentEdited(s, marker)
		if err != nil {
			return true, err
		}
		names["body"] = body
		return true, nil
	case op.Kind == outbox.KindGitHubSetField && k == "value":
		val, display, err := checkGitHubValueTx(ctx, tx, *next)
		if err != nil {
			return true, err
		}
		names["value"], names["display"] = val, display
		return true, nil
	}
	return false, nil
}

// checkGitHubValueTx checks the value of github.set_field entry next against its project's
// definition (its type, an option or an iteration it has), and gives it with its text.
func checkGitHubValueTx(ctx context.Context, tx *sql.Tx, next Op) (any, string, error) {
	p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](next)
	f, ok, err := githubFieldDefTx(ctx, tx, p.Project, p.Field)
	if err != nil {
		return nil, "", err
	}
	if !ok || f.Type != p.Type {
		return nil, "", editErr(tEditNoGHFld, p.FieldName)
	}
	v := p.Value
	if v == nil {
		return nil, "", nil
	}
	bad := func() (any, string, error) { return nil, "", editErr(tEditBadChoice, p.FieldName, approvalText(v)) }
	switch f.Type {
	case ghmodel.FieldSingleSelect:
		s, _ := v.(string)
		if i := slices.IndexFunc(f.Options, func(o ghmodel.FieldOption) bool { return o.ID == s }); i >= 0 {
			return s, f.Options[i].Name, nil
		}
	case ghmodel.FieldIteration:
		s, _ := v.(string)
		if i := slices.IndexFunc(f.Iterations, func(it ghmodel.Iteration) bool { return it.ID == s }); i >= 0 {
			return s, f.Iterations[i].Title, nil
		}
	case ghmodel.FieldDate:
		if s, _ := v.(string); s != "" {
			if _, err := time.Parse(time.DateOnly, s); err == nil {
				return s, s, nil
			}
		}
	case ghmodel.FieldNumber:
		if n, ok := v.(float64); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n, strconv.FormatFloat(n, 'f', -1, 64), nil
		}
	case ghmodel.FieldText:
		if s, ok := v.(string); ok {
			if err := outbox.CheckGitHubText(s); err != nil {
				return nil, "", err
			}
			return s, s, nil
		}
	}
	return bad()
}

// approvalText is v as a short text (for an error).
func approvalText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// beforeValue is the value field k of the thing entry op of a changes had before op (op
// does not change k: it is added): the base of the first entry of a after op that changes
// k of the same thing (what was before it is what was before op), else cur, the cache's
// now (design-fields.md 6.2; nothing queued later outside a changes k: stackedLaterTx).
func beforeValue(a editedApproval, op Op, k string, cur any) any {
	for _, l := range a.ops {
		if l.ApprovalSeq <= op.ApprovalSeq || l.Kind != op.Kind || l.TaskGID != op.TaskGID {
			continue
		}
		if _, ok := outbox.Field(l, k); ok {
			if v, ok := l.Base[k]; ok {
				return v
			}
			return cur
		}
	}
	return cur
}

// objectFieldsTx are the cache's values of the fields an update of project or tag g changes.
func objectFieldsTx(ctx context.Context, tx *sql.Tx, k Kind, g string) (map[string]any, error) {
	if k == OpUpdateProject {
		return currentProjectFields(ctx, tx, g)
	}
	var name, color string
	err := tx.QueryRowContext(ctx, "SELECT name, color FROM tags WHERE gid = ?", g).Scan(&name, &color)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return map[string]any{"name": name, "color": color}, err
}

// refreshObjectTx makes the cache show entry next instead of op of approval a (fields
// touched) for a thing that is not a task: what op did undone and its kind's entries
// applied again (next among them: its payload is written first), or the thing next creates
// written again. A field added gets its base (beforeValue), one removed loses it.
func refreshObjectTx(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	g := op.TaskGID
	switch op.Kind {
	case OpUpdateProject, OpUpdateTag:
		cur, err := objectFieldsTx(ctx, tx, op.Kind, g)
		if err != nil {
			return err
		}
		for _, k := range touched {
			if _, holds := outbox.Field(*next, k); !holds {
				delete(next.Base, k)
			} else if _, ok := next.Base[k]; !ok {
				next.Base[k] = beforeValue(a, op, k, cur[k])
			}
		}
	case OpCreateSection:
		if _, err := tx.ExecContext(ctx, "UPDATE sections SET name = ? WHERE gid = ?", outbox.FieldStr(*next, "name"), g); err != nil {
			return err
		}
		return reapplyObjectTx(ctx, tx, *next)
	case OpCreateStatus:
		p, _ := outbox.BestEffortPayload[outbox.CreateStatus](*next)
		_, err := tx.ExecContext(ctx, "UPDATE status_updates SET status_type = ?, title = ?, text = ?, html_text = ? WHERE gid = ?",
			p.StatusType, p.Title, p.Text, p.HTMLText, p.Status)
		return err
	case OpAddTimeEntry:
		p, _ := outbox.BestEffortPayload[outbox.TimeEntry](*next)
		if _, err := tx.ExecContext(ctx, "UPDATE time_entries SET duration_minutes = ?, entered_on = ? WHERE gid = ?",
			p.DurationMinutes, p.EnteredOn, p.Entry); err != nil {
			return err
		}
		return reapplyObjectTx(ctx, tx, *next)
	case OpCreateEnumOption:
		return renameLocalOptionTx(ctx, tx, outbox.FieldStr(*next, "field"), g, outbox.FieldStr(*next, "name"))
	case outbox.KindGitHubCreateDraft, outbox.KindGitHubCreateIssue:
		p, _ := outbox.BestEffortPayload[outbox.GitHubCreate](*next)
		return setGitHubItemTitleTx(ctx, tx, g, p.Title, p.Repo)
	}
	if undo, ok := undoers[op.Kind]; ok {
		if err := undo(ctx, tx, &op); err != nil {
			return err
		}
	}
	return reapplyObjectTx(ctx, tx, *next)
}

// reapplyObjectTx applies again the entries of op's kind on its thing (op's among them).
func reapplyObjectTx(ctx context.Context, tx *sql.Tx, op Op) error {
	switch op.Kind {
	case OpUpdateProject:
		return reapplyProjectUpdates(ctx, tx)
	case OpUpdateTag:
		return reapplyTagEdits(ctx, tx, op.TaskGID)
	case OpRenameSection:
		return reapplySectionRenames(ctx, tx)
	case OpCreateSection, OpInsertSection:
		return reapplySectionOps(ctx, tx, outbox.FieldStr(op, "project"))
	case OpUpdateBrief:
		return reapplyBriefEdits(ctx, tx, op.TaskGID)
	case OpAddTimeEntry, OpUpdateTimeEntry:
		return reapplyTimeEntryOps(ctx, tx, op.TaskGID)
	case OpMoveMySection:
		return reapplyMySectionMoves(ctx, tx, op.TaskGID)
	case outbox.KindGitHubSetField:
		return reapplyGitHubFieldOps(ctx, tx, op.TaskGID)
	}
	return nil
}

// reapplyMySectionMoves shows again the My Tasks sections task g's entries not sent move
// it to (the newest last).
func reapplyMySectionMoves(ctx context.Context, tx *sql.Tx, g string) error {
	ops, err := opsWhere(ctx, tx, nil, "kind = ? AND task_gid = ? AND state NOT IN (?, ?)", OpMoveMySection, g, OpFailed, outbox.StateSent)
	if err != nil {
		return err
	}
	slices.SortStableFunc(ops, func(x, y Op) int { return int(x.ID - y.ID) })
	for _, op := range ops {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ?", outbox.FieldStr(op, "section"), g); err != nil {
			return err
		}
	}
	return nil
}

// renameLocalOptionTx names option local of field name (the field's options as cached).
func renameLocalOptionTx(ctx context.Context, tx *sql.Tx, field, local, name string) error {
	d, err := getFieldDef(ctx, tx, field)
	if errors.Is(err, ErrNotFound) || err == nil && !d.OptionsKnown {
		return nil
	}
	if err != nil {
		return err
	}
	opts := slices.Clone(d.Options)
	for i := range opts {
		if opts[i].GID == local {
			opts[i].Name = name
		}
	}
	return writeFieldOptions(ctx, tx, field, opts)
}

// checkProjectDatesTx checks the dates of update_project entry next (start ≦ due), the
// cache's for those it does not set (for one entry op set and next no longer does, the
// value before op: the cache still has op's).
func checkProjectDatesTx(ctx context.Context, tx *sql.Tx, op, next Op, touched []string) error {
	if next.Kind != OpUpdateProject || !slices.ContainsFunc(touched, func(k string) bool { return k == "start_on" || k == "due_on" }) {
		return nil
	}
	cur, err := currentProjectFields(ctx, tx, next.TaskGID)
	if err != nil {
		return err
	}
	date := func(k string) string {
		if v, ok := outbox.Field(next, k); ok {
			s, _ := v.(string)
			return s
		}
		if _, had := outbox.Field(op, k); had {
			s, _ := op.Base[k].(string)
			return s
		}
		s, _ := cur[k].(string)
		return s
	}
	return project.CheckDates(date("start_on"), date("due_on"))
}
