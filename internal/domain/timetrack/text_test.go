package timetrack

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the errors of a duration have no Japanese, and ErrDuration is still the
// same value (Issue #184). The Japanese units are still read.
func TestErrorsInEnglish(t *testing.T) {
	for _, s := range []string{"x", "0", "25h", "1.01h"} {
		_, err := ParseDuration(s)
		if err == nil {
			t.Fatalf("%q: no error", s)
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("%q: en %q", s, en)
		}
	}
	if _, err := ParseDuration("x"); !errors.Is(err, ErrDuration) {
		t.Errorf("%v is not ErrDuration", err)
	}
	if m, err := ParseDuration("1時間30分"); err != nil || m != 90 {
		t.Errorf("1時間30分 = %d, %v", m, err)
	}
}
