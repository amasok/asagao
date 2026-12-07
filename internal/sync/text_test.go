package sync

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// ambiguousMessage is tAmbiguous as the tests (run in Japanese) find it in last_error.
var ambiguousMessage = tAmbiguous.In(i18n.Ja)

// InboxUnavailableMessage and InboxReadOnlyMessage are readmodel's in Japanese, as the
// tests of the inbox read them.
func InboxUnavailableMessage(st readmodel.InboxState, scopes []string) string {
	return readmodel.InboxUnavailableMessage(i18n.Ja, st, scopes)
}

func InboxReadOnlyMessage(scopes []string) string {
	return readmodel.InboxReadOnlyMessage(i18n.Ja, scopes)
}

// In English, the sync's errors have no Japanese (the names they quote are data), and
// errors.Is still finds what they wrap (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	cause := errors.New("boom")
	tmpl := model.ProjectTemplate{RequestedRoles: []model.Ref{{GID: "1", Name: "Owner"}}}
	_, roleErr := requestedRoles(tmpl, map[string]string{"1": "a", "Owner": "b"})
	_, noRole := requestedRoles(tmpl, map[string]string{"Nobody": "a"})
	_, searchErr := (&Search{}).SearchTasks(context.Background(), " ", nil, 10)
	errs := []error{
		roleErr, noRole, searchErr, errWhoAmI, errNotInAsana, notInAsana("project", "local:1"),
		jobError(&model.Job{Status: model.JobFailed}, tJobFailedTask, tJobNoTask),
		jobError(&model.Job{}, tJobFailedProject, tJobNoProject),
		&sentNotSavedError{err: cause}, fieldWaits{}, fieldWaits{cause: cause},
		&startOnIgnored{start: "2026-01-02"},
		i18n.Errorf(tPlanPrefixed, planWhy(plan.ProjectBrief), cause),
		i18n.Errorf(tMaybeProject, cause), i18n.Errorf(tJobAccepted, cause),
		i18n.Errorf(tCustomID, "X-1", readmodel.ErrNotFound),
	}
	for i, err := range errs {
		if err == nil {
			t.Fatalf("#%d: no error", i)
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
	if !errors.Is(errs[len(errs)-1], readmodel.ErrNotFound) || !errors.Is(errs[len(errs)-2], cause) {
		t.Error("errors.Is does not find what is wrapped")
	}
	if got, want := i18n.Message(i18n.En, roleErr), `the role "Owner" is given two values: a / b`; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}

// What the sync keeps with a change (its last error, why it was dropped) is in the
// language of the moment it is written (design.md 5).
func TestKeptInTheLanguageOfTheMoment(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	cause := errors.New("404")
	start := "2026-01-02"
	kept := []string{
		heldNote(outbox.ErrUnknownKind), heldNote(cause), dependencyGone(outbox.Op{}, outbox.Dependency{}, cause),
		milestoneStartReason(start),
		milestoneDropsStart(outbox.UpdateTask{ResourceSubtype: ptr("milestone")}, &model.Task{StartOn: start}),
		startOnBlocked(outbox.UpdateTask{StartOn: &start}, &model.Task{}),
		(&sentNotSavedError{err: cause}).Error(),
		i18n.Errorf(tAmbiguous).Error(),
	}
	for i, s := range kept {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("#%d: %q", i, s)
		}
	}
	if !strings.Contains(kept[1], "404") {
		t.Errorf("held note = %q", kept[1])
	}
}

func ptr[T any](v T) *T { return &v }
