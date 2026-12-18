package format

import (
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// A local-only task's own assignee (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md
// 5.4): the CLI's text lists put it after the name ("@自分", "@AI"); task show says who
// decided it and when.

var (
	tAssigneeMeBadge    = i18n.New("@自分", "@me")
	tAssigneeAgentBadge = i18n.New("@AI", "@AI")
	tAssigneeMe         = i18n.New("自分", "me")
	tAssigneeAgent      = i18n.New("AI", "AI")
	tAssigneeDecided    = i18n.New("%s（%s が %s に決めた）", "%s (decided by %s at %s)")
)

// maxAssigneeBy is how many characters of who decided an assignee are shown.
const maxAssigneeBy = 40

// LocalAssigneeBadge is the mark of a local-only task's assignee in a text list: "@自分",
// "@AI", or "" (not decided, or not a local-only task).
func LocalAssigneeBadge(l i18n.Lang, t readmodel.TaskSummary) string {
	switch t.LocalAssignee {
	case desk.AssigneeMe:
		return tAssigneeMeBadge.In(l)
	case desk.AssigneeAgent:
		return tAssigneeAgentBadge.In(l)
	}
	return ""
}

// LocalAssigneeLine is a local-only task's assignee as task show says it: who, and who
// decided it when (the writer as its signature names it, at most 40 characters, on one
// line without terminal control characters). "" when not decided.
func LocalAssigneeLine(l i18n.Lang, t readmodel.TaskSummary, loc *time.Location) string {
	var who string
	switch t.LocalAssignee {
	case desk.AssigneeMe:
		who = tAssigneeMe.In(l)
	case desk.AssigneeAgent:
		who = tAssigneeAgent.In(l)
	default:
		return ""
	}
	if t.LocalAssigneeBy == "" {
		return who
	}
	by := desk.OneLine(termsafe.String(desk.SignatureName(t.LocalAssigneeBy)))
	if r := []rune(by); len(r) > maxAssigneeBy {
		by = string(r[:maxAssigneeBy])
	}
	at := desk.OneLine(termsafe.String(t.LocalAssigneeAt))
	if v, err := time.Parse(time.RFC3339Nano, t.LocalAssigneeAt); err == nil {
		at = v.In(loc).Format("2006-01-02 15:04")
	} else if r := []rune(at); len(r) > maxAssigneeBy {
		at = string(r[:maxAssigneeBy])
	}
	return tAssigneeDecided.F(l, who, by, at)
}
