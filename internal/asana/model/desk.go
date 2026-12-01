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

// CheckNoDeskPath returns ErrDeskGID when rawURL (a full URL, or a path such as a batch
// action's relative_path) names a desk gid in its path, percent-encoded or not, or in the
// value of a query parameter (the project or parent a list is of, ...). The parameters
// that hold text the user typed (a search's text, a typeahead's query: freeText) are not
// looked at: "desk:" may be a word in them.
func CheckNoDeskPath(rawURL string) error {
	p, rawQuery := rawURL, ""
	if u, err := url.Parse(rawURL); err == nil {
		p, rawQuery = u.EscapedPath(), u.RawQuery
	} else {
		p, rawQuery, _ = strings.Cut(p, "?")
	}
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	if strings.Contains(strings.ToLower(p), deskMark) {
		return fmt.Errorf("%w: %s", ErrDeskGID, p)
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil && strings.Contains(strings.ToLower(rawQuery), deskMark) {
		return fmt.Errorf("%w: ?%s", ErrDeskGID, rawQuery) // unreadable: not let through
	}
	for k, vs := range q {
		if freeText[k] {
			continue
		}
		for _, v := range vs {
			if strings.Contains(strings.ToLower(v), deskMark) {
				return fmt.Errorf("%w: %s=%s", ErrDeskGID, k, v)
			}
		}
	}
	return nil
}

// freeText are the query parameters that hold text the user typed, not gids.
var freeText = map[string]bool{"text": true, "query": true}
