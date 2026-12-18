package desk

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// Who does a local-only task (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md 2 章):
// the user (AssigneeMe) or an agent (AssigneeAgent); "" is not decided. It is not an
// Asana user: the desk does not depend on the workspace's people.
const (
	AssigneeMe    = "me"
	AssigneeAgent = "agent"
	// AssigneeNone is how the front ends name "not decided" ("" when it is stored). In a
	// NewTask it asks for no assignee (an empty Assignee takes DefaultAssignee).
	AssigneeNone = "none"
)

// MaxAgentAssignedMe is how many incomplete local-only tasks agents may have made the
// user's (assignee me, decided by an agent) in all (design.md 4.2): past it, an agent's
// create or change that makes one more is refused, so that they never fill the user's list.
const MaxAgentAssignedMe = 200

// maxAssigneeEcho is how many characters of a refused assignee its error says back.
const maxAssigneeEcho = 40

// ErrAssignee is wrapped by the error for an assignee a local-only task cannot have.
var ErrAssignee = i18n.Errorf(tAssigneeNotLocal)

// ParseAssignee reads an assignee given to a local-only task: "me" and "agent" are
// themselves, "none" and "" are "" (not decided). Anything else (a person's name or gid)
// is refused with ErrAssignee, saying back at most 40 characters of it on one line.
func ParseAssignee(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case AssigneeMe, AssigneeAgent:
		return v, nil
	case AssigneeNone, "":
		return "", nil
	}
	echo := OneLine(s)
	if r := []rune(echo); len(r) > maxAssigneeEcho {
		echo = string(r[:maxAssigneeEcho]) + "…"
	}
	return "", i18n.Errorf(tAssigneeLocal, ErrAssignee, echo)
}

// DefaultAssignee is the assignee of a task by creates without saying one (design.md 2.2):
// an agent's is the agent's, the user's (TUI, CLI) the user's, and one asagao makes by
// itself (BySystem) has none.
func DefaultAssignee(by string) string {
	switch {
	case IsAI(by):
		return AssigneeAgent
	case by == BySystem, by == "":
		return ""
	}
	return AssigneeMe
}

// AssigneeFor is the assignee nt gets when by creates it: DefaultAssignee(by) for none
// given, "" for AssigneeNone, else nt.Assignee (Check has read it).
func (nt NewTask) AssigneeFor(by string) string {
	if strings.TrimSpace(nt.Assignee) == "" {
		return DefaultAssignee(by)
	}
	a, _ := ParseAssignee(nt.Assignee)
	return a
}

// Guarded is what CheckAgentWrite looks at of a local-only task.
type Guarded struct {
	Assignee   string
	AssigneeBy string
	Completed  bool
	// OpenDependents is how many incomplete local-only tasks wait on it.
	OpenDependents int
}

// Protected reports whether t is a task agents may not take off the user (design.md 4.1,
// 案 B): its assignee is the user, and either an incomplete task waits on it or an agent
// made it the user's (an agent asked the user to check something).
func Protected(t Guarded) bool {
	return t.Assignee == AssigneeMe && (t.OpenDependents > 0 || IsAI(t.AssigneeBy))
}

// AgentWrite is what a write does to a task, for CheckAgentWrite: changes its assignee
// (to *Assignee, as stored), completes it, deletes it, or sends it to Asana.
type AgentWrite struct {
	Assignee *string
	Complete bool
	Delete   bool
	Send     bool
	// Unblock: a task that waits on it stops waiting (remove_dependencies of the waiting
	// task, or remove_dependents of this one).
	Unblock bool
}

// ErrProtected is wrapped by the error for an agent's write refused on a task the user
// must check (CheckAgentWrite).
var ErrProtected = i18n.Errorf(tProtectedShort)

// CheckAgentWrite reports whether by may do w to task t (design.md 4.2): an agent may not
// change the assignee of, complete, delete, nor send a Protected task, nor take it off a
// task that waits on it while it is not done. The user may do anything, and so may an
// agent to a task that is not protected. Making a protected task the user's again (me)
// changes nothing and passes.
func CheckAgentWrite(by string, t Guarded, w AgentWrite) error {
	if !IsAI(by) || !Protected(t) {
		return nil
	}
	refused := w.Delete || w.Send ||
		(w.Assignee != nil && *w.Assignee != AssigneeMe) ||
		(w.Complete && !t.Completed) ||
		(w.Unblock && !t.Completed)
	if !refused {
		return nil
	}
	return i18n.Errorf(tProtected, ErrProtected)
}

// ErrAgentAssignedMe is wrapped by the error for an agent's write that would make more
// than MaxAgentAssignedMe incomplete tasks the user's.
var ErrAgentAssignedMe = i18n.Errorf(tAgentAssignedMeShort)

// CheckAgentAssignedMe reports whether by may make one more task the user's when agents
// already made count incomplete tasks so (MaxAgentAssignedMe). Only agents are counted.
func CheckAgentAssignedMe(by string, count int) error {
	if !IsAI(by) || count < MaxAgentAssignedMe {
		return nil
	}
	return i18n.Errorf(tAgentAssignedMe, ErrAgentAssignedMe, MaxAgentAssignedMe)
}
