package agentask

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, asking's errors have no Japanese, the durations they say included, and
// errors.Is still finds what they wrap (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	stop := errors.New("stopped")
	errs := []error{
		errNotRegular, errEmpty, i18n.Errorf(tStopped, stop),
		i18n.Errorf(tFolderTimeout, minutes(5*time.Minute)), i18n.Errorf(tCommandTimeout, minutes(30*time.Second)),
		i18n.Errorf(tFolderFull, 200), i18n.Errorf(tUnsupportedOS),
		&failedError{head: i18n.Errorf(tFailedSbx125, "sbx", 125), stderr: "last line"},
		&failedError{head: i18n.Errorf(tFailedSignal, "claude")},
	}
	for i, err := range errs {
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
	if !errors.Is(errs[2], stop) {
		t.Error("errors.Is does not find what is wrapped")
	}
	for d, want := range map[time.Duration]string{time.Minute: "1 minute", 5 * time.Minute: "5 minutes", 30 * time.Second: "30 seconds", 1500 * time.Millisecond: "1.5s"} {
		if got := i18n.Message(i18n.En, minutes(d)); got != want {
			t.Errorf("%v en = %q, want %q", d, got, want)
		}
	}
	if got := i18n.Message(i18n.Ja, minutes(5*time.Minute)); got != "5 分" {
		t.Errorf("ja = %q", got)
	}
	if got, want := i18n.Message(i18n.En, errs[7]), "sbx failed (exit status 125): sbx could not run it (no sandbox, or the like)\nlast line"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}
