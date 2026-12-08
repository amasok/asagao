package tui

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// Yesterday is written alike in a comment's time and a desk activity row's, capitalised in
// English next to "Today" (#211).
func TestYesterdayWrittenAlike(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 3, 0, 0, time.Local)
	yesterday := time.Date(2026, 12, 7, 18, 2, 0, 0, time.Local).Format(time.RFC3339)
	older := time.Date(2026, 12, 5, 9, 30, 0, 0, time.Local).Format(time.RFC3339)
	for _, tc := range []struct {
		l    i18n.Lang
		want string
	}{
		{i18n.Ja, "昨日 18:02"},
		{i18n.En, "Yesterday 18:02"},
	} {
		if got := commentTime(tc.l, yesterday, now); got != tc.want {
			t.Errorf("commentTime(%v) = %q, want %q", tc.l, got, tc.want)
		}
		if got := deskActivityTime(tc.l, yesterday, now); got != tc.want {
			t.Errorf("deskActivityTime(%v) = %q, want %q", tc.l, got, tc.want)
		}
		// two days ago is still a date
		if got := commentTime(tc.l, older, now); got != "12/05 09:30" {
			t.Errorf("commentTime(%v) two days ago = %q", tc.l, got)
		}
	}
	if got := commentTime(i18n.En, now.Add(-time.Hour).Format(time.RFC3339), now); got != "Today 13:03" {
		t.Errorf("commentTime today = %q", got)
	}
}
