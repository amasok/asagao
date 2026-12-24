package mcpserver

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Every kind of a batch's writes says how --allow-write checks it: one that does not is
// refused, though its tool is allowed.
func TestBatchAllowKnowsEveryKind(t *testing.T) {
	for _, op := range app.BatchOps {
		if err := mustAllow(t, op).batchAllow(app.BatchCheck{Op: op}); err != nil {
			t.Errorf("%s, its tool allowed: %v", op, err)
		}
	}
	const other = "delete_task" // a write tool that is no kind of a batch's
	var refused *WriteNotAllowedError
	if err := mustAllow(t, other).batchAllow(app.BatchCheck{Op: other}); !errors.As(err, &refused) {
		t.Errorf("%s: %v, want it refused", other, err)
	}
}
