package task

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the errors of the task rules and the names of the types and statuses have
// no Japanese, and errors.Is / As still find what they wrap (Issue #184).
func TestTextsInEnglish(t *testing.T) {
	var errs []error
	errs = append(errs,
		ValidateFields(nil),
		ValidateFields(map[string]any{"name": " "}),
		ValidateFields(map[string]any{"due_on": "12/24"}),
		ValidateFields(map[string]any{"resource_subtype": "bug"}),
		ValidateFields(map[string]any{"custom_type": ""}),
		ValidateFields(map[string]any{"approval_status": "maybe"}),
		CheckApproval("default_task", map[string]any{"approval_status": "approved"}),
		CheckDates("2026-12-02", "", true),
		CheckDates("2026-12-02", "", false),
		CheckDates("2026-12-02", "2026-12-01", false),
	)
	_, err := CheckCustomType("default_task", "", "", map[string]any{"custom_type": "A"}, nil)
	errs = append(errs, err)
	_, err = CheckCustomType("custom", "", "", map[string]any{}, nil)
	errs = append(errs, err)
	_, err = CheckCustomType("custom", "A", "", map[string]any{"custom_type_status_option": "b1"}, func(string) string { return "B" })
	errs = append(errs, err)
	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("en: %q", en)
		}
		if ja := i18n.Message(i18n.Ja, err); ja != err.Error() {
			t.Errorf("ja %q, Error() %q", ja, err.Error())
		}
	}

	for _, err := range []error{
		CheckMilestoneStart("milestone", "", map[string]any{"start_on": "2026-12-01"}),
		CheckMilestoneStart("default_task", "2026-12-01", map[string]any{"resource_subtype": "milestone"}),
	} {
		if !errors.Is(err, ErrMilestoneStart) {
			t.Errorf("%v does not wrap ErrMilestoneStart", err)
		}
		en := i18n.Message(i18n.En, err)
		if i18n.HasJapanese(en) || !strings.Contains(en, "a milestone cannot have a start date") {
			t.Errorf("en: %q", en)
		}
	}
}

func TestKindNamesInEnglish(t *testing.T) {
	for _, v := range append(append([]string{}, Subtypes...), SubtypeCustom) {
		if l := SubtypeLabel(i18n.En, v); l == "" || i18n.HasJapanese(l) {
			t.Errorf("subtype %s: %q", v, l)
		}
	}
	for _, v := range ApprovalStatuses {
		if l := ApprovalLabel(i18n.En, v); l == "" || i18n.HasJapanese(l) {
			t.Errorf("approval %s: %q", v, l)
		}
	}
	// the names are read in either language
	for in, want := range map[string]string{"Milestone": "milestone", "マイルストーン": "milestone", "approval": "approval"} {
		if got, err := ParseSubtype(in); err != nil || got != want {
			t.Errorf("ParseSubtype(%q) = %q, %v", in, got, err)
		}
	}
	for in, want := range map[string]string{"Changes requested": "changes_requested", "要修正": "changes_requested", "却下する": "rejected"} {
		if got, err := ParseApprovalStatus(in); err != nil || got != want {
			t.Errorf("ParseApprovalStatus(%q) = %q, %v", in, got, err)
		}
	}
	_, err := ParseSubtype("bug")
	var ce *ChoiceError
	if !errors.As(err, &ce) || ce.Input != "bug" {
		t.Fatalf("%v", err)
	}
	if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) || !strings.Contains(en, "milestone (Milestone)") {
		t.Errorf("en: %q", en)
	}
	if ja := i18n.Message(i18n.Ja, err); !strings.Contains(ja, "milestone（マイルストーン）") {
		t.Errorf("ja: %q", ja)
	}
}
