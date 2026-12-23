package agentchat

import (
	"slices"
	"strings"
)

// The conversations about several marked tasks (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs
// design-5.md 1 章). Their table holds one target: it gets markedPrefix and the gids. No
// task has such a gid, so a conversation about one task never finds them.

// MaxMarked is the most tasks one question may be about.
const MaxMarked = 20

const markedPrefix = "marked:"

// MarkedTarget is the target of a conversation about the tasks gids: the same whatever the
// order they were marked in.
func MarkedTarget(gids []string) string {
	return markedPrefix + strings.Join(MarkedGIDs(gids), ",")
}

// MarkedGIDs is gids sorted, each once.
func MarkedGIDs(gids []string) []string {
	out := slices.Clone(gids)
	slices.Sort(out)
	return slices.Compact(out)
}

// IsMarkedTarget reports whether target stands for marked tasks: it is no gid, so nothing
// is ever made there.
func IsMarkedTarget(target string) bool { return strings.HasPrefix(target, markedPrefix) }
