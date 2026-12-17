package pullreq

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// Every combination of the review decision, the reviews and the requests of an open pull
// request gives the status of design 7 章's table (the first row that holds).
func TestStatusOfTable(t *testing.T) {
	decisions := []string{"", Approved, ChangesRequested, ReviewRequired}
	reviewSets := [][]string{nil, {Commented}, {Approved}, {ChangesRequested}, {Approved, ChangesRequested}, {Dismissed}}
	for _, state := range []string{StateOpen, StateDraft} {
		for _, d := range decisions {
			for _, rs := range reviewSets {
				for _, req := range []int{0, 2} {
					p := Pull{State: state, ReviewDecision: d, Reviews: rs, Requests: req}
					got := StatusOf(p)
					want := expected(p)
					if got != want {
						t.Errorf("%+v: %v, want %v", p, got.Label(i18n.Ja), want.Label(i18n.Ja))
					}
				}
			}
		}
	}
}

// expected is the table of design 7 章, written apart from StatusOf.
func expected(p Pull) Status {
	if p.State == StateDraft {
		return Draft
	}
	has := func(s string) bool {
		for _, r := range p.Reviews {
			if r == s {
				return true
			}
		}
		return false
	}
	if p.ReviewDecision == ChangesRequested || (p.ReviewDecision == "" && has(ChangesRequested)) {
		return ChangesRequestedStatus
	}
	if p.ReviewDecision == Approved || (p.ReviewDecision == "" && has(Approved) && !has(ChangesRequested)) {
		return ApprovedStatus
	}
	if p.Requests > 0 || p.ReviewDecision == ReviewRequired {
		return InReview
	}
	return Open
}

func TestStatusOfOtherStates(t *testing.T) {
	for _, c := range []struct {
		p    Pull
		want Status
	}{
		{Pull{State: StateMerged, ReviewDecision: ChangesRequested}, Merged},
		{Pull{State: StateClosed}, Closed},
		{Pull{State: ""}, None},
		{Pull{State: "weird"}, None},
		{Pull{State: StateOpen, Missing: true}, None},
		{Pull{State: StateOpen, Pending: true}, None},
		// A decision says it, not the reviews: approved overrules a person's changes.
		{Pull{State: StateOpen, ReviewDecision: Approved, Reviews: []string{ChangesRequested}}, ApprovedStatus},
	} {
		if got := StatusOf(c.p); got != c.want {
			t.Errorf("%+v: %v, want %v", c.p, got.Label(i18n.Ja), c.want.Label(i18n.Ja))
		}
	}
}

func TestBadgeText(t *testing.T) {
	fresh := now.Add(-time.Minute)
	for _, c := range []struct {
		name  string
		pulls []Pull
		want  string
	}{
		{"changes, threads, CI", []Pull{{State: StateOpen, ReviewDecision: ChangesRequested, Unresolved: 2, CI: CIFailure}}, "[PR 要修正 2 CI失敗]"},
		{"approved", []Pull{{State: StateOpen, ReviewDecision: Approved}}, "[PR 承認済]"},
		{"in review and another", []Pull{{State: StateOpen, Requests: 1}, {State: StateMerged}}, "[PR レビュー中 +1]"},
		{"merged only", []Pull{{State: StateMerged, Unresolved: 3, CI: CIFailure}}, "[PR マージ済]"},
		{"closed only", []Pull{{State: StateClosed}}, ""},
		{"closed not counted", []Pull{{State: StateOpen}, {State: StateClosed}}, "[PR オープン]"},
		{"external", []Pull{{State: StateOpen, Requests: 1, External: true}}, "[PR レビュー中 外]"},
		{"many threads", []Pull{{State: StateOpen, Unresolved: UnresolvedMore}}, "[PR オープン 100+]"},
		{"pending CI is not said", []Pull{{State: StateOpen, CI: CIPending}}, "[PR オープン]"},
		{"draft with CI failed", []Pull{{State: StateDraft, CI: CIFailure}}, "[PR 下書き CI失敗]"},
		{"missing and pending only", []Pull{{Missing: true}, {Pending: true}}, ""},
		{"none", nil, ""},
	} {
		for i := range c.pulls {
			c.pulls[i].FetchedAt = fresh
		}
		b, ok := BadgeOf(i18n.Ja, c.pulls, now)
		if got := b.Text(); got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q (%v), want %q", c.name, got, ok, c.want)
		}
		if ok && b.Stale {
			t.Errorf("%s: stale", c.name)
		}
	}
}

// design 7 章: 要修正 > CI 失敗 > レビュー中 > 承認済 > オープン > 下書き > マージ済み, the more
// recently updated of two alike.
func TestPickOrder(t *testing.T) {
	order := []Pull{
		{State: StateOpen, ReviewDecision: ChangesRequested},
		{State: StateDraft, CI: CIFailure},
		{State: StateOpen, Requests: 1},
		{State: StateOpen, ReviewDecision: Approved},
		{State: StateOpen},
		{State: StateDraft},
		{State: StateMerged},
	}
	for i := range order {
		for j := i + 1; j < len(order); j++ {
			for _, pulls := range [][]Pull{{order[i], order[j]}, {order[j], order[i]}} {
				got := Pick(pulls)
				if StatusOf(pulls[got]) != StatusOf(order[i]) || CIFailed(pulls[got]) != CIFailed(order[i]) {
					t.Errorf("%d over %d: picked %+v", i, j, pulls[got])
				}
			}
		}
	}
	older := Pull{State: StateOpen, UpdatedAt: now.Add(-time.Hour)}
	newer := Pull{State: StateOpen, UpdatedAt: now}
	if Pick([]Pull{older, newer}) != 1 || Pick([]Pull{newer, older}) != 0 {
		t.Error("the more recently updated of two alike is picked")
	}
	if Pick([]Pull{{State: StateClosed}, {Missing: true}}) != -1 {
		t.Error("closed and missing are not picked")
	}
}

func TestBadgeStale(t *testing.T) {
	b, _ := BadgeOf(i18n.Ja, []Pull{{State: StateOpen, FetchedAt: now.Add(-StaleAfter - time.Second)}}, now)
	if !b.Stale {
		t.Error("a fetch older than an hour is stale")
	}
	b, _ = BadgeOf(i18n.Ja, []Pull{{State: StateOpen, FetchedAt: now.Add(-StaleAfter)}}, now)
	if b.Stale {
		t.Error("an hour old is not stale yet")
	}
}

// NeedsFix: changes requested, or a failed CI (open or draft), on the pull request shown
// (the TUI's chip PR 要修正, Issue #290).
func TestBadgeNeedsFix(t *testing.T) {
	for _, c := range []struct {
		name string
		p    Pull
		want bool
	}{
		{"changes requested", Pull{State: StateOpen, ReviewDecision: ChangesRequested}, true},
		{"CI failed", Pull{State: StateOpen, CI: CIFailure}, true},
		{"draft CI failed", Pull{State: StateDraft, CI: CIFailure}, true},
		{"open", Pull{State: StateOpen}, false},
		{"merged CI failed", Pull{State: StateMerged, CI: CIFailure}, false},
	} {
		if b, ok := BadgeOf(i18n.Ja, []Pull{c.p}, now); !ok || b.NeedsFix != c.want {
			t.Errorf("%s: NeedsFix %v (shown %v), want %v", c.name, b.NeedsFix, ok, c.want)
		}
	}
}

func TestBadgeTones(t *testing.T) {
	b, _ := BadgeOf(i18n.Ja, []Pull{{State: StateOpen, ReviewDecision: ChangesRequested, CI: CIFailure, FetchedAt: now}}, now)
	want := []Segment{{"[PR ", Faint}, {"要修正", Red}, {" CI失敗", Red}, {"]", Faint}}
	if len(b.Segments) != len(want) {
		t.Fatalf("%+v", b.Segments)
	}
	for i := range want {
		if b.Segments[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, b.Segments[i], want[i])
		}
	}
	for _, c := range []struct {
		p    Pull
		tone Tone
	}{
		{Pull{State: StateOpen, ReviewDecision: Approved}, Green},
		{Pull{State: StateOpen, Requests: 1}, Yellow},
		{Pull{State: StateOpen}, Faint},
		{Pull{State: StateDraft}, Faint},
		{Pull{State: StateMerged}, Faint},
	} {
		if got := StatusOf(c.p).Tone(); got != c.tone {
			t.Errorf("%+v: tone %v, want %v", c.p, got, c.tone)
		}
	}
}

func TestReviewers(t *testing.T) {
	got := Reviewers(i18n.Ja,
		[]ReviewInput{{"bob", ChangesRequested}, {"alice", Approved}, {"Carol", Approved}, {"x", "weird"}},
		[]RequestInput{{Login: "carol"}, {Team: "amasok/backend"}},
	)
	want := []Reviewer{
		{"@bob", "変更の依頼", ChangesRequested},
		{"@alice", "承認", Approved},
		{"@carol", "依頼中", Requested},
		{"@amasok/backend", "依頼中", Requested},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAgoAndURL(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Second: "たった今", 3 * time.Minute: "3 分前", 2 * time.Hour: "2 時間前", 50 * time.Hour: "2 日前",
	} {
		if got := Ago(i18n.Ja, now.Add(-d), now); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
	for d, want := range map[time.Duration]string{
		10 * time.Second: "just now", time.Minute: "1 minute ago", 3 * time.Minute: "3 minutes ago",
		time.Hour: "1 hour ago", 2 * time.Hour: "2 hours ago", 24 * time.Hour: "1 day ago", 50 * time.Hour: "2 days ago",
	} {
		if got := Ago(i18n.En, now.Add(-d), now); got != want {
			t.Errorf("en %v: %q, want %q", d, got, want)
		}
	}
	if got := URL("amasok/asagao", 131); got != "https://github.com/amasok/asagao/pull/131" {
		t.Error(got)
	}
}
