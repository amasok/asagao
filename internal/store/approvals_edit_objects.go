package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

// The entries of things that are not tasks a person changes (Issue #294 段 4b, openspec/
// changes/approval-edit-batch design-fields.md 2・3 章): a project's fields and brief, a
// status update, a section, a tag, an option of a field, a section of My Tasks, time, and
// GitHub's fields and sends. How each kind is checked and shown is its editor's
// (entry_editors.go), registered where it is queued; here is what they share, and what is
// checked of more than one field.

var (
	tEditNoMySection = i18n.New("マイタスクのセクション %s はありません", "My Tasks has no section %s")
	tEditGitHubLogin = i18n.New("GitHub のログインが変わったため、この行は書き換えられません (外すことはできます)",
		"GitHub's login changed: this entry cannot be changed (it can be taken out)")
	tEditNoRepo  = i18n.New("リポジトリ %s はキャッシュにありません", "repository %s is not in the cache")
	tEditNoGHFld = i18n.New("GitHub のフィールド %s はキャッシュのプロジェクトにありません", "GitHub's field %s is not in the cached project")
	tEditBothPos = i18n.New("前と後の両方は指定できません", "before and after cannot both be given")
	tEditNeedPos = i18n.New("セクションを移す先 (前か後) を 1 つ選んでください", "choose where the section goes (before or after one)")
)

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
