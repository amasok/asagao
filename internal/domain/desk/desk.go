// Package desk holds the rules of the local-only (desk) projects, sections, tasks and
// comments of Issue #99: what may be written, who wrote it, and the names of what the
// activity log records. They stay on this computer and are never sent to Asana; the store
// keeps them in tables of their own (desk_*), apart from the cache.
package desk

import (
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

// DefaultProjectName is the name, in l, of the local project that local-only tasks go to
// when no project is given ("作業メモ", "Work notes"). It is made in the language of the
// moment, and is data after that: the store remembers it by gid, so renaming it (or
// another language) does not make another one.
func DefaultProjectName(l i18n.Lang) string { return tDefaultProjectName.In(l) }

// FirstSectionName is the name, in l, of the section a new local project starts with:
// tasks of a project are always in one of its sections, as in Asana.
func FirstSectionName(l i18n.Lang) string { return tFirstSectionName.In(l) }

// Who wrote (created_by / changed_by, desk_activity.by): the front end, and for MCP the
// client's name ("mcp:claude-code"; "mcp" when it gave none).
const (
	ByTUI      = "tui"
	ByCLI      = "cli"
	ByCLIAgent = "cli:agent"
	ByMCP      = "mcp"
	// ByWeb is asagao web, as who approved an approval (its activity row, Issue #292).
	ByWeb = "web"
	// ByChrome is the Chrome extension, with which the user adds a comment to the local
	// conversation of the Asana task they look at (Issue #436): a person, as ByTUI.
	ByChrome  = "chrome"
	mcpPrefix = "mcp:"
)

// What the Chrome extension (ByChrome) may add (Issue #436, chrome-inline design-write.md
// 2 章): a comment of ChromeCommentMax characters, and so many of them in a minute and in an
// hour, over all tasks.
const (
	ChromeCommentMax        = 2000
	ChromeCommentsPerMinute = 10
	ChromeCommentsPerHour   = 60
)

// ErrChromeRate refuses a comment of the Chrome extension past ChromeCommentsPerMinute or
// ChromeCommentsPerHour.
var ErrChromeRate = errors.New("too many comments from the Chrome extension in a short time")

// IsPerson reports whether by is the user at a screen of asagao's own: the TUI, asagao
// web, or the Chrome extension. What they write ends an agent's wait.
func IsPerson(by string) bool { return by == ByTUI || by == ByWeb || by == ByChrome }

// ByMCPClient is who an MCP client is, by the name it gave (ByMCP for none). The name is
// put on one line (OneLine): the screens show who wrote a thread comment on a heading line
// of its own, which its text cannot look like (Issue #151, design 6 章).
func ByMCPClient(name string) string {
	name = OneLine(name)
	if name == "" {
		return ByMCP
	}
	return mcpPrefix + name
}

// OneLine is s on one line (oneline.String: without terminal control characters, its line
// breaks, tabs and other spaces one space, the ends trimmed), with the bar a thread
// comment's text lines start with (TextBar) removed. A name shown on a heading line (who
// wrote, an Asana task's name) goes through it.
func OneLine(s string) string {
	return oneline.String(strings.ReplaceAll(s, TextBar, ""))
}

// TextBar starts each line of a thread comment's text on the screens and in the CLI's
// text, so that a text cannot look like the heading (who wrote, when) of another comment.
const TextBar = "│"

// IsAnchor reports whether g is where a local-only thing can be placed in Asana (Issue
// #151): an Asana task's (or project's) real gid (gid.IsServer: not "desk:", "local:" nor
// "gh:"). Thread comments (desk_comments.task_gid) and subtasks (desk_tasks.parent_gid)
// with such a gid hang on an Asana task; the other desk rows hold desk gids there.
func IsAnchor(g string) bool { return gid.IsServer(g) }

// The most local-only things placed on Asana tasks (Issue #151, design 9 章): comments in
// one task's thread, comments in all threads, and subtasks right under one Asana task.
const (
	MaxThreadComments = 500
	MaxPlacedComments = 20000
	MaxAnchorSubtasks = 200
	// MaxProjectTasks: local-only tasks (all levels) placed in one Asana project (段 2).
	MaxProjectTasks = 1000
	// The local value of a custom field (段 3, design 4 章), what Asana takes when it is
	// sent: a text of MaxFieldText characters, MaxFieldItems options or people (without
	// repeats), MaxFieldJSON bytes of JSON.
	MaxFieldText  = 1024
	MaxFieldItems = 50
	MaxFieldJSON  = 16 << 10
	// The most comments an agent sends to Asana by itself (段 4, design 7 章): in an hour
	// in all, and to one Asana task in an hour.
	MaxAgentSendsPerHour     = 10
	MaxAgentSendsPerTaskHour = 3
	// The most Asana tasks listed in local projects by reference (Issue #313, design.md
	// 2.2): in one local project, in all, and the local projects one task is listed in.
	MaxProjectLinks = 1000
	MaxLinks        = 10000
	MaxTaskLinks    = 20
	// MaxLinkSyncProjects is how many Asana projects a sync fetches for the references
	// (design.md 7 章), and MaxLinkChecks how many references whose task left the cache
	// it looks for again by gid.
	MaxLinkSyncProjects = 50
	MaxLinkChecks       = 20
)

// ThreadTextMax is how much of a thread comment's text MCP's get_task shows (the rest is
// read with get_local_thread); ThreadReadMax is how much text one get_local_thread call
// returns in all.
const (
	ThreadTextMax = 2000
	ThreadReadMax = 200000
)

// CanEditComment reports whether by may change the text of a comment (of a thread, or of a
// local-only task: Issue #324) written by author: only who wrote it (design 6 章). Nobody
// puts words in another's mouth that could then be sent to Asana, or read as an approval;
// the user writes a new comment instead.
func CanEditComment(by, author string) bool { return by == author }

// CanDeleteComment reports whether by may delete such a comment written by author: who
// wrote it, and the user in the TUI (to tidy up what agents wrote).
func CanDeleteComment(by, author string) bool { return by == author || by == ByTUI }

// CanWaiveReply reports whether by may say that an agent's comment needs no reply (Issue
// #326): only the user, in the TUI. An agent would hide its own question with it.
func CanWaiveReply(by string) bool { return by == ByTUI }

// ErrOnlyTUI is the error for what only the user in the TUI may do (CanWaiveReply).
var ErrOnlyTUI = i18n.Errorf(tOnlyTUI)

// CanUndoChange reports whether by may read what a change replaced and put it back (Issue
// #329): only the user, in the TUI. An agent would read what the user rewrote or removed.
func CanUndoChange(by string) bool { return by == ByTUI }

// ErrUndoOnlyTUI is the error for a change put back by anyone else (CanUndoChange).
var ErrUndoOnlyTUI = i18n.Errorf(tUndoOnlyTUI)

// ErrNotAwaiting is the error for a "no reply needed" said of a comment that is not the
// one its task awaits a reply to.
var ErrNotAwaiting = i18n.Errorf(tNotAwaiting)

// ErrNotAuthor is wrapped by the error for a local comment changed or deleted by someone
// who may not (CanEditComment, CanDeleteComment).
var ErrNotAuthor = i18n.Errorf(tNotAuthor)

// ActorEnv is the environment variable that says who runs the CLI: "agent" makes it
// ByCLIAgent, "cli" (or "human") ByCLI unless an agent's variable (AgentEnvs) is set.
const ActorEnv = "ASAGAO_ACTOR"

// AgentEnvs are the environment variables an agent sets in the commands it runs
// ("CLAUDECODE=1"): with one of them set (and not "0" or "false") the CLI is ByCLIAgent.
var AgentEnvs = []string{"CLAUDECODE", "GEMINI_CLI"}

// CLIActor is who the CLI writes as, by the environment getenv reads (os.Getenv; the
// caller reads it, so that this stays pure): ByCLIAgent when ActorEnv is "agent" or an
// agent's variable (AgentEnvs) is set, else ByCLI. ActorEnv "cli" (or "human") does not
// override an agent's variable (#115): an agent cannot make what it writes look written
// by a person just by asking.
//
// Who wrote is a record for the user to look back on, not a guard: a process run by an
// agent can still clear the agent's variables, so nothing should rely on it for safety.
func CLIActor(getenv func(string) string) string {
	if AgentEnvName(getenv) != "" {
		return ByCLIAgent
	}
	return ByCLI
}

// AgentEnvName is the name of the environment variable that makes the CLI ByCLIAgent
// (ActorEnv, or the first of AgentEnvs that is set), "" when none does: a command that
// refuses agents says it, so that a person in a terminal opened by an agent can clear it.
func AgentEnvName(getenv func(string) string) string {
	switch strings.ToLower(strings.TrimSpace(getenv(ActorEnv))) {
	case "agent", "ai":
		return ActorEnv
	}
	for _, k := range AgentEnvs {
		switch strings.ToLower(strings.TrimSpace(getenv(k))) {
		case "", "0", "false", "no":
		default:
			return k
		}
	}
	return ""
}

// IsAI reports whether by is an agent (an MCP client, or the CLI run by one): the screens
// show those as "AI".
func IsAI(by string) bool {
	return by == ByCLIAgent || by == ByMCP || strings.HasPrefix(by, mcpPrefix)
}

// CountsForReply reports whether a comment counts when deciding whether a task awaits
// the user's reply (Issue #282, design 2 章): not one copied from Asana (sourceBy, or copied:
// written at the same time as its local-only task), nor one asagao wrote by itself.
func CountsForReply(createdBy, sourceBy string, copied bool) bool {
	return sourceBy == "" && createdBy != BySystem && !copied
}

// AwaitsReply reports whether a task whose last counted comment is by lastBy awaits the
// user's reply: an agent asked, and no one answered after it. lastBy is who the comment
// counts as (design 2 章 数える書き手): a thread comment sent to Asana (sending, done,
// maybe) as who sent it (the user who checked it, or the agent that sent it by itself);
// otherwise (never sent, or it came back returned) as who wrote it. The store decides
// that in its SQL.
func AwaitsReply(lastBy string) bool { return IsAI(lastBy) }

// Action is what an activity row records.
type Action string

const (
	ActionCreateTask    Action = "create_task"
	ActionUpdateTask    Action = "update_task"
	ActionCompleteTask  Action = "complete_task"
	ActionReopenTask    Action = "reopen_task"
	ActionMoveTask      Action = "move_task"
	ActionSetParent     Action = "set_parent"
	ActionDeleteTask    Action = "delete_task"
	ActionAddComment    Action = "add_comment"
	ActionEditComment   Action = "edit_comment"
	ActionDeleteComment Action = "delete_comment"
	ActionCreateProject Action = "create_project"
	ActionUpdateProject Action = "update_project"
	ActionDeleteProject Action = "delete_project"
	ActionCreateSection Action = "create_section"
	ActionRenameSection Action = "rename_section"
	ActionMoveSection   Action = "move_section"
	ActionDeleteSection Action = "delete_section"
	// ActionDeleteAnchored: everything placed on an Asana task deleted at once (Issue #151).
	ActionDeleteAnchored Action = "delete_anchored"
	// ActionRestore: something deleted was put back from backups/desk-deleted.jsonl.
	ActionRestore Action = "restore"
	// An Asana task listed in a local project by reference (Issue #313, design.md 8 章):
	// listed, taken off, moved to another section of it. The row's target is the Asana
	// task, its project the local project.
	ActionLinkTask   Action = "link_task"
	ActionUnlinkTask Action = "unlink_task"
	ActionMoveLink   Action = "move_link"

	// Sending to Asana and back (Issue #99, design.md 5 章).
	ActionSend Action = "send" // queued to be sent to Asana
	ActionSent Action = "sent" // created in Asana: it is a mark now
	// ActionSentEarliest: a task that might have been in Asana was found there among
	// several of its name, and the earliest was taken as what was sent.
	ActionSentEarliest Action = "sent_earliest"
	ActionSendProject  Action = "send_project" // a project created in Asana (its tasks follow)
	ActionCopy         Action = "copy"         // copied from Asana
	ActionMoveIn       Action = "move_in"      // moved from Asana (copied, the Asana task deleted)
	// The send came back to the desk: discarded by the user (or its target gone), by a
	// reset, refused by Asana, or lost (no trace of it in the outbox: SettleDeskSends).
	ActionReturn         Action = "return"
	ActionReturnReset    Action = "return_reset"
	ActionReturnRejected Action = "return_rejected"
	ActionReturnLost     Action = "return_lost"
	// ActionMaybeCleared: a task that might have been in Asana was not found there.
	ActionMaybeCleared Action = "maybe_cleared"
	// A thread comment sent to its Asana task as an Asana comment (段 4, design 7 章): sent
	// as the user confirmed it, or by an agent by itself (counted: MaxAgentSendsPerHour).
	ActionSendComment     Action = "send_comment"
	ActionSendCommentAuto Action = "send_comment_auto"
	// What became of an approval of an agent's writes (Issue #292, design 3 章): sent
	// (done), thrown away (by the user, or by a reset or a logout), refused by the service
	// (failed) or stopped by the check before sending (held). The row's target is the
	// approval's first task.
	ActionApprovalSent     Action = "approval_sent"
	ActionApprovalRejected Action = "approval_rejected"
	ActionApprovalFailed   Action = "approval_failed"
	ActionApprovalHeld     Action = "approval_held"
)

// What an activity row is about (ActivityTarget): the field its target_gid goes in when the
// row is read from outside (Issue #267, design 5.1).
const (
	TargetTask    = "task"
	TargetSection = "section"
	TargetProject = "project"
)

// ActivityTarget says what an activity row of action on target (in project) is about: a
// project (its own rows, and a project put back), a section, or else a task (a task, a
// thread's comment on a local task or on an Asana task, a send, a copy). An action this
// version does not know (written by a newer one) is a task's.
func ActivityTarget(action Action, target, project string) string {
	switch action {
	case ActionCreateProject, ActionUpdateProject, ActionDeleteProject, ActionSendProject:
		return TargetProject
	case ActionCreateSection, ActionRenameSection, ActionMoveSection, ActionDeleteSection:
		return TargetSection
	case ActionRestore:
		if target != "" && target == project {
			return TargetProject
		}
	}
	return TargetTask
}

// BySystem is who writes what asagao does to the desk by itself: re-pointing what was
// sent, returning what came back (the activity shows it as システム).
const BySystem = "system"

// MemoName is the name of the local task that keeps what stayed on the desk of a task
// sent to Asana (its comments not sent), in l: 「<name>」のメモ.
func MemoName(l i18n.Lang, name string) string { return tMemoName.F(l, name) }

// MemoNotes is the description of that task, in l: where the task went (an Asana task, or
// a GitHub item "gh:…").
func MemoNotes(l i18n.Lang, sentTo string) string {
	if strings.HasPrefix(sentTo, "gh:") {
		return tMemoNotesGH.F(l, sentTo)
	}
	return tMemoNotesAsan.F(l, sentTo)
}

// maxSignatureName is the most characters of an agent's name in a signature.
const maxSignatureName = 64

// GitHubSignature is the line a draft or an issue an agent (IsAI) sends to GitHub ends with
// (Issue #106, design 9 章「署名」): "— asagao から `mcp:claude-code` が作成". "" for a
// person. An MCP client's name is the client's own: only ASCII letters, digits and "._-"
// of it are kept, at most 64 of them, in a code span (no mention, link or "-->" goes into
// the public body). The line is in l, the language it is written in.
func GitHubSignature(l i18n.Lang, by string) string {
	if !IsAI(by) {
		return ""
	}
	name := by
	if rest, ok := strings.CutPrefix(by, mcpPrefix); ok {
		clean := strings.Map(func(r rune) rune {
			if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '.' || r == '_' || r == '-' {
				return r
			}
			return -1
		}, rest)
		if len(clean) > maxSignatureName {
			clean = clean[:maxSignatureName]
		}
		name = ByMCP
		if clean != "" {
			name = mcpPrefix + clean
		}
	} else if by != ByCLIAgent {
		name = ByMCP
	}
	return tSignatureGitHub.F(l, name)
}

// AsanaSignature is the line a comment sent to Asana without the user's confirmation ends
// with (段 4, design 7 章「署名」): "— asagao から mcp:claude-code が送信", the name
// SignatureName(by); the line is added as plain text, after the Markdown is converted (no
// link, emphasis nor mention). A person's CLI sending with --yes signs as "cli".
// The line is in l, the language it is written in.
func AsanaSignature(l i18n.Lang, by string) string {
	return tSignatureAsana.F(l, SignatureName(by))
}

// SignatureName is writer by as an Asana comment names it (AsanaSignature, and the {by} of
// [write] agent_comment_footer, Issue #248): an MCP client's name is the client's own, so
// it is cut to ASCII letters, digits and "_-" (at most 64 of them) after "mcp:"; cli:agent,
// cli and tui are themselves; anything else is "mcp".
func SignatureName(by string) string {
	switch {
	case strings.HasPrefix(by, mcpPrefix):
		// no '.': a name never reads as a host name (Asana links www.x.com in a comment)
		clean := strings.Map(func(r rune) rune {
			if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '_' || r == '-' {
				return r
			}
			return -1
		}, strings.TrimPrefix(by, mcpPrefix))
		if len(clean) > maxSignatureName {
			clean = clean[:maxSignatureName]
		}
		if clean != "" {
			return mcpPrefix + clean
		}
		return ByMCP
	case by == ByCLIAgent, by == ByCLI, by == ByTUI:
		return by
	}
	return ByMCP
}

// Kept are the values of a task that may have been in Asana, as they were sent and as the
// desk has them now (design.md 5 章 "Asana にあるかもしれないとき"): when it is found
// there, the Asana task has what was sent, so what the desk changed since is kept in its
// memo task (KeptNotes).
type Kept struct {
	SentName, Name           string
	SentNotesMD, NotesMD     string
	SentDueOn, DueOn         string
	SentStartOn, StartOn     string
	SentCompleted, Completed bool
	// The kinds (resource_subtype): a send recorded before the desk had kinds has "",
	// which is an ordinary task (SubtypeOf).
	SentSubtype, Subtype string
}

// Changed reports whether the desk has anything the Asana task does not.
func (k Kept) Changed() bool {
	return k.SentName != k.Name || k.SentNotesMD != k.NotesMD || k.SentDueOn != k.DueOn ||
		k.SentStartOn != k.StartOn || k.SentCompleted != k.Completed || k.subtypeChanged()
}

func (k Kept) subtypeChanged() bool { return SubtypeOf(k.SentSubtype) != SubtypeOf(k.Subtype) }

// KeptNotes is what the memo task keeps of k: the description written on the desk, and a
// list of the other values the desk changed, in l ("" when nothing changed).
func KeptNotes(l i18n.Lang, k Kept) string {
	if !k.Changed() {
		return ""
	}
	var lines []string
	value := func(s string) string {
		if s == "" {
			return tKeptNone.In(l)
		}
		return s
	}
	done := func(b bool) string {
		if b {
			return tKeptDone.In(l)
		}
		return tKeptNotDone.In(l)
	}
	if k.SentName != k.Name {
		lines = append(lines, tKeptName.F(l, k.Name, k.SentName))
	}
	if k.SentNotesMD != k.NotesMD && strings.TrimSpace(k.NotesMD) == "" {
		lines = append(lines, tKeptNotesRemoved.In(l))
	}
	if k.SentDueOn != k.DueOn {
		lines = append(lines, tKeptDue.F(l, value(k.DueOn), value(k.SentDueOn)))
	}
	if k.SentStartOn != k.StartOn {
		lines = append(lines, tKeptStart.F(l, value(k.StartOn), value(k.SentStartOn)))
	}
	if k.SentCompleted != k.Completed {
		lines = append(lines, tKeptCompleted.F(l, done(k.Completed), done(k.SentCompleted)))
	}
	if k.subtypeChanged() {
		lines = append(lines, tKeptSubtype.F(l, task.SubtypeLabel(l, SubtypeOf(k.Subtype)), task.SubtypeLabel(l, SubtypeOf(k.SentSubtype))))
	}
	var parts []string
	if k.SentNotesMD != k.NotesMD && strings.TrimSpace(k.NotesMD) != "" {
		parts = append(parts, k.NotesMD)
	}
	if len(lines) > 0 {
		parts = append(parts, tKeptHeading.F(l, strings.Join(lines, "\n")))
	}
	return strings.Join(parts, "\n\n")
}

// Why a local value of a custom field is not sent with its task (Issue #151 段 4, design 4
// 章「上げるとき」): the codes of DroppedField.Reason.
const (
	DroppedNotThere     = "not_in_destination" // the destination has no such field
	DroppedOptionGone   = "option_not_usable"  // Asana disabled or deleted the option
	DroppedReadOnly     = "read_only"          // a field Asana does not let be written
	DroppedDetached     = "detached"           // the field left, is gone, or changed type
	DroppedSubtask      = "subtask"            // a subtask's value, kept unless asked for
	DroppedOtherProject = "other_project"      // a subtask's value of another project's field
)

// DroppedReasonText is reason (a Dropped* code) in the user's words, in l.
func DroppedReasonText(l i18n.Lang, reason string) string {
	switch reason {
	case DroppedNotThere:
		return tDroppedNotThere.In(l)
	case DroppedOptionGone:
		return tDroppedOptionGone.In(l)
	case DroppedReadOnly:
		return tDroppedReadOnly.In(l)
	case DroppedDetached:
		return tDroppedDetached.In(l)
	case DroppedSubtask:
		return tDroppedSubtask.In(l)
	case DroppedOtherProject:
		return tDroppedOtherProject.In(l)
	}
	return tDroppedOther.In(l)
}

// KeptFieldsNotes is what the memo task keeps of the local values not sent with a task:
// lines (「優先度: 高 (使えない選択肢)」), under a heading in l ("" for none).
func KeptFieldsNotes(l i18n.Lang, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return tKeptFields.F(l, strings.Join(lines, "\n- "))
}

// CommentHead is the start of a comment as a send's dry run shows it: its first
// CommentHeadRunes characters, on one line.
func CommentHead(md string) string {
	s := strings.Join(strings.Fields(md), " ")
	r := []rune(s)
	if len(r) > CommentHeadRunes {
		return string(r[:CommentHeadRunes]) + "…"
	}
	return s
}

// CommentHeadRunes is how many characters of a comment a send's dry run shows.
const CommentHeadRunes = 60

// ProjectRetryAfter is how long after an attempt to create a local project in Asana whose
// result is unknown (and that was looked for twice without being found) it is created
// again (design.md 「決めること」の 12).
const ProjectRetryAfter = 10 * time.Minute

// ProjectChecksBeforeRetry is how often that project is looked for before it is created
// again.
const ProjectChecksBeforeRetry = 2

// ProjectSectionsHold is how long the right to make the sections of a local project sent
// to Asana is held by a call before another may take it over (the first one's process
// gone): one call makes them at a time, so that none is made twice.
const ProjectSectionsHold = 2 * time.Minute

// TaskFields are the fields a local-only task has (as the MCP tools name them): what the
// errors for the others list as supported.
var TaskFields = []string{"name", "notes", "completed", "due_on", "start_on", "resource_subtype", "assignee",
	"dependencies", "dependents"}

// The kinds (resource_subtype) a local-only task can have (Issue #293, design.md 2.1): an
// ordinary task and a milestone. An approval has a state Asana's approvers decide, and a
// custom type belongs to an Asana project, so neither is kept on the desk.
const (
	SubtypeDefault   = "default_task"
	SubtypeMilestone = task.SubtypeMilestone
)

// CheckSubtype reports whether s can be a local-only task's kind ("" is an ordinary task).
func CheckSubtype(s string) error {
	switch s {
	case "", SubtypeDefault, SubtypeMilestone:
		return nil
	}
	// what was given comes from an agent: only its start is said back (%q quotes it)
	if r := []rune(s); len(r) > maxSubtypeEcho {
		s = string(r[:maxSubtypeEcho]) + "…"
	}
	return i18n.Errorf(tSubtypeLocal, ErrSubtype, s)
}

// maxSubtypeEcho is how many characters of a refused kind its error says back.
const maxSubtypeEcho = 40

// ErrSubtype is wrapped by the error for a kind a local-only task cannot have.
var ErrSubtype = i18n.Errorf(tSubtypeNotLocal)

// SubtypeOf is the kind a local-only task keeps for s: a milestone, or else an ordinary
// task ("" from a send recorded before the desk had kinds, and a value written by hand
// in a backup file, read as one).
func SubtypeOf(s string) string {
	if s == SubtypeMilestone {
		return SubtypeMilestone
	}
	return SubtypeDefault
}

// ProjectFields are the fields of a local-only project that can be changed.
var ProjectFields = []string{"name", "notes", "color", "archived"}

// ActivityKept is how many activity rows are kept (the newest ones).
const ActivityKept = 500

// How much of what changes replaced is kept with the activity (Issue #329), in bytes as
// stored: of one row (past it, its longest fields are not kept) and of all of them (past
// it, the oldest rows' goes).
const (
	MaxBefore      = 64 << 10
	MaxBeforeTotal = 4 << 20
)

// NewTask is a local-only task to create. ProjectGID and SectionGID say where (the
// project's first section when SectionGID is ""), ParentGID makes it a subtask (in its
// parent's project); with none of them it goes to the default project (作業メモ).
// NotesMD is the description as Markdown.
type NewTask struct {
	ProjectGID string
	SectionGID string
	ParentGID  string
	Name       string
	NotesMD    string
	DueOn      string
	StartOn    string
	Completed  bool
	Subtype    string // "" and default_task: an ordinary task; milestone (CheckSubtype)
	// Assignee is me, agent or none (ParseAssignee); "" takes DefaultAssignee of who
	// creates it (AssigneeFor).
	Assignee string
}

// Check reports what is wrong with nt (its name, its notes, its kind, its dates: a
// milestone has no start date, as in Asana).
func (nt NewTask) Check() error {
	if err := checkName(nt.Name); err != nil {
		return err
	}
	if err := checkNotes(nt.NotesMD); err != nil {
		return err
	}
	if err := CheckSubtype(nt.Subtype); err != nil {
		return err
	}
	if _, err := ParseAssignee(nt.Assignee); err != nil {
		return err
	}
	if err := task.CheckMilestoneStart(SubtypeDefault, "", map[string]any{"start_on": nt.StartOn, "resource_subtype": SubtypeOf(nt.Subtype)}); err != nil {
		return err
	}
	return checkDates(nt.StartOn, nt.DueOn, false)
}

// TaskChanges are the fields of a local-only task to change (nil: left as it is; "" clears
// a date). ReadChangedAt, if set, is the task's ChangedAt when the caller read it: when
// it changed since, the store still writes the changes and hands back what it overwrote.
type TaskChanges struct {
	Name      *string
	NotesMD   *string
	DueOn     *string
	StartOn   *string
	Completed *bool
	Subtype   *string // default_task or milestone (CheckSubtype; "" is default_task)
	// Assignee is me, agent, or none / "" (not decided): ParseAssignee reads it.
	Assignee *string
	// The local-only tasks to add or remove as its dependencies (tasks it waits on) and
	// as its dependents (tasks that wait on it), by gid (Issue #296, design.md 3.4):
	// written with the fields, in the same transaction. CheckDeps reads them.
	AddDeps, RemoveDeps             []string
	AddDependents, RemoveDependents []string

	ReadChangedAt string
}

// Empty reports whether c changes nothing.
func (c TaskChanges) Empty() bool {
	return c.Name == nil && c.NotesMD == nil && c.DueOn == nil && c.StartOn == nil && c.Completed == nil &&
		c.Subtype == nil && c.Assignee == nil && !c.HasDeps()
}

// HasDeps reports whether c adds or removes a dependency or a dependent.
func (c TaskChanges) HasDeps() bool {
	return len(c.AddDeps)+len(c.RemoveDeps)+len(c.AddDependents)+len(c.RemoveDependents) > 0
}

// CheckText reports what is wrong with the name and notes of c. It needs no task, so
// that text over the limits is refused before the task is looked up (and, when that
// fails, kept in a backup file).
func (c TaskChanges) CheckText() error {
	if c.Name != nil {
		if err := checkName(*c.Name); err != nil {
			return err
		}
	}
	if c.NotesMD != nil {
		if err := checkNotes(*c.NotesMD); err != nil {
			return err
		}
	}
	if c.Assignee != nil {
		if _, err := ParseAssignee(*c.Assignee); err != nil {
			return err
		}
	}
	return c.CheckDeps()
}

// Check reports what is wrong with c applied to a task whose dates are startOn and dueOn
// and whose kind is subtype: a milestone has no start date (task.CheckMilestoneStart, the
// same rule as for an Asana task).
func (c TaskChanges) Check(startOn, dueOn, subtype string) error {
	if err := c.CheckText(); err != nil {
		return err
	}
	changes := map[string]any{}
	if c.Subtype != nil {
		if err := CheckSubtype(*c.Subtype); err != nil {
			return err
		}
		changes["resource_subtype"] = SubtypeOf(*c.Subtype)
	}
	if c.StartOn != nil {
		changes["start_on"] = *c.StartOn
	}
	if err := task.CheckMilestoneStart(SubtypeOf(subtype), startOn, changes); err != nil {
		return err
	}
	if c.StartOn != nil {
		startOn = *c.StartOn
	}
	cleared := false
	if c.DueOn != nil {
		dueOn = *c.DueOn
		cleared = *c.DueOn == ""
	}
	return checkDates(startOn, dueOn, cleared)
}

// NewProject is a local-only project to create.
type NewProject struct {
	Name    string
	NotesMD string
	Color   string
}

// Check reports what is wrong with p.
func (p NewProject) Check() error {
	if err := checkName(p.Name); err != nil {
		return err
	}
	return checkNotes(p.NotesMD)
}

// ProjectChanges are the fields of a local-only project to change (nil: as it is).
type ProjectChanges struct {
	Name     *string
	NotesMD  *string
	Color    *string
	Archived *bool
}

// Check reports what is wrong with c.
func (c ProjectChanges) Check() error {
	if c.Name != nil {
		if err := checkName(*c.Name); err != nil {
			return err
		}
	}
	if c.NotesMD != nil {
		return checkNotes(*c.NotesMD)
	}
	return nil
}

// CheckSectionName reports what is wrong with a section's name.
func CheckSectionName(name string) error { return checkName(name) }

// CheckComment reports what is wrong with the text (Markdown) of a comment, beyond being
// empty: whether it is too long.
func CheckComment(md string) error { return task.CheckCommentLen(md) }

// The limits of what is written, and their error: those of Asana's tasks (domain/task).
const (
	MaxNameLen = task.MaxNameLen
	MaxTextLen = task.MaxTextLen
)

var ErrTooLong = task.ErrTooLong

var (
	errEmptyName = i18n.Errorf(tEmptyName)
	errNameBreak = i18n.Errorf(tNameBreak)
)

// lineBreaks are the characters that break a line, on a terminal or for another reader.
const lineBreaks = "\n\v\f\r\u0085\u2028\u2029"

// checkName reports what is wrong with a name: one of several lines would show as rows of
// its own on the screens and in the lists.
func checkName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errEmptyName
	}
	if strings.ContainsAny(name, lineBreaks) {
		return errNameBreak
	}
	return task.CheckNameLen(name)
}

func checkNotes(md string) error { return task.CheckNotesLen(md) }

// checkDates: each date is YYYY-MM-DD, and they follow Asana's rules (task.CheckDates), so
// that the task can be sent to Asana later as it is.
func checkDates(startOn, dueOn string, dueCleared bool) error {
	for _, d := range []struct{ name, v string }{{"start_on", startOn}, {"due_on", dueOn}} {
		if d.v == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, d.v); err != nil {
			return i18n.Errorf(tDateFormat, d.name, d.v)
		}
	}
	return task.CheckDates(startOn, dueOn, dueCleared)
}
