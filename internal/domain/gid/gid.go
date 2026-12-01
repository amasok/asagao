// Package gid holds the rules for the gids that are not Asana's: the local gids of tasks,
// comments, tags, projects and attachments created offline and not yet sent to Asana
// ("local:"), and the gids of the local-only (desk) projects, sections, tasks and comments
// that stay on this computer and never go to Asana ("desk:", Issue #99). Which gids may go
// to Asana is decided by their place (place.go, Issue #107).
//
// A local gid is Prefix followed by a random id, a desk gid DeskPrefix followed by one.
// Domain code does not read the random source (architecture.md, 依存の決まり 1), so NewLocal
// and NewDesk take the id as an argument and the caller (the store) draws it.
package gid

import "strings"

// Prefix marks gids of tasks/comments created offline and not yet sent.
const Prefix = "local:"

// DeskPrefix marks gids of local-only projects, sections, tasks and comments: they are
// never sent to Asana (and never asked of it).
const DeskPrefix = "desk:"

// IsLocal reports whether gid belongs to something not yet sent to Asana. It is false for
// a desk gid: a local gid WILL reach Asana, a desk gid never does.
func IsLocal(gid string) bool { return strings.HasPrefix(gid, Prefix) }

// NewLocal makes the local gid for a random id.
func NewLocal(id string) string { return Prefix + id }

// IsDesk reports whether gid belongs to a local-only project, section, task or comment.
func IsDesk(gid string) bool { return strings.HasPrefix(gid, DeskPrefix) }

// NewDesk makes the desk gid for a random id.
func NewDesk(id string) string { return DeskPrefix + id }

// IsServer reports whether gid has the form of a gid Asana gives, the only form that may
// be put in a request to Asana (an allow list, Issue #107): it is set, it starts with a
// digit or a lower-case letter, and the rest is digits, lower-case letters, '-' and '_'.
// Asana's gids are digits; the fake servers of the tests use short names such as "p1" and
// "real-tag_1", which pass too. Anything else is refused: a prefix ("local:", "desk:",
// "gh:"), anything that could change the path of a request ('/', '.', '%', spaces), and
// upper-case letters, which every GitHub node id has ("PVTI_…", "PR_kw…", "MDU6…").
func IsServer(gid string) bool {
	if gid == "" || gid[0] == '-' || gid[0] == '_' {
		return false
	}
	for i := 0; i < len(gid); i++ {
		c := gid[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
