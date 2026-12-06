package task

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// Task types (resource_subtype) that can be chosen by name, and approval statuses. A task
// of a custom task type (#59) has SubtypeCustom: it is set with the type (CustomType), so
// it is not one of Subtypes.
var (
	Subtypes         = []string{"default_task", "milestone", "approval"}
	ApprovalStatuses = []string{"pending", "approved", "rejected", "changes_requested"}
)

// SubtypeCustom is the resource_subtype of a task of a custom task type.
const SubtypeCustom = "custom"

// SubtypeMilestone is the resource_subtype of a milestone, which has a due date and no
// start date (CheckMilestoneStart).
const SubtypeMilestone = "milestone"

var (
	subtypeTexts = map[string]i18n.Text{"default_task": tSubtypeDefault, "milestone": tSubtypeMilestone,
		"approval": tSubtypeApproval, SubtypeCustom: tSubtypeCustom}
	approvalTexts = map[string]i18n.Text{"pending": tApprovalPending, "approved": tApprovalApproved,
		"rejected": tApprovalRejected, "changes_requested": tApprovalChanges}
)

// SubtypeLabel is the name of a task type (resource_subtype) in l. A custom task type
// has its own name, which is shown instead where it is known.
func SubtypeLabel(l i18n.Lang, s string) string {
	if t, ok := subtypeTexts[s]; ok {
		return t.In(l)
	}
	return s
}

// ApprovalLabel is the name of an approval status in l.
func ApprovalLabel(l i18n.Lang, s string) string {
	if t, ok := approvalTexts[s]; ok {
		return t.In(l)
	}
	return s
}

// ParseSubtype accepts a task type as Asana names it or as SubtypeLabel shows it in
// either language ("default" and "task" mean default_task).
func ParseSubtype(s string) (string, error) {
	return parseChoice(s, Subtypes, SubtypeLabel, map[string]string{"default": "default_task", "task": "default_task", "normal": "default_task"})
}

// ParseApprovalStatus accepts an approval status as Asana names it or as ApprovalLabel
// shows it in either language (also "承認" / "approve" for approved, "reject" for rejected).
func ParseApprovalStatus(s string) (string, error) {
	return parseChoice(s, ApprovalStatuses, ApprovalLabel, map[string]string{"approve": "approved", "承認": "approved",
		"reject": "rejected", "却下する": "rejected", "request_changes": "changes_requested", "修正依頼": "changes_requested"})
}

func parseChoice(s string, values []string, label func(i18n.Lang, string) string, aliases map[string]string) (string, error) {
	s = strings.TrimSpace(s)
	if v, ok := aliases[strings.ToLower(s)]; ok {
		return v, nil
	}
	for _, v := range values {
		if strings.EqualFold(s, v) || s == label(i18n.Ja, v) || strings.EqualFold(s, label(i18n.En, v)) {
			return v, nil
		}
	}
	return "", &ChoiceError{Input: s, values: values, label: label}
}

// ChoiceError is the error for a task type or approval status that cannot be read: it
// lists the values that can, with their names in the language it is written in.
type ChoiceError struct {
	Input  string
	values []string
	label  func(i18n.Lang, string) string
}

func (e *ChoiceError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *ChoiceError) Localize(l i18n.Lang) string {
	labels := make([]string, 0, len(e.values))
	for _, v := range e.values {
		labels = append(labels, tChoiceLabel.F(l, v, e.label(l, v)))
	}
	return tChoiceInvalid.F(l, e.Input, strings.Join(labels, " / "))
}
