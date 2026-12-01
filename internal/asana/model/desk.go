package model

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrDeskGID is the error for a request that names a local-only (desk:) gid: such gids
// never leave this computer, so the client refuses the request before sending anything
// (Issue #99; the last of the guards of design.md 2 章).
var ErrDeskGID = errors.New("asana: local-only (desk:) gids are never sent to Asana")

// deskMark is how a desk gid starts (gid.DeskPrefix; the shared types do not import the
// domain).
const deskMark = "desk:"

// CheckNoDeskPath returns ErrDeskGID when the path of rawURL (a full URL, or a path such
// as a batch action's relative_path) names a desk gid, percent-encoded or not. The query
// is not looked at: it may hold text (a search), and the gids a request names are in its
// path.
func CheckNoDeskPath(rawURL string) error {
	p := rawURL
	if u, err := url.Parse(rawURL); err == nil {
		p = u.EscapedPath()
	} else {
		p, _, _ = strings.Cut(p, "?")
	}
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	if strings.Contains(strings.ToLower(p), deskMark) {
		return fmt.Errorf("%w: %s", ErrDeskGID, p)
	}
	return nil
}
