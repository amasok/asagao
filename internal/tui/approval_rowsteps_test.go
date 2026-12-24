package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// What is asked of an entry a person adds are fields of its kind: another one is refused,
// and the entry could not be added at all.
func TestRowStepsAreFieldsOfTheKind(t *testing.T) {
	for _, k := range approval.RowKinds {
		steps := rowSteps(k)
		if len(steps) == 0 {
			t.Errorf("%s: nothing asked", k)
		}
		for _, s := range steps {
			which := k == outbox.KindSetCustomField && s.key == "field" // (the custom field set)
			if !which && !approval.HasField(k, s.key) {
				t.Errorf("%s has no field %q", k, s.key)
			}
		}
	}
}
