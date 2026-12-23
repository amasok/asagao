package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// AddLastSkipped against itself and against a newer sync being recorded (Issue #339).
func TestLastSkippedConcurrent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	must(t, s.SetLastSyncAt(ctx, at, nil))
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sk := []readmodel.SkippedProject{{GID: fmt.Sprint(i % 10), Status: 403, Reason: readmodel.SkipForbidden}}
			if err := s.AddLastSkipped(ctx, sk); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	st, err := s.Stats(ctx)
	must(t, err)
	if len(st.Skipped) != 10 {
		t.Errorf("skipped %d, want each of 10 once: %+v", len(st.Skipped), st.Skipped)
	}
	// the last sync's list is not known: a part of it would look like all
	must(t, s.SetSyncState(ctx, "last_skipped", ""))
	must(t, s.AddLastSkipped(ctx, []readmodel.SkippedProject{{GID: "1", Status: 403}}))
	if st, err := s.Stats(ctx); err != nil || st.Skipped != nil {
		t.Errorf("made a list of a part: %+v %v", st.Skipped, err)
	}
	// JSON of the right time but with null or another shape
	for v, known := range map[string]bool{
		`{"at":"2026-12-23T01:00:00Z","skipped":null}`: true,
		`{"at":"2026-12-23T01:00:00Z"}`:                true,
		`{"at":"2026-12-23T01:00:00Z","skipped":"x"}`:  false,
		`{"at":"","skipped":[]}`:                       false,
		`null`:                                         false,
	} {
		must(t, s.SetSyncState(ctx, "last_skipped", v))
		st, err := s.Stats(ctx)
		must(t, err)
		if (st.Skipped != nil) != known {
			t.Errorf("%s: %#v, want known %t", v, st.Skipped, known)
		}
	}
}
