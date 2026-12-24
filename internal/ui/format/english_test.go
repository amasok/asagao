package format

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// In English, no display name has a Japanese character (#184 段 6, design.md 7): the data
// is made with ASCII names, so whatever Japanese shows is asagao's own words.
func TestEnglishHasNoJapanese(t *testing.T) {
	en := i18n.En
	check := func(what string, got ...string) {
		t.Helper()
		for _, s := range got {
			if i18n.HasJapanese(s) {
				t.Errorf("%s: %q has Japanese", what, s)
			}
		}
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	for _, s := range StatusTypes {
		check("StatusLabel "+s.Value, StatusLabel(en, s.Value))
	}
	for _, st := range []outbox.State{outbox.StatePending, outbox.StateConflict, outbox.StateFailed, outbox.StateSending} {
		s := string(st)
		check("OpStateLabel "+s, OpStateLabel(en, st))
		for _, verify := range []bool{false, true} {
			op := outbox.Op{State: st, Verify: verify}
			check("OpLabel "+s, OpLabel(en, op))
			h, text := OpNote(en, op)
			check("OpNote "+s, h, text)
			op.LastError = "timeout"
			h, text = OpNote(en, op)
			check("OpNote with an error "+s, h, text)
		}
	}
	check("VerifyNote", VerifyNote(en))
	check("BriefForbiddenMessage", BriefForbiddenMessage(en), i18n.Message(en, ErrBriefForbidden))
	check("DiscardHeadings", DiscardHeadings(en)...)
	check("AccountChangedHelp", AccountChangedHelp(en, 3, "asagao reset"))
	for k := range fieldLabels {
		check("FieldLabel "+k, FieldLabel(en, k))
	}
	for _, s := range []string{"green", "yellow", "red", "achieved", "partial", "missed", "dropped", ""} {
		check("GoalStatusLabel "+s, GoalStatusLabel(en, s))
	}
	f := func(v float64) *float64 { return &v }
	check("GoalMetricText", GoalMetricText(en, &readmodel.GoalMetric{Kind: "number", Current: f(40), Target: f(100)}),
		GoalMetricText(en, &readmodel.GoalMetric{Kind: "percentage", Current: f(0.4), Target: f(1)}))
	check("ProjectGroup", ProjectGroup(en, readmodel.ProjectView{Favorite: true}), ProjectGroup(en, readmodel.ProjectView{}))
	for _, ty := range []string{readmodel.CFEnum, readmodel.CFMultiEnum, readmodel.CFNumber, readmodel.CFDate, readmodel.CFPeople, readmodel.CFText} {
		check("FieldTypeName "+ty, FieldTypeName(en, ty))
	}
	check("FieldValueShown", FieldValueShown(en, "", 0), FieldValueShown(en, "abcdef", 3))

	// Tasks in a list.
	for _, tk := range []readmodel.TaskSummary{
		{ResourceSubtype: "milestone", OpenDependencies: 2},
		{ResourceSubtype: "approval"},
		{ResourceSubtype: "approval", ApprovalStatus: "approved"},
		{ResourceSubtype: "custom"},
		{ResourceSubtype: "custom", CustomType: &readmodel.CustomTypeRef{Name: "Bug"}, CustomTypeStatus: &readmodel.CustomTypeStatusView{Name: "Open"}},
		{ResourceSubtype: "default_task"},
	} {
		check("TaskBadges "+tk.ResourceSubtype, TaskBadges(en, tk), KindLabel(en, tk))
	}

	// What every kind of outbox entry changes, with an empty payload and with a full one.
	full := map[string]any{
		"name": "N", "text": "T", "title": "Title", "parent": "1", "parent_name": "P", "section_name": "S",
		"insert_before": "2", "tag_name": "Tag", "user_name": "U", "project_name": "Proj",
		"field_name": "Priority", "display": "High", "value": "1", "status_type": "at_risk",
		"read": true, "completed": false, "start_on": "", "due_on": "2026-12-31", "assignee": "",
		"notes": "x", "html_notes": "<body>x</body>", "liked": false, "resource_subtype": "milestone",
		"approval_status": "approved", "custom_type": "c", "custom_type_status_option": "o",
		"color": "", "owner": "", "dependency_name": "D", "duration_minutes": 90.0, "entered_on": "2026-12-01",
		"repo": "o/r", "number": 3.0, "delete": false,
	}
	for _, k := range outbox.AllKinds() {
		for _, p := range []map[string]any{{}, full} {
			for _, base := range []map[string]any{nil, {"name": "Old", "state": readmodel.BriefAvailable}} {
				op := outbox.Op{Kind: k, TaskName: "Task", Payload: p, Base: base, State: outbox.StateConflict,
					Conflict: map[string]any{"name": "Other", "value": nil, "state": "none"}}
				check("DescribeOp "+string(k), DescribeOp(en, op), DescribeChange(en, op))
				check("ConflictLines "+string(k), ConflictLines(en, op)...)
				d := readmodel.Discard{Kind: k, TaskName: "Task", Payload: p}
				for _, reason := range []string{"", "github_item_gone", "github_option_gone", readmodel.DiscardReasonGitHubLoggedOut,
					readmodel.DiscardReasonGitHubAccountChanged, readmodel.DiscardReasonReset, readmodel.DiscardReasonResetReturned, readmodel.DiscardReasonRejected} {
					d.Reason = reason
					check("DiscardLine "+string(k)+" "+reason, DiscardLine(en, d), DiscardHeading(en, d), GitHubDiscardReason(en, reason))
				}
				for _, dt := range DiscardDetails(en, d, func(h string) string { return "md " + h }) {
					check("DiscardDetails "+string(k), dt.Label, dt.Text)
				}
			}
		}
	}
	for _, p := range []map[string]any{{"delete": true}, {"title": "A", "text": "B"}, {"title": "same"}} {
		for _, c := range []map[string]any{{"state": "none"}, {"state": readmodel.BriefAvailable, "title": "C", "text": "D"}, {"state": readmodel.BriefAvailable, "title": "same"}} {
			check("BriefConflictLines", BriefConflictLines(en, outbox.Op{Kind: outbox.KindUpdateProjectBrief, Payload: p, Conflict: c})...)
		}
	}

	// The local-only data and its threads.
	for a := range deskActions {
		check("DescribeDeskActivity "+string(a), DescribeDeskActivity(en, readmodel.DeskActivity{Action: string(a), Name: "Step"}))
	}
	for a := range deskVerbs {
		verb, note := DeskActivityVerb(en, string(a))
		check("DeskActivityVerb "+string(a), verb, note)
	}
	for _, by := range []string{desk.ByTUI, desk.ByCLI, desk.ByCLIAgent, desk.BySystem, desk.ByMCP, "mcp:claude-code", ""} {
		check("DeskActor "+by, DeskActor(en, by), ThreadWho(en, by), ThreadHeading(en, by, "2026-12-03T15:04:05Z", "desk:1", time.UTC),
			NotAuthor(en, by, true, true), NotAuthor(en, by, false, true), NotAuthor(en, by, true, false), NotAuthor(en, by, false, false))
	}
	for _, s := range []string{"sending", "done", "maybe", "returned"} {
		check("ThreadSent "+s, ThreadSent(en, s, "2026-12-03T15:04:05Z", desk.ByTUI, time.UTC))
	}

	// GitHub.
	for _, v := range []readmodel.GitHubView{
		{SyncedAt: now.Add(-3 * time.Minute)},
		{LoginProblem: true},
		{SyncedAt: now.Add(-time.Hour), PausedUntil: now.Add(time.Hour)},
		{},
		{SyncedAt: now.Add(-time.Hour), Error: "x", AskedAt: now},
	} {
		text, _ := GitHubFreshness(en, v, time.Time{}, now)
		check("GitHubFreshness", text)
	}
	check("PRFieldMismatch", PRFieldMismatch(en, &readmodel.PRFieldMismatch{
		OnlyLinked: []string{"https://github.com/o/r/pull/1"}, MoreLinked: 2, OnlyInField: []string{"https://github.com/o/r/pull/2"}}))
	check("OutsiderMark", OutsiderMark(en))
	at := now.Add(-time.Hour)
	d := readmodel.PullDetail{
		PullSummary: readmodel.PullSummary{ID: "gh:a", Repo: "o/r", Number: 1, Title: "Fix", State: "open", Author: "me",
			Branch: "b", CI: "failure", External: true, Requested: []ghmodel.Request{{Login: "ann"}}},
		Tasks: []string{"1"},
		ReviewBodies: []ghmodel.ReviewBody{{Author: "bob", State: "approved", Body: "ok", SubmittedAt: at},
			{Author: "eve", State: "changes_requested", Body: "no\nmore", External: true}},
		Threads: []ghmodel.Thread{{Path: "a.go", Line: 3, Resolved: true, Comments: []ghmodel.Comment{{Author: "bob", Body: "x", CreatedAt: at}}},
			{Path: "b.go", Outdated: true, Comments: []ghmodel.Comment{{Author: "eve", Body: "y", CreatedAt: at, External: true}}}},
		DetailsFetchedAt: "2026-12-01T09:00:00Z", Omitted: 4,
	}
	for _, all := range []bool{false, true} {
		check("PullReviewLines", PullReviewLines(en, d, map[string]string{"1": "Task"}, all)...)
	}
	d.DetailsFetchedAt, d.UnresolvedThreads = "", 3
	check("PullReviewLines not fetched", PullReviewLines(en, d, nil, false)...)
	for _, rv := range Reviewers(en, d.PullSummary) {
		check("Reviewers", rv.Label)
	}
}

// Asana's values (and GitHub's) are shown as they are, in either language: a state or a
// status this version does not know, a custom type's name, a recorded summary.
func TestEnglishKeepsAsanasValues(t *testing.T) {
	en := i18n.En
	for _, c := range []struct{ what, got, want string }{
		{"StatusLabel", StatusLabel(en, "new_status"), "new_status"},
		{"OpStateLabel", OpStateLabel(en, "new_state"), "new_state"},
		{"GoalStatusLabel", GoalStatusLabel(en, "blue"), "blue"},
		{"FieldTypeName", FieldTypeName(en, "formula"), "formula"},
		{"FieldValueShown", FieldValueShown(en, "高", 0), "高"},
		{"KindLabel", KindLabel(en, readmodel.TaskSummary{ResourceSubtype: "custom", CustomType: &readmodel.CustomTypeRef{Name: "バグ"}}), "バグ"},
		{"ProjectGroup", ProjectGroup(en, readmodel.ProjectView{TeamName: "開発"}), "開発"},
		{"DeskActor", DeskActor(en, "someone"), "someone"},
		{"DescribeChange of a newer kind", DescribeChange(en, outbox.Op{Kind: "from_the_future"}), "from_the_future"},
		{"DescribeOp", DescribeOp(en, outbox.Op{Kind: outbox.KindDeleteTask, TaskName: "牛乳"}), "牛乳: Delete the task"},
		{"DescribeChange", DescribeChange(en, outbox.Op{Kind: outbox.KindAddTag, Payload: map[string]any{"tag_name": "急ぎ"}}), `Add tag "急ぎ"`},
		{"DiscardLine", DiscardLine(en, readmodel.Discard{TaskName: "牛乳", Summary: "名前の変更", Reason: readmodel.DiscardReasonReset}),
			`"牛乳": 名前の変更 (dropped by a reset)`},
		{"TaskBadges", TaskBadges(en, readmodel.TaskSummary{ResourceSubtype: "custom", CustomType: &readmodel.CustomTypeRef{Name: "バグ"},
			CustomTypeStatus: &readmodel.CustomTypeStatusView{Name: "対応中"}}), "[バグ: 対応中]"},
		{"ConflictLines", strings.Join(ConflictLines(en, outbox.Op{Kind: outbox.KindSetCustomField,
			Payload: map[string]any{"field_name": "優先度", "display": "中", "value": "1"}, Conflict: map[string]any{"value": nil}}), "|"),
			"優先度: here=中 / Asana=(empty)"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.what, c.got, c.want)
		}
	}
}

// Japanese is what it was: the default language of the texts did not change.
func TestJapaneseIsUnchanged(t *testing.T) {
	ja := i18n.Ja
	for _, c := range []struct{ what, got, want string }{
		{"DescribeChange", DescribeChange(ja, outbox.Op{Kind: outbox.KindCreateEnumOption, Payload: map[string]any{"field_name": "F", "name": "O"}}),
			"カスタムフィールド「F」に選択肢「O」を追加"},
		{"DescribeChange en", DescribeChange(i18n.En, outbox.Op{Kind: outbox.KindCreateEnumOption, Payload: map[string]any{"field_name": "F", "name": "O"}}),
			`Add option "O" to custom field "F"`},
		{"DescribeChange update_task en", DescribeChange(i18n.En, outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"completed": true, "due_on": ""}}),
			"Mark complete, remove the due date"},
		{"DescribeChange update_project en", DescribeChange(i18n.En, outbox.Op{Kind: outbox.KindUpdateProject, Payload: map[string]any{"due_on": "2026-12-31"}}),
			"Project: set the due date to 2026-12-31"},
		{"DeskActivityVerb", func() string { v, n := DeskActivityVerb(ja, string(desk.ActionCreateProject)); return v + n }(), "作成(プロジェクト)"},
		{"GoalMetricText", GoalMetricText(ja, &readmodel.GoalMetric{Kind: "number", Current: ptr(1.0), Target: ptr(4.0)}), "1 / 4（25%）"},
		{"GoalMetricText en", GoalMetricText(i18n.En, &readmodel.GoalMetric{Kind: "number", Current: ptr(1.0), Target: ptr(4.0)}), "1 / 4 (25%)"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.what, c.got, c.want)
		}
	}
}

func ptr(v float64) *float64 { return &v }
