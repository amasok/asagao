package readmodel

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
)

var allPlanFeatures = []string{
	plan.Sections, plan.Tags, plan.MySection, plan.Search, plan.Typeahead, plan.CustomID, plan.TimeTracking,
	plan.Goals, plan.Portfolios, plan.CustomFields, plan.ProjectBrief, plan.StartOn, plan.CustomTypes,
	plan.TaskTemplates, plan.ProjectTemplates,
}

// In English, the shared errors have no Japanese, and errors.Is / As find what they did
// (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	inner := errors.New("boom")
	att := &AttachmentsError{Err: inner}
	errs := []error{
		ErrPushBusy, ErrEnding, ErrAccountChanged, ErrLoginReplaced, ErrUnsentChanges, ErrOffline, ErrNotSettled,
		ErrRemoteSearchUnavailable, ErrCustomIDUnavailable, ErrOpSending, ErrFieldConfirm,
		ErrDeskPlaceChanged, ErrDeskMoveWhole, ErrDeskMaybeInAsana, ErrDeskSentTaken,
		ErrDeskMaybeOnGitHub, ErrGitHubProjectNotKept,
		ErrPullLinkLimit, ErrPullUnlinkedInTUI, ErrPullLinkedInTUI,
		&AgentSendLimitError{Next: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)},
		&TemplatePlanError{Feature: plan.TaskTemplates, Err: inner},
		att,
	}
	for _, f := range allPlanFeatures {
		errs = append(errs, &PlanUnavailableError{Feature: f})
	}
	for _, err := range errs {
		en := i18n.Message(i18n.En, err)
		if en == "" || i18n.HasJapanese(en) {
			t.Errorf("en: %q", en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("ja: %q", ja)
		}
	}

	if !errors.Is(att, inner) || !strings.HasSuffix(i18n.Message(i18n.En, att), ": boom") {
		t.Errorf("AttachmentsError: %q", i18n.Message(i18n.En, att))
	}
	var tpe *TemplatePlanError
	if !errors.As(error(&TemplatePlanError{Feature: plan.ProjectTemplates, Err: inner}), &tpe) || !errors.Is(tpe, inner) {
		t.Error("TemplatePlanError: As / Is")
	}
	// The sentinels of a plan say the same as a PlanUnavailableError, without being one.
	var pe *PlanUnavailableError
	if errors.As(ErrRemoteSearchUnavailable, &pe) || errors.As(ErrCustomIDUnavailable, &pe) {
		t.Error("a plan sentinel is taken for a *PlanUnavailableError")
	}
	if got, want := ErrCustomIDUnavailable.Error(), (&PlanUnavailableError{Feature: plan.CustomID}).Error(); got != want {
		t.Errorf("ErrCustomIDUnavailable = %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.En, ErrOffline), "this can only be done online"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := ErrOffline.Error(), "オンラインのときだけできる操作です"; got != want { // (Default is Ja in tests)
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// In English, the display text the entry points show has no Japanese, whatever it says.
func TestDisplayTextInEnglish(t *testing.T) {
	var texts []string
	for _, s := range []string{"comment_added", "assigned", "unassigned", "marked_complete", "marked_incomplete",
		"due_today", "liked", "follower_added", "added_to_project", "mentioned", "attachment_added", "section_changed"} {
		texts = append(texts, NotificationLabel(i18n.En, s))
	}
	for _, f := range allPlanFeatures {
		texts = append(texts, PlanUnavailableMessage(i18n.En, f))
	}
	for _, gh := range []bool{false, true} {
		texts = append(texts, GitHubHeldMessage(i18n.En, HeldScope, "", gh))
	}
	texts = append(texts, GitHubHeldMessage(i18n.En, HeldAccount, "", false),
		GitHubHeldMessage(i18n.En, HeldPause, "2026-01-02T03:04:05Z", false))
	for _, st := range []InboxState{{}, {Status: InboxForbidden}, {Status: InboxPayment}, {Status: InboxError, Error: "500"}} {
		texts = append(texts, InboxUnavailableMessage(i18n.En, st, nil), InboxUnavailableMessage(i18n.En, st, []string{"tasks:read"}))
	}
	texts = append(texts, InboxReadOnlyMessage(i18n.En, nil), InboxReadOnlyMessage(i18n.En, []string{"tasks:read"}))
	for _, s := range texts {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("en: %q", s)
		}
	}
	if got := NotificationLabel(i18n.Ja, "comment_added"); got != "コメント" {
		t.Errorf("ja = %q", got)
	}
}

// A confirmed field change dropped because Asana's value changed is found again from its
// stored reason, in whichever language it was written.
func TestConfirmedBeforeChangedEitherLanguage(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		d := Discard{Kind: outbox.KindSetCustomField, Reason: DiscardReasonBeforeChanged(l) + " ..."}
		if !d.ConfirmedBeforeChanged() {
			t.Errorf("%v: not found: %q", l, d.Reason)
		}
		d.Kind = outbox.KindUpdateTask
		if d.ConfirmedBeforeChanged() {
			t.Errorf("%v: update_task taken for one", l)
		}
	}
	if (Discard{Kind: outbox.KindSetCustomField, Reason: "something else"}).ConfirmedBeforeChanged() {
		t.Error("another reason taken for one")
	}
}
