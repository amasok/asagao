package pullreq

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the words of a mark and of a detail have no Japanese (Issue #184), and in
// Japanese they are as before.
func TestWordsInEnglish(t *testing.T) {
	var words []string
	for _, s := range []Status{Draft, ChangesRequestedStatus, ApprovedStatus, InReview, Open, Merged, Closed} {
		if s.Label(i18n.En) == "" || s.Label(i18n.En) == s.Label(i18n.Ja) {
			t.Errorf("status %v: en %q, ja %q", s, s.Label(i18n.En), s.Label(i18n.Ja))
		}
		words = append(words, s.Label(i18n.En))
	}
	for _, st := range []string{StateDraft, StateOpen, StateMerged, StateClosed} {
		words = append(words, StateLabel(i18n.En, st))
	}
	for _, r := range []string{Approved, ChangesRequested, Commented, Dismissed} {
		words = append(words, ReviewLabel(i18n.En, r))
	}
	for _, ci := range []string{CISuccess, CIFailure, CIPending} {
		words = append(words, CILabel(i18n.En, ci))
	}
	for _, r := range Reviewers(i18n.En, []ReviewInput{{"a", Approved}}, []RequestInput{{Login: "b"}}) {
		words = append(words, r.Label)
	}
	b, ok := BadgeOf(i18n.En, []Pull{
		{State: StateOpen, ReviewDecision: ChangesRequested, CI: CIFailure, External: true, Unresolved: 2, FetchedAt: now},
		{State: StateOpen, FetchedAt: now},
	}, now)
	if !ok {
		t.Fatal("no badge")
	}
	if got, want := b.Text(), "[PR Changes ext 2 CI failed +1]"; got != want {
		t.Errorf("badge = %q, want %q", got, want)
	}
	if jb, _ := BadgeOf(i18n.Ja, []Pull{{State: StateOpen, CI: CIFailure, External: true, FetchedAt: now}}, now); jb.Text() != "[PR オープン 外 CI失敗]" {
		t.Errorf("ja badge = %q", jb.Text())
	}
	words = append(words, b.Text(), Ago(i18n.En, now.Add(-3*time.Hour), now))
	for _, w := range words {
		if w == "" || i18n.HasJapanese(w) {
			t.Errorf("English word %q", w)
		}
	}
}
