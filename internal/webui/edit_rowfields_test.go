package webui

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The fields the page asks of an entry a person adds are fields of its kind: another one is
// refused, and the entry could not be added at all.
func TestRowFieldsAreFieldsOfTheKind(t *testing.T) {
	for _, k := range approval.RowKinds {
		if len(rowFields[k]) == 0 {
			t.Errorf("%s: nothing asked", k)
		}
		for _, f := range rowFields[k] {
			which := k == outbox.KindSetCustomField && f == "field" // (the custom field set)
			if !which && !approval.HasField(k, f) {
				t.Errorf("%s has no field %q", k, f)
			}
		}
	}
}
