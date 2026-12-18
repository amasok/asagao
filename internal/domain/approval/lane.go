package approval

import (
	"regexp"

	"github.com/amasok/asagao/internal/i18n"
)

// The lane of an approval (Issue #303, openspec/changes/archive/2026-12-19-approval-name): a label the agent
// gives when it asks (asagao mcp --lane, the tools' lane, ASAGAO_LANE, --lane) so that a
// TUI or a web page may show only its own. It is only a filter: it never changes whether
// an approval may be approved, what it sends, its fingerprint, its signature or its order.
// It is not checked: any agent may give any lane. A TUI's lane (asagao --lane) has the
// same form.

var laneRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

var tBadLane = i18n.New("レーンに使えるのは英数字と - _ . だけです (最初は英数字、64 文字まで)",
	"a lane may use only letters, digits and - _ . (starting with a letter or a digit, at most 64)")

// ErrBadLane: a lane that is not ValidLane. Nothing is written.
var ErrBadLane = i18n.Errorf(tBadLane)

// ValidLane reports whether lane may name a lane: 1 to 64 ASCII letters, digits, '-', '_'
// and '.', starting with a letter or a digit (so "." and ".." are not lanes: a browser
// folds them in a URL's path). Lanes are compared exactly (Prj and prj are two lanes) and
// never normalized (" prj" is not a lane). The empty string is "no lane", which the
// callers tell apart before calling this.
func ValidLane(lane string) bool { return laneRE.MatchString(lane) }

// CheckLane returns ErrBadLane unless lane is "" (no lane) or ValidLane.
func CheckLane(lane string) error {
	if lane != "" && !ValidLane(lane) {
		return ErrBadLane
	}
	return nil
}
