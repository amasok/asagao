// Package pullreq decides how a pull request linked to a task is shown (Issue #104, design
// 7 章): its review status, the mark on a list's row ("[PR 要修正 2 CI失敗 +1]"), which of a
// task's pull requests is the most worth attention, and the words of its reviews. Pure: the
// time is given.
package pullreq

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// The states of a pull request (as GitHub's cache keeps them).
const (
	StateDraft  = "draft"
	StateOpen   = "open"
	StateMerged = "merged"
	StateClosed = "closed"
)

// The review decisions and the review states.
const (
	Approved         = "approved"
	ChangesRequested = "changes_requested"
	ReviewRequired   = "review_required"
	Commented        = "commented"
	Dismissed        = "dismissed"
)

// The CI states.
const (
	CISuccess = "success"
	CIFailure = "failure"
	CIPending = "pending"
)

// UnresolvedMore is Unresolved when more than 100 threads are unresolved.
const UnresolvedMore = 101

// StaleAfter is how old the last fetch of a pull request may be before its mark is shown
// faint (it may no longer be what GitHub says).
const StaleAfter = time.Hour

// Pull is a pull request as its status is decided from it.
type Pull struct {
	State          string
	ReviewDecision string
	Reviews        []string // each reviewer's latest review state
	Requests       int      // persons and teams asked to review
	Unresolved     int
	CI             string
	External       bool // written by someone outside the repository
	UpdatedAt      time.Time
	FetchedAt      time.Time
	// Missing is a pull request GitHub no longer shows; Pending one linked by hand and not
	// fetched yet. Neither has a status.
	Missing, Pending bool
}

// Status is a pull request's review status (design 7 章「状態の決め方」).
type Status int

// The statuses. None is a pull request without one (missing, not fetched yet, or of a
// state asagao does not know).
const (
	None Status = iota
	Draft
	ChangesRequestedStatus
	ApprovedStatus
	InReview
	Open
	Merged
	Closed
)

// Tone is the color a part of a mark is shown in.
type Tone int

// The tones.
const (
	Faint Tone = iota
	Red
	Green
	Yellow
)

// StatusOf is pull request p's status: for an open one, the first that holds of draft,
// changes requested, approved, in review, open (design 7 章の表). An empty review decision
// (a repository that does not require reviews) is decided from each person's review.
func StatusOf(p Pull) Status {
	if p.Missing || p.Pending {
		return None
	}
	switch p.State {
	case StateMerged:
		return Merged
	case StateClosed:
		return Closed
	case StateDraft:
		return Draft
	case StateOpen:
	default:
		return None
	}
	changes := slices.Contains(p.Reviews, ChangesRequested)
	approved := slices.Contains(p.Reviews, Approved)
	switch {
	case p.ReviewDecision == ChangesRequested || p.ReviewDecision == "" && changes:
		return ChangesRequestedStatus
	case p.ReviewDecision == Approved || p.ReviewDecision == "" && approved:
		return ApprovedStatus
	case p.Requests > 0 || p.ReviewDecision == ReviewRequired:
		return InReview
	}
	return Open
}

// Label is the status as the mark says it, in l.
func (s Status) Label(l i18n.Lang) string {
	switch s {
	case Draft:
		return tStatusDraft.In(l)
	case ChangesRequestedStatus:
		return tStatusChanges.In(l)
	case ApprovedStatus:
		return tStatusApproved.In(l)
	case InReview:
		return tStatusInReview.In(l)
	case Open:
		return tStatusOpen.In(l)
	case Merged:
		return tStatusMerged.In(l)
	case Closed:
		return tStatusClosed.In(l)
	}
	return ""
}

// Tone is the status's color.
func (s Status) Tone() Tone {
	switch s {
	case ChangesRequestedStatus:
		return Red
	case ApprovedStatus:
		return Green
	case InReview:
		return Yellow
	}
	return Faint
}

// CIFailed says whether p's CI failed (shown whatever its review status, a draft's too).
func CIFailed(p Pull) bool {
	return p.CI == CIFailure && (p.State == StateOpen || p.State == StateDraft)
}

// rank is how much p is worth attention, the lower the more (design 7 章「いちばん気にする
// べき」): changes requested, a failed CI, in review, approved, open, draft, merged. -1:
// not shown in a mark (closed without merging, missing, not fetched yet).
func rank(p Pull) int {
	st := StatusOf(p)
	switch {
	case st == ChangesRequestedStatus:
		return 0
	case CIFailed(p):
		return 1
	case st == InReview:
		return 2
	case st == ApprovedStatus:
		return 3
	case st == Open:
		return 4
	case st == Draft:
		return 5
	case st == Merged:
		return 6
	}
	return -1
}

// Pick is the index of the pull request most worth attention among pulls (the more
// recently updated of two alike), -1 when none is shown in a mark.
func Pick(pulls []Pull) int {
	best := -1
	for i, p := range pulls {
		if rank(p) < 0 {
			continue
		}
		if best < 0 || Compare(p, pulls[best]) < 0 {
			best = i
		}
	}
	return best
}

// Compare orders pull requests the most worth attention first: in the order of the marks,
// then the closed ones, then the ones missing or not fetched yet; of two alike, the more
// recently updated first.
func Compare(a, b Pull) int {
	if oa, ob := order(a), order(b); oa != ob {
		return oa - ob
	}
	return b.UpdatedAt.Compare(a.UpdatedAt)
}

func order(p Pull) int {
	if r := rank(p); r >= 0 {
		return r
	}
	if StatusOf(p) == Closed {
		return 7
	}
	return 8
}

// Segment is a part of a mark, in its tone.
type Segment struct {
	Text string
	Tone Tone
}

// Badge is the mark of a task's pull requests on a list's row.
type Badge struct {
	Segments []Segment
	// Stale is a mark from a fetch older than StaleAfter: shown faint whole.
	Stale bool
	// NeedsFix says the pull request shown asks the user for a fix: changes were requested
	// or its CI failed (the TUI's "PR 要修正" chip, openspec tui-charm design.md 1.2).
	NeedsFix bool
	// Status is the review status of the pull request shown, and CIPassed that its CI passed.
	Status   Status
	CIPassed bool
}

// Text is the mark as plain text.
func (b Badge) Text() string {
	var s strings.Builder
	for _, g := range b.Segments {
		s.WriteString(g.Text)
	}
	return s.String()
}

// BadgeOf is the mark of a task's pull requests at now (design 7 章「印」): the one most
// worth attention, as "[PR <状態>[ 外][ <未解決>][ CI失敗][ +<ほか>]]". false when none is
// shown (none open nor merged). The words are in l.
func BadgeOf(l i18n.Lang, pulls []Pull, now time.Time) (Badge, bool) {
	i := Pick(pulls)
	if i < 0 {
		return Badge{}, false
	}
	p := pulls[i]
	st := StatusOf(p)
	tone := st.Tone()
	segs := []Segment{{Text: "[PR ", Tone: Faint}, {Text: st.Label(l), Tone: tone}}
	if p.External {
		segs = append(segs, Segment{Text: tBadgeExternal.In(l), Tone: Red})
	}
	if st != Merged {
		if n := p.Unresolved; n > 0 {
			segs = append(segs, Segment{Text: " " + Count(n), Tone: tone})
		}
		if CIFailed(p) {
			segs = append(segs, Segment{Text: tBadgeCIFailed.In(l), Tone: Red})
		}
	}
	others := 0
	for j, q := range pulls {
		if j != i && rank(q) >= 0 {
			others++
		}
	}
	if others > 0 {
		segs = append(segs, Segment{Text: " +" + strconv.Itoa(others), Tone: Faint})
	}
	segs = append(segs, Segment{Text: "]", Tone: Faint})
	return Badge{Segments: segs, Stale: !p.FetchedAt.IsZero() && now.Sub(p.FetchedAt) > StaleAfter,
		NeedsFix: st == ChangesRequestedStatus || CIFailed(p), Status: st, CIPassed: p.CI == CISuccess}, true
}

// Count is a number of unresolved threads as shown ("100+" past a hundred).
func Count(n int) string {
	if n >= UnresolvedMore {
		return "100+"
	}
	return strconv.Itoa(n)
}

// StateLabel is a pull request's state as a detail says it, in l.
func StateLabel(l i18n.Lang, state string) string {
	switch state {
	case StateDraft:
		return tStateDraft.In(l)
	case StateOpen:
		return tStateOpen.In(l)
	case StateMerged:
		return tStateMerged.In(l)
	case StateClosed:
		return tStateClosed.In(l)
	}
	return ""
}

// ReviewLabel is a review's state in words, in l.
func ReviewLabel(l i18n.Lang, state string) string {
	switch state {
	case Approved:
		return tReviewApproved.In(l)
	case ChangesRequested:
		return tReviewChanges.In(l)
	case Commented:
		return tReviewCommented.In(l)
	case Dismissed:
		return tReviewDismissed.In(l)
	}
	return ""
}

// CILabel is the CI's state in words, in l ("" when there is none).
func CILabel(l i18n.Lang, ci string) string {
	switch ci {
	case CISuccess:
		return tCISuccess.In(l)
	case CIFailure:
		return tCIFailure.In(l)
	case CIPending:
		return tCIPending.In(l)
	}
	return ""
}

// Reviewer is one person's (or team's) part in the reviews, in words.
type Reviewer struct {
	Who   string // "@login" or "@org/slug"
	Label string
	State string // the review state, or "requested"
}

// Requested is Reviewer.State of a review asked for.
const Requested = "requested"

// ReviewInput is one review as Reviewers reads it.
type ReviewInput struct{ Author, State string }

// RequestInput is one review asked for: of a person (Login) or a team (Team).
type RequestInput struct{ Login, Team string }

// Reviewers are the reviews, then the reviews asked for, in words. One asked again after
// reviewing is said "依頼中" only (design 7 章).
func Reviewers(l i18n.Lang, reviews []ReviewInput, requests []RequestInput) []Reviewer {
	asked := map[string]bool{}
	for _, q := range requests {
		if q.Login != "" {
			asked[strings.ToLower(q.Login)] = true
		}
	}
	var out []Reviewer
	for _, r := range reviews {
		if r.Author == "" || asked[strings.ToLower(r.Author)] {
			continue
		}
		if label := ReviewLabel(l, r.State); label != "" {
			out = append(out, Reviewer{Who: "@" + r.Author, Label: label, State: r.State})
		}
	}
	for _, q := range requests {
		who := q.Login
		if who == "" {
			who = q.Team
		}
		if who != "" {
			out = append(out, Reviewer{Who: "@" + who, Label: tReviewRequested.In(l), State: Requested})
		}
	}
	return out
}

// Ago is how long before now at was, as a detail says it ("たった今", "3 分前", "2 時間前",
// "4 日前"; in English "just now", "3 minutes ago"...), in l.
func Ago(l i18n.Lang, at, now time.Time) string {
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return tAgoNow.In(l)
	case d < time.Hour:
		n := int(d / time.Minute)
		return tAgoMinutes.N(l, n, n)
	case d < 24*time.Hour:
		n := int(d / time.Hour)
		return tAgoHours.N(l, n, n)
	}
	n := int(d / (24 * time.Hour))
	return tAgoDays.N(l, n, n)
}

// insiders are the author associations of the pull requests not "external".
var insiders = map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true}

// IsExternal says whether a pull request by author, of author association assoc, is by
// someone outside the repository (design 3 章「外の人の PR」): neither the token's account
// (viewer) nor an owner, member or collaborator.
func IsExternal(author, assoc, viewer string) bool {
	mine := author != "" && strings.EqualFold(author, viewer)
	return !mine && !insiders[assoc]
}

// URL is the page of pull request number of repository repo: made by asagao, never the
// one GitHub answered (design 8 章).
func URL(repo string, number int) string {
	return "https://github.com/" + repo + "/pull/" + strconv.Itoa(number)
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidRepo says whether s is a repository as owner/name (Issue #266: `pr links --repo`).
func ValidRepo(s string) bool { return repoRe.MatchString(s) }
