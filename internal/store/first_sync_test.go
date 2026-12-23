package store

import (
	"testing"
	"time"
)

// FirstSync is the first sync of data that no older version synced, and stays (Issue #326).
func TestFirstSync(t *testing.T) {
	ctx := t.Context()
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	s := newTestStore(t)
	if st, err := s.Stats(ctx); err != nil || st.FirstSync != nil {
		t.Fatalf("never synced: %v %v", st.FirstSync, err)
	}
	must(t, s.SetLastSyncAt(ctx, at, nil))
	must(t, s.SetLastSyncAt(ctx, at.Add(time.Hour), nil))
	if st, err := s.Stats(ctx); err != nil || st.FirstSync == nil || !st.FirstSync.Equal(at) || !st.LastSync.Equal(at.Add(time.Hour)) {
		t.Errorf("synced twice: %+v %v", st, err)
	}

	old := newTestStore(t) // (an older version writes last_sync only)
	must(t, old.SetSyncState(ctx, keyLastSync, formatSyncTime(at)))
	must(t, old.SetLastSyncAt(ctx, at.Add(time.Hour), nil))
	if st, err := old.Stats(ctx); err != nil || st.FirstSync != nil || st.LastSync == nil {
		t.Errorf("an older version synced first: %+v %v", st, err)
	}
}
