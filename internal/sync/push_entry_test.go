package sync

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Every answer of reconcile (an error or not, with each match) has one meaning, and only
// "not there" without an error sends the entry again (Issue #387).
func TestLookOf(t *testing.T) {
	status := func(n int) error { return fmt.Errorf("wrapped: %w", &model.Error{Status: n}) }
	matches := []match{notFound, matched, ambiguous, tooEarly, match(99)}
	same := func(k lookKind) []lookKind { return []lookKind{k, k, k, k, k} }
	for _, tc := range []struct {
		name string
		err  error
		want []lookKind // for each of matches
	}{
		{"no error", nil, []lookKind{lookMissing, lookFound, lookAmbiguous, lookTooEarly, lookAmbiguous}},
		{"no start date", &startOnIgnored{start: "2026-12-30"}, []lookKind{lookUnknown, lookFoundPart, lookUnknown, lookUnknown, lookUnknown}},
		{"404", status(404), same(lookGone)},
		{"401", status(401), same(lookLoggedOut)},
		{"400", status(400), same(lookRefused)},
		{"402", status(402), same(lookRefused)},
		{"403", status(403), same(lookRefused)},
		{"429", status(429), same(lookUnknown)},
		{"500", status(500), same(lookUnknown)},
		{"cancelled", context.Canceled, same(lookUnknown)},
		{"the store", errors.New("disk full"), same(lookUnknown)},
	} {
		for i, m := range matches {
			got := lookOf(followUp, m, tc.err)
			if got.kind != tc.want[i] || got.out != followUp || got.err != tc.err {
				t.Errorf("%s, match %d: %+v, want kind %d", tc.name, m, got, tc.want[i])
			}
		}
	}
	if (lookResult{}).kind != lookAmbiguous {
		t.Error("the zero lookResult is not the one left to the user")
	}
}
