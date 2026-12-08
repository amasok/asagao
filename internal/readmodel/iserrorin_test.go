package readmodel

import (
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Issue #209: IsErrorIn is ErrorIn's ok, whether err is wrapped in a PlaceError or not.
func TestIsErrorIn(t *testing.T) {
	other := errors.New("other")
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"bare", ErrPushBusy, true},
		{"wrapped", fmt.Errorf("sync: %w", ErrPushBusy), true},
		{"in a place", &PlaceError{Place: gid.PlaceGitHub, Err: fmt.Errorf("x: %w", ErrPushBusy)}, true},
		{"another error", other, false},
		{"another in a place", &PlaceError{Place: gid.PlaceAsana, Err: ErrAccountChanged}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsErrorIn(c.err, ErrPushBusy); got != c.want {
				t.Errorf("IsErrorIn(%v) = %v, want %v", c.err, got, c.want)
			}
			if _, ok := ErrorIn(c.err, ErrPushBusy); ok != c.want {
				t.Errorf("ErrorIn disagrees for %v", c.err)
			}
		})
	}
}
