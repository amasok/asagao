package app

import (
	"context"
	"strconv"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What an approval's screens show of a create that sends a local-only task (Issue #296,
// openspec/changes/archive/2026-12-18-desk-assignee design-tui.md 7.6): its own assignee, which is not sent,
// and its prerequisites, those this approval makes Asana dependencies and those that stay
// on the desk. Shown only: none of it is a value the approval writes or edits.

// maxApprovalDepName is how many characters of a prerequisite's name the screens show.
const maxApprovalDepName = 80

// LocalSources are the local-only tasks the creates of ops send, by their placeholder.
// Nil when there is none or they cannot be read (the screens show the rest).
func (a *Approvals) LocalSources(ctx context.Context, ops []outbox.Op) map[string]readmodel.DeskSendSource {
	if a == nil || a.Store == nil {
		return nil
	}
	var ps []string
	for _, op := range ops {
		if op.Kind == outbox.KindCreateTask && gid.IsLocal(op.TaskGID) {
			ps = append(ps, op.TaskGID)
		}
	}
	if len(ps) == 0 {
		return nil
	}
	src, err := a.Store.DeskSendSources(ctx, ps)
	if err != nil || len(src) == 0 {
		return nil
	}
	return src
}

// LocalViews are ApprovalLocalOf of the entries of sc, by the placeholder each creates
// (nil when none says anything).
func (a *Approvals) LocalViews(ctx context.Context, sc readmodel.ApprovalScreen) map[string]*readmodel.ApprovalLocalView {
	ops := make([]outbox.Op, len(sc.Entries))
	for i, e := range sc.Entries {
		ops[i] = e.Op
	}
	src := a.LocalSources(ctx, ops)
	if src == nil {
		return nil
	}
	out := map[string]*readmodel.ApprovalLocalView{}
	for i, op := range ops {
		if v := ApprovalLocalOf(ops, i, src); v != nil {
			out[op.TaskGID] = v
		}
	}
	return out
}

// ApprovalLocalOf is what the create ops[i] of a local-only task (one of src) does with
// its own assignee and prerequisites: nil for another entry, or one that leaves nothing
// to say. A prerequisite created by an entry of ops is named by that entry (its seq and
// the name it creates), another by the name the entry recorded, or its gid; on one line,
// visible, 80 characters at most.
func ApprovalLocalOf(ops []outbox.Op, i int, src map[string]readmodel.DeskSendSource) *readmodel.ApprovalLocalView {
	if i < 0 || i >= len(ops) || ops[i].Kind != outbox.KindCreateTask {
		return nil
	}
	p := ops[i].TaskGID
	s, ok := src[p]
	if !ok || p == "" {
		return nil
	}
	var v readmodel.ApprovalLocalView
	if s.Assignee == desk.AssigneeMe || s.Assignee == desk.AssigneeAgent {
		// (the writer's name, as an MCP client gave it: cut like a prerequisite's)
		v.Assignee, v.AssigneeBy = s.Assignee, cutName(desk.OneLine(termsafe.String(s.AssigneeBy)), maxApprovalDepName)
	}
	sentHere := 0 // the prerequisites this approval creates along with it
	for _, op := range ops {
		if op.Kind != outbox.KindAddDependency || op.TaskGID != p {
			continue
		}
		d, _ := outbox.BestEffortPayload[outbox.Dependency](op)
		dep := readmodel.ApprovalLocalDep{Name: d.DependencyName}
		if dep.Name == "" {
			dep.Name = d.Dependency
		}
		for j, c := range ops {
			if c.Kind == outbox.KindCreateTask && c.TaskGID == d.Dependency && d.Dependency != "" {
				sentHere++
				dep.Seq = c.ApprovalSeq
				if dep.Seq == 0 {
					dep.Seq = j + 1
				}
				if n, ok := c.Payload["name"].(string); ok && n != "" {
					dep.Name = n
				} else if c.TaskName != "" {
					dep.Name = c.TaskName
				}
				break
			}
		}
		dep.Name = cutName(desk.OneLine(termsafe.String(dep.Name)), maxApprovalDepName)
		v.DependenciesSent = append(v.DependenciesSent, dep)
	}
	// the rest stay on the desk: those not sent, sent before (design-send.md 6.2) or
	// being sent by another approval, as the send's dry run counts them
	v.DependenciesKept = max(s.Deps-sentHere, 0)
	if v.Assignee == "" && len(v.DependenciesSent) == 0 && v.DependenciesKept == 0 {
		return nil
	}
	return &v
}

// cutName is s cut to n characters, with … when it was longer.
func cutName(s string, n int) string {
	if c := cutRunes(s, n); c != s {
		return c + "…"
	}
	return s
}

// ApprovalLocalItems are v's lines, in l: "担当: @自分 (Asana には送りません)" (@AI,
// @自分←AI when an agent set it), "前提: → [2] テストを足す" for each prerequisite sent, and
// "前提 (上げずに残す): 2". Nil for nil.
func ApprovalLocalItems(l i18n.Lang, v *readmodel.ApprovalLocalView) []ApprovalItem {
	if v == nil {
		return nil
	}
	var out []ApprovalItem
	switch v.Assignee {
	case desk.AssigneeMe:
		who := tApvLocalMe.In(l)
		if desk.IsAI(v.AssigneeBy) {
			who = tApvLocalMeAI.In(l)
		}
		out = append(out, ApprovalItem{Name: tApvLocalAssignee.In(l), Value: tApvLocalNotSent.F(l, who)})
	case desk.AssigneeAgent:
		out = append(out, ApprovalItem{Name: tApvLocalAssignee.In(l), Value: tApvLocalNotSent.F(l, tApvLocalAgent.In(l))})
	}
	for _, d := range v.DependenciesSent {
		value := "→ " + d.Name
		if d.Seq > 0 {
			value = "→ [" + strconv.Itoa(d.Seq) + "] " + d.Name
		}
		out = append(out, ApprovalItem{Name: tApvLocalDeps.In(l), Value: value})
	}
	if v.DependenciesKept > 0 {
		out = append(out, ApprovalItem{Name: tApvLocalDepsKept.In(l), Value: strconv.Itoa(v.DependenciesKept)})
	}
	return out
}
