package task

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// updatable are the task fields a local edit may change (the keys of an update_task
// payload), with whether the value is a bool (the others are strings).
var updatable = map[string]bool{"completed": true, "name": false, "notes": false, "html_notes": false, "due_on": false, "start_on": false, "assignee": false, "liked": true,
	"resource_subtype": false, "approval_status": false, "custom_type": false, "custom_type_status_option": false}

// ValidateFields checks the field changes of a local edit: at least one, each a field
// that can be changed with a value of its type, a name that is not blank, and a task type
// and approval status that can be set.
func ValidateFields(changes map[string]any) error {
	if len(changes) == 0 {
		return i18n.Errorf(tNoChanges)
	}
	for k, v := range changes {
		isBool, ok := updatable[k]
		if !ok {
			return fmt.Errorf("unsupported field %q", k)
		}
		if isBool {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("%s must be bool", k)
			}
		} else if _, ok := v.(string); !ok {
			return fmt.Errorf("%s must be string", k)
		}
	}
	if name, ok := changes["name"].(string); ok && strings.TrimSpace(name) == "" {
		return i18n.Errorf(tEmptyName)
	}
	for _, k := range []string{"start_on", "due_on"} {
		if v, ok := changes[k].(string); ok && v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return i18n.Errorf(tDateFormat, k, v)
			}
		}
	}
	if v, ok := changes["resource_subtype"].(string); ok && !slices.Contains(Subtypes, v) && v != SubtypeCustom {
		return i18n.Errorf(tSubtypeOneOf, strings.Join(append(slices.Clone(Subtypes), SubtypeCustom), " / "), v)
	}
	for _, k := range []string{"custom_type", "custom_type_status_option"} {
		if v, ok := changes[k].(string); ok && strings.TrimSpace(v) == "" {
			return i18n.Errorf(tCustomEmpty, k)
		}
	}
	if v, ok := changes["approval_status"].(string); ok && !slices.Contains(ApprovalStatuses, v) {
		return i18n.Errorf(tApprovalOneOf, strings.Join(ApprovalStatuses, " / "), v)
	}
	return nil
}

// CheckApproval checks that changes may set an approval status: only an approval task has
// one. subtype is the task's type now; a change of type in the same edit counts.
func CheckApproval(subtype string, changes map[string]any) error {
	if _, ok := changes["approval_status"]; !ok {
		return nil
	}
	if v, ok := changes["resource_subtype"].(string); ok {
		subtype = v
	}
	if subtype != "approval" {
		return i18n.Errorf(tNotApprovalTask)
	}
	return nil
}

// ErrMilestoneStart refuses a start date on a milestone: Asana answers it with a 400
// (cannot_set_start_date_on_milestone), on any plan.
// The errors of CheckMilestoneStart wrap it.
var ErrMilestoneStart = i18n.Errorf(tMilestoneStart)

// CheckMilestoneStart refuses changes after which a task is a milestone with a start
// date: one set on a milestone, or a task with a start date made a milestone without
// clearing it. subtype and start are the task's type and start date now; a type "" (not
// known) lets it through, and Asana's answer decides. Only changes that set start_on or
// resource_subtype are checked, so a milestone that has a start date in Asana can still
// be edited otherwise, and its start date cleared. (A task with a start date made a
// milestone: Asana answers 200 and drops the start date without a word, measured on the
// real Asana, #62. Refused here so that it is not lost.)
func CheckMilestoneStart(subtype, start string, changes map[string]any) error {
	newStart, setsStart := changes["start_on"].(string)
	newType, setsType := changes["resource_subtype"].(string)
	if !setsStart && !setsType {
		return nil
	}
	if setsStart {
		start = newStart
	}
	if setsType {
		subtype = newType
	}
	switch {
	case subtype != SubtypeMilestone || start == "":
		return nil
	case setsStart:
		return i18n.Errorf(tMilestoneSetStart, ErrMilestoneStart)
	}
	return i18n.Errorf(tMilestoneHasStart, ErrMilestoneStart, start)
}

// CustomTypeChange is a change of a task's custom task type (#59), as CheckCustomType
// sees it: the type and status the task will have.
type CustomTypeChange struct {
	Subtype, Type, Status string
}

// CheckCustomType checks the custom task type fields of changes and says what the task's
// type and status will be. subtype, typ and status are the task's now. A custom type is set
// together with resource_subtype "custom" (or on a task that is custom already), and
// resource_subtype "custom" needs a type. statusOf returns the type of a status ("" if it
// is not known), so that a status of another type is refused. A status is not checked when
// changes do not set one.
func CheckCustomType(subtype, typ, status string, changes map[string]any, statusOf func(string) string) (CustomTypeChange, error) {
	c := CustomTypeChange{Subtype: subtype, Type: typ, Status: status}
	if v, ok := changes["resource_subtype"].(string); ok {
		c.Subtype = v
	}
	newType, setsType := changes["custom_type"].(string)
	newStatus, setsStatus := changes["custom_type_status_option"].(string)
	if c.Subtype != SubtypeCustom {
		if setsType || setsStatus {
			return c, i18n.Errorf(tNotCustomType)
		}
		c.Type, c.Status = "", ""
		return c, nil
	}
	if setsType {
		if newType != c.Type {
			c.Status = "" // the old type's status does not go with the new type
		}
		c.Type = newType
	}
	if c.Type == "" {
		return c, i18n.Errorf(tCustomTypeNeeded)
	}
	if setsStatus {
		if of := statusOf(newStatus); of != c.Type {
			return c, i18n.Errorf(tStatusOtherType, newStatus)
		}
		c.Status = newStatus
	}
	return c, nil
}

// TouchesCustomType reports whether changes set a custom task type or its status.
func TouchesCustomType(changes map[string]any) bool {
	_, typ := changes["custom_type"]
	_, status := changes["custom_type_status_option"]
	return typ || status || changes["resource_subtype"] == SubtypeCustom
}

// CheckDates checks a task's dates after an edit (Asana's rules): a start date needs a due
// date, and does not come after it. startOn and dueOn are YYYY-MM-DD or ""; dueOn is the
// day of the due date, also when the task is due at a time. dueCleared says that the edit
// removes the due date, so the message can say what to do instead.
func CheckDates(startOn, dueOn string, dueCleared bool) error {
	switch {
	case startOn == "":
		return nil
	case dueOn == "" && dueCleared:
		return i18n.Errorf(tDueNeededByStart, startOn)
	case dueOn == "":
		return i18n.Errorf(tStartNeedsDue)
	case startOn > dueOn:
		return i18n.Errorf(tStartAfterDue, startOn, dueOn)
	}
	return nil
}
