// Package format holds human-readable UI labels and descriptions of outbox entries,
// dropped changes, status updates, and task badges, shared by the TUI, CLI, and MCP
// server. The functions that return text take the display language first (#184); the
// texts are in text.go. Asana's values (names, unknown states) are returned as they are.
package format

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// StatusTypes are the status values of a project status update, with their labels.
var StatusTypes = []struct {
	Value string
	Label i18n.Text
}{
	{"on_track", tStatusOnTrack}, {"at_risk", tStatusAtRisk}, {"off_track", tStatusOffTrack}, {"on_hold", tStatusOnHold}, {"complete", tStatusComplete},
}

// StatusLabel returns the label of a status type in l (the value itself for one it does
// not know).
func StatusLabel(l i18n.Lang, t string) string {
	for _, s := range StatusTypes {
		if s.Value == t {
			return s.Label.In(l)
		}
	}
	return termsafe.String(t)
}

// VerifyNote tells the user that an entry being checked against Asana needs nothing from them.
func VerifyNote(l i18n.Lang) string { return tVerifyNote.In(l) }

// BriefForbiddenMessage says that Asana does not let us read or change one project's
// brief (it answered 403; BriefUnavailable).
func BriefForbiddenMessage(l i18n.Lang) string { return tBriefForbidden.In(l) }

// ErrBriefForbidden is BriefForbiddenMessage as an error (app.ErrBriefForbidden): its
// text is in the language it is shown in (i18n.Message).
var ErrBriefForbidden = i18n.Errorf(tBriefForbidden)

// OpStateLabel is the name of an outbox entry's state in l.
func OpStateLabel(l i18n.Lang, state outbox.State) string {
	switch state {
	case outbox.StatePending:
		return tStatePending.In(l)
	case outbox.StateConflict:
		return tStateConflict.In(l)
	case outbox.StateFailed:
		return tStateFailed.In(l)
	case outbox.StateSending:
		return tStateSending.In(l)
	}
	return termsafe.String(string(state))
}

// OpLabel is OpStateLabel, except that a queued entry Asana may already have applied
// (Verify: Push checks Asana by itself before sending it again) is "自動確認中".
func OpLabel(l i18n.Lang, op outbox.Op) string {
	if op.State == outbox.StatePending && op.Verify {
		return tStateVerifying.In(l)
	}
	return OpStateLabel(l, op.State)
}

// OpNote is the note to show under an entry ("" for none): heading is "エラー" for a
// failed entry and "状況" otherwise. An entry being checked always gets a note saying
// that the user does not need to do anything. The entry's last error is shown as it was
// written (in the language of the process that wrote it).
func OpNote(l i18n.Lang, op outbox.Op) (heading, text string) {
	if op.State == outbox.StateFailed {
		return tNoteError.In(l), termsafe.String(op.LastError)
	}
	text = op.LastError
	if op.Verify {
		if text == "" {
			text = tNoteVerifying.In(l)
		}
		text = tNoteWithVerify.F(l, text, VerifyNote(l))
	}
	if text == "" {
		return "", ""
	}
	return tNoteStatus.In(l), termsafe.String(text)
}

// DiscardNotice heads the one-time notice about changes dropped because what they changed
// (a task, or its section, project, tag...) was deleted in Asana (see PendingDiscards).
func DiscardNotice(l i18n.Lang) string { return tDiscardNotice.In(l) }

// DiscardReturnedNotice heads the notice about sends of local-only tasks that Asana
// refused: they went back to the desk (Discard.ReturnedToDesk), nothing is lost.
func DiscardReturnedNotice(l i18n.Lang) string { return tDiscardReturned.In(l) }

// DiscardChangedNotice heads the notice about custom field changes written with a confirm
// token and dropped because Asana's value changed after it was confirmed (Issue #165).
func DiscardChangedNotice(l i18n.Lang) string { return tDiscardChanged.In(l) }

// DiscardWithdrawnNotice heads the notice about parts of changes taken out before they
// were sent, or not kept by Asana, each with its reason (Discard.Withdrawn, Issue #285):
// nothing was deleted.
func DiscardWithdrawnNotice(l i18n.Lang) string { return tDiscardWithdrawn.In(l) }

// DiscardNotKeptNotice heads the notice about what was on a task Asana refused to make and
// the desk cannot hold (Discard.NotKept, Issue #472): the user adds it again.
func DiscardNotKeptNotice(l i18n.Lang) string { return tDiscardNotKept.In(l) }

// DiscardHeadings are the headings, in the order they are told.
func DiscardHeadings(l i18n.Lang) []string {
	return []string{DiscardNotice(l), DiscardChangedNotice(l), DiscardReturnedNotice(l), DiscardWithdrawnNotice(l),
		DiscardCancelledNotice(l), DiscardNotKeptNotice(l)}
}

// DiscardCancelledNotice heads the notice about sends of local-only tasks that were
// cancelled: they went back to the desk, with what was made under them (Issue #480).
func DiscardCancelledNotice(l i18n.Lang) string { return tDiscardCancelled.In(l) }

// CancelLines say what cancelling the send of a local-only task does, which records ds: it
// goes back to the desk, how many tasks with it, how many moves are undone and how many
// things are to be added again. Nil when ds says that nothing goes back.
func CancelLines(l i18n.Lang, ds []readmodel.Discard) []string {
	tasks, moves, again := 0, 0, 0
	for _, d := range ds {
		switch {
		case d.Reason == readmodel.DiscardReasonCancelled:
			tasks++
		case d.NotKept():
			again++
		case d.Kind == outbox.KindSetParent:
			moves++
		}
	}
	if tasks == 0 {
		return nil
	}
	out := []string{tCancelBack.In(l)}
	if tasks > 1 {
		out[0] = tCancelBackWith.N(l, tasks-1, tasks-1)
	}
	if moves > 0 {
		out = append(out, tCancelMoves.N(l, moves, moves))
	}
	if again > 0 {
		out = append(out, tCancelAgain.N(l, again, again))
	}
	return out
}

// DiscardGroup is which of DiscardHeadings a dropped change is told under (an index into
// it): DiscardReturnedNotice for a send that went back to the desk, DiscardChangedNotice
// for a confirmed custom field change whose value changed in Asana,
// DiscardWithdrawnNotice for a part of a change taken out with its reason,
// DiscardCancelledNotice for a send that was cancelled,
// DiscardNotKeptNotice for what the desk cannot hold of a task that went back to it,
// DiscardNotice for the others.
func DiscardGroup(d readmodel.Discard) int {
	switch {
	case d.NotKept():
		return 5
	case d.Reason == readmodel.DiscardReasonCancelled:
		return 4
	case d.ReturnedToDesk():
		return 2
	case d.ConfirmedBeforeChanged():
		return 1
	case d.Withdrawn():
		return 3
	}
	return 0
}

// DiscardHeading is the heading a dropped change is told under (DiscardGroup).
func DiscardHeading(l i18n.Lang, d readmodel.Discard) string {
	return DiscardHeadings(l)[DiscardGroup(d)]
}

// DiscardLine describes one dropped change: 「task」: what it changed (and, for an unsent
// change deleted by a reset, that it was). A change recorded without a summary (a store
// opened without Store.DescribeChange) is described from its kind and payload; a recorded
// summary (and reason) is shown in the language it was recorded in.
func DiscardLine(l i18n.Lang, d readmodel.Discard) string {
	s := d.Summary
	if s == "" {
		s = describeChange(l, outbox.Op{Kind: d.Kind, TaskGID: d.TaskGID, Payload: d.Payload})
	}
	if d.TaskName != "" {
		s = tDiscardOn.F(l, d.TaskName, s)
	}
	switch {
	case GitHubDiscardReason(l, d.Reason) != "":
		s = tParen.F(l, s, GitHubDiscardReason(l, d.Reason))
	case d.Reason == readmodel.DiscardReasonResetReturned:
		s = tParen.F(l, s, tResetReturned.In(l))
	case d.Reason == readmodel.DiscardReasonRejected:
		s = tParen.F(l, s, tRejectedReturned.In(l))
	case d.Reason == readmodel.DiscardReasonCancelled:
		s = tParen.F(l, s, tCancelledReturned.In(l))
	case d.IsReset():
		s = tParen.F(l, s, tReset.In(l))
	case d.ConfirmedBeforeChanged(), d.Withdrawn(), d.NotKept(): // why, as Asana's answer said it (#285)
		s = tParen.F(l, s, d.Reason)
	}
	return termsafe.String(OneLineValue(s)) // Asana's value in the reason may have line breaks (Issue #187)
}

// DiscardWhy is why d was dropped, without naming it, on one line.
func DiscardWhy(l i18n.Lang, d readmodel.Discard) string {
	s := d.Reason
	switch {
	case GitHubDiscardReason(l, s) != "":
		s = GitHubDiscardReason(l, s)
	case s == readmodel.DiscardReasonResetReturned:
		s = tResetReturned.In(l)
	case s == readmodel.DiscardReasonRejected:
		s = tRejectedReturned.In(l)
	case s == readmodel.DiscardReasonCancelled:
		s = tCancelledReturned.In(l)
	case d.IsReset():
		s = tReset.In(l)
	}
	return termsafe.String(OneLineValue(s))
}

// DiscardDetail is a piece of a dropped change worth keeping in full, e.g. a comment.
type DiscardDetail struct {
	Label string
	Text  string
}

// DiscardDetails returns, in full, what the user wrote or attached in a dropped change
// (name, description, comment or status text, the local copy of an attachment), so it can
// be recovered. Rich text is given as Markdown, which keeps the formatting when pasted back
// (the editors and the MCP tools take Markdown): toMarkdown converts it, and is
// richtext.ToEditableMarkdown in the callers (the store does not convert rich text).
func DiscardDetails(l i18n.Lang, d readmodel.Discard, toMarkdown func(html string) string) []DiscardDetail {
	var out []DiscardDetail
	add := func(label i18n.Text, v string) {
		if v != "" {
			out = append(out, DiscardDetail{label.In(l), termsafe.String(v)})
		}
	}
	// addRich prefers the rich text (html) as Markdown over the plain text.
	addRich := func(label i18n.Text, text, html string) {
		if html != "" {
			if md := strings.TrimSpace(toMarkdown(html)); md != "" {
				out = append(out, DiscardDetail{tDetailMarkdown.F(l, label.In(l)), termsafe.String(md)})
				return
			}
		}
		add(label, text)
	}
	op := outbox.Op{Kind: d.Kind, Payload: d.Payload} // what is read of it, whatever this version can send
	switch d.Kind {
	case outbox.KindAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
		addRich(tDetailComment, p.Text, p.HTMLText)
	case outbox.KindGitHubAddComment:
		p, _ := outbox.BestEffortPayload[outbox.GitHubAddComment](op)
		add(tDetailComment, outbox.GitHubEditableBody(p.Body, p.Marker))
	case outbox.KindUpdateStory:
		p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
		addRich(tDetailComment, p.Text, p.HTMLText)
	case outbox.KindCreateStatus:
		p, _ := outbox.BestEffortPayload[outbox.CreateStatus](op)
		add(tDetailTitle, p.Title)
		addRich(tDetailBody, p.Text, p.HTMLText)
	case outbox.KindUploadAttachment:
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		add(tDetailFile, p.Path)
	case outbox.KindCreateTask:
		p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
		add(tDetailName, p.Name)
		addRich(tDetailNotes, outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateTask:
		p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
		add(tDetailName, outbox.Str(p.Name))
		addRich(tDetailNotes, outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateProject:
		p, _ := outbox.BestEffortPayload[outbox.UpdateProject](op)
		addRich(tDetailNotes, outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateProjectBrief:
		p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op)
		add(tDetailBriefTitle, outbox.Str(p.Title))
		addRich(tDetailBrief, outbox.Str(p.Text), outbox.Str(p.HTMLText))
	}
	return out
}

// AccountChangedHelp explains a sync stopped because the logged-in Asana account is not
// the one the local data belongs to (sync.ErrAccountChanged): what happened, how many
// changes of the previous account are unsent, and the two ways out. resetHow says how to
// reset in the caller's UI (e.g. "asagao reset").
func AccountChangedHelp(l i18n.Lang, unsent int, resetHow string) string {
	return tAccountChanged.F(l, unsent, resetHow)
}

var fieldLabels = map[string]i18n.Text{"completed": tFieldCompleted, "name": tFieldName, "notes": tFieldNotes, "due_on": tFieldDue, "start_on": tFieldStart, "assignee": tFieldAssignee,
	"liked": tFieldLiked, "resource_subtype": tFieldSubtype, "approval_status": tFieldApproval,
	"custom_type": tFieldCustomType, "custom_type_status_option": tFieldCTStatus}

// FieldLabel is the label of an update_task field in l ("" for unknown keys).
func FieldLabel(l i18n.Lang, k string) string {
	if t, ok := fieldLabels[k]; ok {
		return t.In(l)
	}
	return ""
}

// ConflictValue is one conflicting field of an entry in conflict: its name, its value here
// and in Asana or GitHub (Where). Note is set instead of the values when the conflict has
// none to show (a brief changed in Asana too, to what it is here).
type ConflictValue struct {
	Label, Mine, Theirs string
	Where               string // "Asana" or "GitHub"
	Note                string
}

// Where a conflicting value is.
const (
	WhereAsana  = "Asana"
	WhereGitHub = "GitHub"
)

// ConflictValueMax is how many runes of a conflicting value ConflictValues gives (more
// than a line of a screen holds): a screen draws them every frame, and a value (a task's
// notes) can be megabytes long.
const ConflictValueMax = 512

// ConflictValues are the conflicting fields of an entry in conflict (what ConflictLines
// says, field by field), for a screen that draws the values itself: each cut at
// ConflictValueMax runes (… after), without the terminal's control characters and on one
// line (a newline as ⏎).
func ConflictValues(l i18n.Lang, op outbox.Op) []ConflictValue {
	// (the text values cut first: a payload is decoded to be read, and a value of megabytes
	// would cost that every frame)
	// (cut one rune past the limit, so that safeLine still sees them as cut)
	vs := conflictValues(l, outbox.ClipTexts(op, ConflictValueMax+1))
	for i, v := range vs {
		vs[i] = ConflictValue{Label: safeLine(v.Label), Mine: safeLine(v.Mine), Theirs: safeLine(v.Theirs),
			Where: v.Where, Note: safeLine(v.Note)}
	}
	return vs
}

// conflictBefore is how many runes ConflictValuesApart keeps before where two values differ.
const conflictBefore = 64

// ConflictValuesApart is ConflictValues with the difference in sight: two values that are
// the same for longer than ConflictValues gives start (after …) a little before where they
// differ. It reads the values whole: for a question asked once, not for what is drawn every
// frame.
func ConflictValuesApart(l i18n.Lang, op outbox.Op) []ConflictValue {
	vs := conflictValues(l, op)
	for i, v := range vs {
		mine, theirs := apart(v.Mine, v.Theirs)
		vs[i] = ConflictValue{Label: safeLine(v.Label), Mine: safeLine(mine), Theirs: safeLine(theirs),
			Where: v.Where, Note: safeLine(v.Note)}
	}
	return vs
}

// apart are a and b as they are when they differ within half of ConflictValueMax runes, else
// from conflictBefore runes before where they differ, … before them.
func apart(a, b string) (string, string) {
	if a == b {
		return a, b
	}
	var starts [conflictBefore]int // where the last runes both have start
	n, at := 0, 0
	for at < len(a) && at < len(b) {
		ra, size := utf8.DecodeRuneInString(a[at:])
		rb, sizeB := utf8.DecodeRuneInString(b[at:])
		if ra != rb || size != sizeB {
			break
		}
		starts[n%conflictBefore] = at
		n++
		at += size
	}
	if n <= ConflictValueMax/2 {
		return a, b
	}
	from := starts[n%conflictBefore] // (the oldest one kept)
	return "…" + a[from:], "…" + b[from:]
}

// clipRunes is s cut at n runes, reading no more of it.
func clipRunes(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}

// safeLine is s cut at ConflictValueMax runes (… after; reading no more of it), on one line
// and visible (Visible: the invisible characters and those that change the direction of
// text shown as their code), safe for the terminal.
func safeLine(s string) string {
	if c := clipRunes(s, ConflictValueMax); len(c) < len(s) {
		s = c + "…"
	}
	return Visible(OneLineValue(s))
}

// ConflictLines describes the conflicting fields of an entry in conflict, one per line:
// "label: こちら=local / Asana=server".
func ConflictLines(l i18n.Lang, op outbox.Op) []string {
	vs := conflictValues(l, op)
	lines := make([]string, 0, len(vs))
	for _, v := range vs {
		lines = append(lines, conflictLine(l, v))
	}
	return lines
}

// conflictLine is v as ConflictLines says it.
func conflictLine(l i18n.Lang, v ConflictValue) string {
	switch {
	case v.Note != "":
		return termsafe.String(v.Note)
	case v.Where == WhereGitHub:
		return termsafe.String(tConflictGitHub.F(l, v.Label, v.Mine, v.Theirs))
	}
	return termsafe.String(tConflict.F(l, v.Label, v.Mine, v.Theirs))
}

// conflictValues are the conflicting fields of op as they are written (before termsafe).
func conflictValues(l i18n.Lang, op outbox.Op) []ConflictValue {
	if op.Kind == outbox.KindGitHubSetField { // "Status: こちら=Done / GitHub=In Progress"
		p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](op)
		mine := p.Display
		if p.Value == nil {
			mine = tEmpty.In(l)
		}
		theirs, _ := op.Conflict["display"].(string)
		switch v := op.Conflict["value"]; {
		case v == nil:
			theirs = tEmpty.In(l)
		case theirs == "":
			theirs = fmt.Sprint(v)
		}
		return []ConflictValue{{Label: p.FieldName, Mine: mine, Theirs: theirs, Where: WhereGitHub}}
	}
	if op.Kind == outbox.KindSetCustomField {
		text := func(display string, value any) string {
			if display != "" {
				return OneLineValue(display) // a newline as ⏎ (Issue #187)
			}
			if value == nil {
				return tEmpty.In(l)
			}
			return OneLineValue(fmt.Sprint(value))
		}
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		display, _ := op.Conflict["display"].(string)
		return []ConflictValue{{Label: p.FieldName, Mine: text(p.Display, p.Value),
			Theirs: text(display, op.Conflict["value"]), Where: WhereAsana}}
	}
	if op.Kind == outbox.KindUpdateProjectBrief {
		return briefConflictValues(l, op)
	}
	label := func(k string) string { return FieldLabel(l, k) }
	if op.Kind == outbox.KindUpdateProject {
		label = func(k string) string { return project.FieldLabel(l, k) }
	}
	local := outbox.PayloadFields(op)
	value := func(k string) any { // as read, else as stored (a kind or key this version does not know)
		if v, ok := local[k]; ok {
			return v
		}
		return op.Payload[k]
	}
	keys := slices.Sorted(maps.Keys(op.Conflict))
	vs := make([]ConflictValue, 0, len(keys))
	for _, k := range keys {
		vs = append(vs, ConflictValue{Label: label(k), Mine: fmt.Sprint(value(k)), Theirs: fmt.Sprint(op.Conflict[k]), Where: WhereAsana})
	}
	return vs
}

// DescribeOp is a one-line description of an outbox entry: "task: what it changes"
// (see DescribeChange). Entries whose change already names what they are about (creating
// or duplicating a task, renaming a section) are not prefixed.
func DescribeOp(l i18n.Lang, op outbox.Op) string {
	what := DescribeChange(l, op)
	switch outbox.SubjectOf(op.Kind) {
	case outbox.SubjectNewTask, outbox.SubjectSection, outbox.SubjectTag, outbox.SubjectEnumOption:
		return what // the change names the task, section, tag or option
	}
	name := op.TaskName
	if name == "" {
		name = op.TaskGID
	}
	return tOpOn.F(l, termsafe.String(name), what)
}

// DescribeChange says in a few words, in l, what an outbox entry changes, without naming
// the task (e.g. 「名前を「…」に変更」「コメント「…」」). It is the one vocabulary for outbox
// entries: DescribeOp adds the task, and dropped changes are recorded with it (Discard.Summary;
// the wiring gives it to the store as Store.DescribeChange).
func DescribeChange(l i18n.Lang, op outbox.Op) string {
	return termsafe.String(describeChange(l, op))
}

// DescribeChangeNow is DescribeChange in the language of the moment (i18n.Default()): the
// store keeps a dropped change's summary as it is written (Store.SetDescribeChange,
// design.md 5).
func DescribeChangeNow(op outbox.Op) string { return DescribeChange(i18n.Default(), op) }

func dependencyName(p outbox.Dependency) string {
	if p.DependencyName != "" {
		return p.DependencyName
	}
	return p.Dependency
}

// KindLabel is a task's type as it is shown: the name of its custom type, if it has one,
// else the name of its resource_subtype in l.
func KindLabel(l i18n.Lang, t readmodel.TaskSummary) string {
	if t.ResourceSubtype == "custom" && t.CustomType != nil && t.CustomType.Name != "" {
		return termsafe.String(t.CustomType.Name)
	}
	return termsafe.String(task.SubtypeLabel(l, t.ResourceSubtype))
}

// ReactionsLine shows a comment's reactions in one line, e.g. "👍 2  🎉 1" ("" for none).
// The emoji the user reacted with is marked with "*".
func ReactionsLine(rs []readmodel.Reaction) string {
	parts := make([]string, 0, len(rs))
	for _, r := range rs {
		if r.Count <= 0 {
			continue
		}
		emoji := r.Variant
		if emoji == "" {
			emoji = r.EmojiBase
		}
		mark := ""
		if r.Reacted {
			mark = "*"
		}
		parts = append(parts, fmt.Sprintf("%s%s %d", emoji, mark, r.Count))
	}
	return termsafe.String(strings.Join(parts, "  "))
}

// TaskBadges are short marks for a task in a list: ◆ for a milestone, the approval status
// of an approval task, the custom type and status of a custom one, and how many incomplete
// tasks it waits for.
func TaskBadges(l i18n.Lang, t readmodel.TaskSummary) string {
	var parts []string
	switch t.ResourceSubtype {
	case "milestone":
		parts = append(parts, "◆")
	case "approval":
		status := t.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		parts = append(parts, "["+task.ApprovalLabel(l, status)+"]")
	case task.SubtypeCustom:
		// A custom task type (#59) and its status: "[バグ: 対応中]".
		if label := KindLabel(l, t); t.CustomTypeStatus != nil && t.CustomTypeStatus.Name != "" {
			parts = append(parts, tBadgeType.F(l, label, t.CustomTypeStatus.Name))
		} else {
			parts = append(parts, "["+label+"]")
		}
	}
	if t.OpenDependencies > 0 && !t.Completed {
		parts = append(parts, tBadgeWaits.F(l, t.OpenDependencies))
	}
	if t.WaitingAgents > 0 && !t.Completed { // a local-only task agents wait on (Issue #296)
		parts = append(parts, tBadgeAgentWaits.F(l, t.WaitingAgents))
	}
	return termsafe.String(strings.Join(parts, " "))
}

// TaskBadgeParts are TaskBadges' words without their brackets and without the milestone's
// ◆ (the TUI puts it at the head of the name, openspec tui-charm design-2.md 2 章): an
// approval task's status first (always, "pending" too), then the custom type and status,
// then how many incomplete tasks it waits for ("待ち 1").
func TaskBadgeParts(l i18n.Lang, t readmodel.TaskSummary) []string {
	var parts []string
	switch t.ResourceSubtype {
	case "approval":
		status := t.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		parts = append(parts, task.ApprovalLabel(l, status))
	case task.SubtypeCustom:
		if label := KindLabel(l, t); t.CustomTypeStatus != nil && t.CustomTypeStatus.Name != "" {
			parts = append(parts, tPartType.F(l, label, t.CustomTypeStatus.Name))
		} else {
			parts = append(parts, label)
		}
	}
	if t.OpenDependencies > 0 && !t.Completed {
		parts = append(parts, tPartWaits.F(l, t.OpenDependencies))
	}
	for i, p := range parts {
		parts[i] = termsafe.String(p)
	}
	return parts
}

// ProjectGroup is the heading a project is listed under (ListProjects' order): ★ お気に入り,
// its team, or チームなし.
func ProjectGroup(l i18n.Lang, p readmodel.ProjectView) string {
	switch {
	case p.Favorite:
		return tGroupFavorite.In(l)
	case p.TeamName != "":
		return termsafe.String(p.TeamName)
	case p.TeamGID != "":
		return termsafe.String(p.TeamGID)
	}
	return tGroupNoTeam.In(l)
}

// GoalStatusLabel names a goal's status in l.
func GoalStatusLabel(l i18n.Lang, status string) string {
	switch status {
	case "green":
		return tGoalOnTrack.In(l)
	case "yellow":
		return tGoalAtRisk.In(l)
	case "red":
		return tGoalOffTrack.In(l)
	case "achieved":
		return tGoalAchieved.In(l)
	case "partial":
		return tGoalPartial.In(l)
	case "missed":
		return tGoalMissed.In(l)
	case "dropped":
		return tGoalDropped.In(l)
	case "":
		return tGoalUnset.In(l)
	}
	return termsafe.String(status)
}

// goalMetricPercent is the progress in whole percent, rounded down: computed as (current - initial)
// * 100 / span so that e.g. 29 of 100 is 29 (29/100*100 is 28.999…), with a margin for
// what is left of the rounding.
func goalMetricPercent(m *readmodel.GoalMetric) (int, bool) {
	if _, ok := m.Progress(); !ok {
		return 0, false
	}
	start := 0.0
	if m.Initial != nil {
		start = *m.Initial
	}
	pct := math.Floor((*m.Current-start)*100/(*m.Target-start) + 1e-9)
	if math.IsNaN(pct) {
		return 0, false
	}
	return int(math.Max(0, math.Min(100, pct))), true
}

// GoalMetricText describes a goal metric's progress, e.g. "40 / 100（40%）".
func GoalMetricText(l i18n.Lang, m *readmodel.GoalMetric) string {
	if m == nil {
		return ""
	}
	num := func(v *float64) string {
		if v == nil {
			return ""
		}
		x := *v
		if m.Kind == "percentage" {
			x *= 100 // Asana keeps a percentage as a fraction (1 is 100%)
		}
		s := strconv.FormatFloat(x, 'f', max(0, min(m.Precision, 6)), 64)
		switch m.Kind {
		case "percentage":
			return s + "%"
		case "currency":
			return strings.TrimSpace(m.Currency + " " + s)
		}
		return s
	}
	cur := m.Display
	if cur == "" || (m.Kind == "percentage" && m.Current != nil) {
		// Asana's display of a percentage is "0%" in a GET but "0.00" in other answers
		// (#31): build it from the value instead.
		cur = num(m.Current)
	}
	text := cur
	if t := num(m.Target); t != "" {
		text = strings.TrimSpace(cur + " / " + t)
	}
	if pct, ok := goalMetricPercent(m); ok {
		text += tGoalPercent.F(l, pct)
	}
	return termsafe.String(text)
}

func clip(s string, n int) string {
	s = oneline.String(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// intOf reads a whole number from an outbox payload (JSON numbers decode as float64).
func intOf(v any) int {
	switch n := v.(type) {
	case float64:
		// int(NaN) and out-of-range conversions are platform-dependent in Go.
		if math.IsNaN(n) || n > math.MaxInt32 || n < math.MinInt32 {
			return 0
		}
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

// BriefConflictLines describes a brief change in conflict (#60): how the brief is here and
// in Asana, one line for the title and one for the text (or that it was deleted or made
// there). The conflict holds Asana's brief as the base does: state, title, text.
func BriefConflictLines(l i18n.Lang, op outbox.Op) []string {
	vs := briefConflictValues(l, op)
	lines := make([]string, 0, len(vs))
	for _, v := range vs {
		lines = append(lines, conflictLine(l, v))
	}
	return lines
}

// briefConflictValues are the fields of BriefConflictLines.
func briefConflictValues(l i18n.Lang, op outbox.Op) []ConflictValue {
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op)
	del := p.Delete
	local := func(v *string) string {
		if del {
			return tBriefDeleted.In(l)
		}
		return clip(outbox.Str(v), 60)
	}
	if str(op.Conflict, "state") != readmodel.BriefAvailable {
		return []ConflictValue{{Label: tBriefLabel.In(l), Mine: local(p.Title), Theirs: tBriefGoneThere.In(l), Where: WhereAsana}}
	}
	var vs []ConflictValue
	// a change sends only what it changes (nil: not changed)
	if del || p.Title != nil && *p.Title != str(op.Conflict, "title") {
		vs = append(vs, ConflictValue{Label: tBriefTitleLabel.In(l), Mine: local(p.Title), Theirs: clip(str(op.Conflict, "title"), 60), Where: WhereAsana})
	}
	if del || p.Text != nil && *p.Text != str(op.Conflict, "text") {
		vs = append(vs, ConflictValue{Label: tBriefLabel.In(l), Mine: local(p.Text), Theirs: clip(str(op.Conflict, "text"), 60), Where: WhereAsana})
	}
	if len(vs) == 0 {
		vs = append(vs, ConflictValue{Note: tBriefBothDiffer.In(l), Where: WhereAsana})
	}
	return vs
}
