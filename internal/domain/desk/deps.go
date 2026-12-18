package desk

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// The dependencies of local-only tasks (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee
// design.md 3 章): "A depends on B" is A waits until B is done, as in Asana. Both are
// local-only tasks not sent to Asana; the store keeps them in desk_task_deps.

// MaxDependencies is how many dependencies and dependents one local-only task may have,
// combined, and how many gids one change may name: Asana's limit, so that the links can
// be sent with the tasks.
const MaxDependencies = 30

// MaxDependencyWalk is how many tasks the check for a cycle walks at most: past it, the
// link is refused (a broken table does not stop the check).
const MaxDependencyWalk = 10000

// maxDepNameEcho is how many characters of a task's name a dependency error says.
const maxDepNameEcho = 60

// deskTaskIDLen is the length of the random id of a desk gid (16 hex digits).
const deskTaskIDLen = 16

// ErrDependency is wrapped by the errors for a dependency a local-only task cannot have.
var ErrDependency = i18n.Errorf(tDepShort)

// IsTaskGID reports whether g has the form of a local-only task's gid: "desk:" and 16
// lowercase hex digits (what the store makes).
func IsTaskGID(g string) bool {
	id, ok := strings.CutPrefix(g, gid.DeskPrefix)
	if !ok || len(id) != deskTaskIDLen {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// CheckDeps reports what is wrong with the dependencies c names, before any task is read:
// at most MaxDependencies gids in all, each of a local-only task (IsTaskGID; a gid of
// another form is refused without saying it back).
func (c TaskChanges) CheckDeps() error {
	n := len(c.AddDeps) + len(c.RemoveDeps) + len(c.AddDependents) + len(c.RemoveDependents)
	if n == 0 {
		return nil
	}
	if n > MaxDependencies {
		return i18n.Errorf(tDepTooMany, ErrDependency, MaxDependencies, n)
	}
	for _, l := range [][]string{c.AddDeps, c.RemoveDeps, c.AddDependents, c.RemoveDependents} {
		for _, g := range l {
			if !IsTaskGID(g) {
				return i18n.Errorf(tDepNotLocal, ErrDependency)
			}
		}
	}
	return nil
}

// DepName is a task's name as a dependency error or a line of text says it: on one line,
// at most 60 characters.
func DepName(name string) string {
	s := OneLine(name)
	if r := []rune(s); len(r) > maxDepNameEcho {
		s = string(r[:maxDepNameEcho]) + "…"
	}
	return s
}

// ErrDepSelf is the error for a task made its own dependency.
func ErrDepSelf() error { return i18n.Errorf(tDepSelf, ErrDependency) }

// ErrDepCycle is the error for a link that makes a cycle: dependency already waits
// (directly or not) on waiting.
func ErrDepCycle(dependency, waiting string) error {
	return i18n.Errorf(tDepCycle, ErrDependency, DepName(dependency), DepName(waiting))
}

// ErrDepWalk is the error for a link whose cycle check walked more than MaxDependencyWalk
// tasks.
func ErrDepWalk() error { return i18n.Errorf(tDepWalk, ErrDependency, MaxDependencyWalk) }

// ErrDepLimit is the error for a task that would have more than MaxDependencies links.
func ErrDepLimit(name string) error {
	return i18n.Errorf(tDepLimit, ErrDependency, DepName(name), MaxDependencies)
}

// ErrWaitsOnProtected is the refusal of an agent's complete, delete or send of a task that
// waits on the user's task named name, not done (design.md 4.2: that would end the wait
// and take the user's task off its check). It wraps ErrProtected.
func ErrWaitsOnProtected(name string) error {
	return i18n.Errorf(tWaitsOnProtected, ErrProtected, DepName(name))
}

// ErrDepSent is the error for a link to a task sent to Asana (or being sent).
func ErrDepSent(name string) error { return i18n.Errorf(tDepSent, ErrDependency, DepName(name)) }
