// Package format holds human-readable (Japanese) UI labels and descriptions of outbox
// entries, dropped changes, status updates, and task badges, shared by the TUI, CLI,
// and MCP server.
package format

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// StatusTypes are the status values of a project status update, with Japanese labels.
var StatusTypes = []struct{ Value, Label string }{
	{"on_track", "順調"}, {"at_risk", "要注意"}, {"off_track", "遅れ"}, {"on_hold", "保留"}, {"complete", "完了"},
}

// StatusLabel returns the Japanese label of a status type.
func StatusLabel(t string) string {
	for _, s := range StatusTypes {
		if s.Value == t {
			return s.Label
		}
	}
	return termsafe.String(t)
}

// VerifyNote tells the user that an entry being checked against Asana needs nothing from them.
const VerifyNote = "操作は不要です。次の同期で自動的に確認します"

// BriefForbiddenMessage says that Asana does not let us read or change one project's
// brief (it answered 403; BriefUnavailable).
const BriefForbiddenMessage = "このプロジェクトのブリーフは、Asana が読み書きを許していません (403。権限がないか、API がプレビューのため)。概要を開き直すと、もう一度確かめます"

// OpStateLabel is the Japanese name of an outbox entry's state.
func OpStateLabel(state string) string {
	switch state {
	case outbox.StatePending:
		return "未送信"
	case outbox.StateConflict:
		return "競合"
	case outbox.StateFailed:
		return "失敗"
	case outbox.StateSending:
		return "送信中"
	}
	return termsafe.String(state)
}

// OpLabel is OpStateLabel, except that a queued entry Asana may already have applied
// (Verify: Push checks Asana by itself before sending it again) is "自動確認中".
func OpLabel(op outbox.Op) string {
	if op.State == outbox.StatePending && op.Verify {
		return "自動確認中"
	}
	return OpStateLabel(op.State)
}

// OpNote is the note to show under an entry ("" for none): heading is "エラー" for a
// failed entry and "状況" otherwise. An entry being checked always gets a note saying
// that the user does not need to do anything.
func OpNote(op outbox.Op) (heading, text string) {
	if op.State == outbox.StateFailed {
		return "エラー", termsafe.String(op.LastError)
	}
	text = op.LastError
	if op.Verify {
		if text == "" {
			text = "Asana への反映を自動で確認しています"
		}
		text += "。" + VerifyNote
	}
	if text == "" {
		return "", ""
	}
	return "状況", termsafe.String(text)
}

// DiscardNotice heads the one-time notice about changes dropped because what they changed
// (a task, or its section, project, tag...) was deleted in Asana (see PendingDiscards).
const DiscardNotice = "Asana で削除されたものへの変更を破棄しました"

// DiscardReturnedNotice heads the notice about sends of local-only tasks that Asana
// refused: they went back to the desk (Discard.ReturnedToDesk), nothing is lost.
const DiscardReturnedNotice = "Asana が受け付けなかったので、手元に戻しました"

// DiscardChangedNotice heads the notice about custom field changes written with a confirm
// token and dropped because Asana's value changed after it was confirmed (Issue #165).
const DiscardChangedNotice = "確かめたあとで Asana の値が変わっていたので、送らずに破棄しました"

// DiscardHeadings are the headings, in the order they are told.
var DiscardHeadings = []string{DiscardNotice, DiscardChangedNotice, DiscardReturnedNotice}

// DiscardHeading is the heading a dropped change is told under: DiscardReturnedNotice for
// a send that went back to the desk, DiscardChangedNotice for a confirmed custom field
// change whose value changed in Asana, DiscardNotice for the others.
func DiscardHeading(d readmodel.Discard) string {
	switch {
	case d.ReturnedToDesk():
		return DiscardReturnedNotice
	case d.ConfirmedBeforeChanged():
		return DiscardChangedNotice
	}
	return DiscardNotice
}

// DiscardLine describes one dropped change: 「task」: what it changed (and, for an unsent
// change deleted by a reset, that it was). A change recorded without a summary (a store
// opened without Store.DescribeChange) is described from its kind and payload.
func DiscardLine(d readmodel.Discard) string {
	s := d.Summary
	if s == "" {
		s = describeChange(outbox.Op{Kind: d.Kind, TaskGID: d.TaskGID, Payload: d.Payload})
	}
	if d.TaskName != "" {
		s = "「" + d.TaskName + "」: " + s
	}
	switch {
	case GitHubDiscardReason(d.Reason) != "":
		s += "（" + GitHubDiscardReason(d.Reason) + "）"
	case d.Reason == readmodel.DiscardReasonResetReturned:
		s += "（初期化で破棄。手元に戻しました）"
	case d.Reason == readmodel.DiscardReasonRejected:
		s += "（Asana が受け付けなかったため、手元に戻しました）"
	case d.IsReset():
		s += "（初期化で破棄）"
	case d.ConfirmedBeforeChanged():
		s += "（" + d.Reason + "）"
	}
	return termsafe.String(s)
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
func DiscardDetails(d readmodel.Discard, toMarkdown func(html string) string) []DiscardDetail {
	var out []DiscardDetail
	add := func(label, v string) {
		if v != "" {
			out = append(out, DiscardDetail{label, termsafe.String(v)})
		}
	}
	// addRich prefers the rich text (html) as Markdown over the plain text.
	addRich := func(label, text, html string) {
		if html != "" {
			if md := strings.TrimSpace(toMarkdown(html)); md != "" {
				out = append(out, DiscardDetail{label + "（Markdown）", termsafe.String(md)})
				return
			}
		}
		add(label, text)
	}
	op := outbox.Op{Kind: d.Kind, Payload: d.Payload} // what is read of it, whatever this version can send
	switch d.Kind {
	case outbox.KindAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
		addRich("コメント", p.Text, p.HTMLText)
	case outbox.KindUpdateStory:
		p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
		addRich("コメント", p.Text, p.HTMLText)
	case outbox.KindCreateStatus:
		p, _ := outbox.BestEffortPayload[outbox.CreateStatus](op)
		add("タイトル", p.Title)
		addRich("本文", p.Text, p.HTMLText)
	case outbox.KindUploadAttachment:
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		add("ファイルのコピー", p.Path)
	case outbox.KindCreateTask:
		p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
		add("名前", p.Name)
		addRich("説明", outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateTask:
		p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
		add("名前", outbox.Str(p.Name))
		addRich("説明", outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateProject:
		p, _ := outbox.BestEffortPayload[outbox.UpdateProject](op)
		addRich("説明", outbox.Str(p.Notes), outbox.Str(p.HTMLNotes))
	case outbox.KindUpdateProjectBrief:
		p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op)
		add("ブリーフのタイトル", outbox.Str(p.Title))
		addRich("ブリーフ", outbox.Str(p.Text), outbox.Str(p.HTMLText))
	}
	return out
}

// AccountChangedHelp explains a sync stopped because the logged-in Asana account is not
// the one the local data belongs to (sync.ErrAccountChanged): what happened, how many
// changes of the previous account are unsent, and the two ways out. resetHow says how to
// reset in the caller's UI (e.g. "asagao reset").
func AccountChangedHelp(unsent int, resetHow string) string {
	return fmt.Sprintf("ログイン中の Asana アカウントが、ローカルのデータを同期したアカウントと違うため、同期を止めています"+
		"（前のアカウントの未送信の変更: %d 件）。前のアカウントでログインし直せば、そのまま送られます（asagao auth login）。"+
		"新しいアカウントで使うなら、ローカルのデータを初期化してください（%s。未送信の変更は消す前に自動でバックアップします）", unsent, resetHow)
}

// FieldLabel is the label of an update_task field ("" for unknown keys).
func FieldLabel(k string) string {
	return map[string]string{"completed": "完了", "name": "名前", "notes": "説明", "due_on": "期日", "start_on": "開始日", "assignee": "担当者",
		"liked": "いいね", "resource_subtype": "種類", "approval_status": "承認",
		"custom_type": "カスタムタイプ", "custom_type_status_option": "ステータス"}[k]
}

// ConflictLines describes the conflicting fields of an entry in conflict, one per line:
// "label: こちら=local / Asana=server".
func ConflictLines(op outbox.Op) []string {
	if op.Kind == outbox.KindGitHubSetField { // "Status: こちら=Done / GitHub=In Progress"
		p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](op)
		mine := p.Display
		if p.Value == nil {
			mine = "（空）"
		}
		theirs, _ := op.Conflict["display"].(string)
		switch v := op.Conflict["value"]; {
		case v == nil:
			theirs = "（空）"
		case theirs == "":
			theirs = fmt.Sprint(v)
		}
		return []string{termsafe.String(fmt.Sprintf("%s: こちら=%s / GitHub=%s", p.FieldName, mine, theirs))}
	}
	if op.Kind == outbox.KindSetCustomField {
		text := func(display string, value any) string {
			if display != "" {
				return display
			}
			if value == nil {
				return "（空）"
			}
			return fmt.Sprint(value)
		}
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		display, _ := op.Conflict["display"].(string)
		return []string{termsafe.String(fmt.Sprintf("%s: こちら=%s / Asana=%s", p.FieldName,
			text(p.Display, p.Value), text(display, op.Conflict["value"])))}
	}
	if op.Kind == outbox.KindUpdateProjectBrief {
		return BriefConflictLines(op)
	}
	label := FieldLabel
	if op.Kind == outbox.KindUpdateProject {
		label = func(k string) string { return project.FieldLabel(i18n.Ja, k) }
	}
	local := outbox.PayloadFields(op)
	value := func(k string) any { // as read, else as stored (a kind or key this version does not know)
		if v, ok := local[k]; ok {
			return v
		}
		return op.Payload[k]
	}
	keys := slices.Sorted(maps.Keys(op.Conflict))
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, termsafe.String(fmt.Sprintf("%s: こちら=%v / Asana=%v", label(k), value(k), op.Conflict[k])))
	}
	return lines
}

// DescribeOp is a one-line description of an outbox entry: "task: what it changes"
// (see DescribeChange). Entries whose change already names what they are about (creating
// or duplicating a task, renaming a section) are not prefixed.
func DescribeOp(op outbox.Op) string {
	what := DescribeChange(op)
	switch outbox.SubjectOf(op.Kind) {
	case outbox.SubjectNewTask, outbox.SubjectSection, outbox.SubjectTag, outbox.SubjectEnumOption:
		return what // the change names the task, section, tag or option
	}
	name := op.TaskName
	if name == "" {
		name = op.TaskGID
	}
	return termsafe.String(name) + ": " + what
}

// DescribeChange says in a few words what an outbox entry changes, without naming the
// task (e.g. 「名前を「…」に変更」「コメント「…」」). It is the one vocabulary for outbox
// entries: DescribeOp adds the task, and dropped changes are recorded with it (Discard.Summary;
// the wiring gives it to the store as Store.DescribeChange).
func DescribeChange(op outbox.Op) string {
	return termsafe.String(describeChange(op))
}

func dependencyName(p outbox.Dependency) string {
	if p.DependencyName != "" {
		return p.DependencyName
	}
	return p.Dependency
}

// KindLabel is a task's type as it is shown: the name of its custom type, if it has one,
// else the Japanese name of its resource_subtype.
func KindLabel(t readmodel.TaskSummary) string {
	if t.ResourceSubtype == "custom" && t.CustomType != nil && t.CustomType.Name != "" {
		return termsafe.String(t.CustomType.Name)
	}
	return termsafe.String(task.SubtypeLabel(i18n.Ja, t.ResourceSubtype))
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
func TaskBadges(t readmodel.TaskSummary) string {
	var parts []string
	switch t.ResourceSubtype {
	case "milestone":
		parts = append(parts, "◆")
	case "approval":
		status := t.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		parts = append(parts, "["+task.ApprovalLabel(i18n.Ja, status)+"]")
	case task.SubtypeCustom:
		// A custom task type (#59) and its status: "[バグ: 対応中]".
		if label := KindLabel(t); t.CustomTypeStatus != nil && t.CustomTypeStatus.Name != "" {
			parts = append(parts, "["+label+": "+t.CustomTypeStatus.Name+"]")
		} else {
			parts = append(parts, "["+label+"]")
		}
	}
	if t.OpenDependencies > 0 && !t.Completed {
		parts = append(parts, fmt.Sprintf("[待ち%d]", t.OpenDependencies))
	}
	return termsafe.String(strings.Join(parts, " "))
}

// ProjectGroup is the heading a project is listed under (ListProjects' order): ★ お気に入り,
// its team, or チームなし.
func ProjectGroup(p readmodel.ProjectView) string {
	switch {
	case p.Favorite:
		return "★ お気に入り"
	case p.TeamName != "":
		return termsafe.String(p.TeamName)
	case p.TeamGID != "":
		return termsafe.String(p.TeamGID)
	}
	return "チームなし"
}

// GoalStatusLabel names a goal's status in Japanese.
func GoalStatusLabel(status string) string {
	switch status {
	case "green":
		return "順調"
	case "yellow":
		return "要注意"
	case "red":
		return "遅れ"
	case "achieved":
		return "達成"
	case "partial":
		return "一部達成"
	case "missed":
		return "未達"
	case "dropped":
		return "中止"
	case "":
		return "未設定"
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
func GoalMetricText(m *readmodel.GoalMetric) string {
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
		text += "（" + strconv.Itoa(pct) + "%）"
	}
	return termsafe.String(text)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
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
func BriefConflictLines(op outbox.Op) []string {
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	p, _ := outbox.BestEffortPayload[outbox.UpdateProjectBrief](op)
	del := p.Delete
	local := func(v *string) string {
		if del {
			return "（削除）"
		}
		return clip(outbox.Str(v), 60)
	}
	if str(op.Conflict, "state") != readmodel.BriefAvailable {
		return []string{termsafe.String("ブリーフ: こちら=" + local(p.Title) + " / Asana=（ブリーフがありません。削除されています）")}
	}
	var lines []string
	// a change sends only what it changes (nil: not changed)
	if del || p.Title != nil && *p.Title != str(op.Conflict, "title") {
		lines = append(lines, termsafe.String(fmt.Sprintf("ブリーフのタイトル: こちら=%s / Asana=%s", local(p.Title), clip(str(op.Conflict, "title"), 60))))
	}
	if del || p.Text != nil && *p.Text != str(op.Conflict, "text") {
		lines = append(lines, termsafe.String(fmt.Sprintf("ブリーフ: こちら=%s / Asana=%s", local(p.Text), clip(str(op.Conflict, "text"), 60))))
	}
	if len(lines) == 0 {
		lines = append(lines, "ブリーフ: Asana でも変更されています")
	}
	return lines
}
