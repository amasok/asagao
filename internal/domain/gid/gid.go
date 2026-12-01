// Package gid holds the rules for the gids that are not Asana's: the local gids of tasks,
// comments, tags, projects and attachments created offline and not yet sent to Asana
// ("local:"), and the gids of the local-only (desk) projects, sections, tasks and comments
// that stay on this computer and never go to Asana ("desk:", Issue #99).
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

// IsServer reports whether gid may be asked of Asana: it is set, and it is a plain word
// (letters, digits, '-' and '_'), with no prefix such as "local:" or "desk:" and nothing
// that could change the path of a request ('/', '.', '%', spaces). Asana's gids are
// digits; the fake servers of the tests use short names such as "p1", which pass too.
func IsServer(gid string) bool {
	if gid == "" {
		return false
	}
	for i := 0; i < len(gid); i++ {
		c := gid[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
