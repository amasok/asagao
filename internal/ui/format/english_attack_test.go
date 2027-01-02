package format

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The English sentences are put together right: the order of the arguments, the capital
// letter of an update, the separator of the parts, and the words of an empty payload.
func TestEnglishSentencesAttack(t *testing.T) {
	en, ja := i18n.En, i18n.Ja
	describe := func(l i18n.Lang, k outbox.Kind, p, base map[string]any) string {
		return DescribeChange(l, outbox.Op{Kind: k, Payload: p, Base: base})
	}
	for _, c := range []struct {
		what      string
		k         outbox.Kind
		p, base   map[string]any
		en, jaWas string
	}{
		{"parts joined and capitalized", outbox.KindUpdateTask, map[string]any{"completed": false, "start_on": "2026-01-01", "assignee": ""},
			nil, "Mark incomplete, set the start date to 2026-01-01, unassign", "未完了に戻す、開始日を 2026-01-01 に変更、担当者を外す"},
		{"update_task type and approval", outbox.KindUpdateTask, map[string]any{"liked": true, "approval_status": "approved", "resource_subtype": "milestone"},
			nil, `Like, set the type to "Milestone", set the approval to "Approved"`, "いいね、種類を「マイルストーン」に変更、承認を「承認済み」に変更"},
		{"custom type says the type once", outbox.KindUpdateTask, map[string]any{"custom_type": "c", "resource_subtype": "custom"},
			nil, "Set the type to a custom type", "種類をカスタムタイプに変更"},
		{"empty update_task", outbox.KindUpdateTask, map[string]any{}, nil, "", ""},
		{"html notes only", outbox.KindUpdateTask, map[string]any{"html_notes": "x"}, nil, "Change the description", "説明の変更"},
		{"tag two parts", outbox.KindUpdateTag, map[string]any{"name": "N", "color": "red"}, map[string]any{"name": "Old"},
			`Tag "Old": rename to "N", set the color to red`, "タグ「Old」の名前を「N」に変更、色を red に変更"},
		{"tag color removed", outbox.KindUpdateTag, map[string]any{"color": ""}, map[string]any{"name": "Old"},
			`Tag "Old": set the color to none`, "タグ「Old」の色を なし に変更"},
		{"project two parts", outbox.KindUpdateProject, map[string]any{"due_on": "2026-12-31", "color": "red"}, nil,
			"Project: set the due date to 2026-12-31, set the color to red", "プロジェクトの期日を 2026-12-31 に変更、色を red に変更"},
		{"project owner removed", outbox.KindUpdateProject, map[string]any{"owner": ""}, nil, "Project: remove the owner", "プロジェクトのオーナーを外す"},
		{"project notes and html", outbox.KindUpdateProject, map[string]any{"html_notes": "x", "notes": "x"}, nil, "Project: change the description", "プロジェクトの説明の変更"},
		{"option: field first in ja, option first in en", outbox.KindCreateEnumOption, map[string]any{"field_name": "F", "name": "O"}, nil,
			`Add option "O" to custom field "F"`, "カスタムフィールド「F」に選択肢「O」を追加"},
		{"rename section of", outbox.KindRenameSection, map[string]any{"name": "New"}, map[string]any{"name": "Old"},
			`Rename section "Old" to "New"`, "セクション名を「Old」から「New」に変更"},
		{"github issue: repo and title swapped in en", outbox.KindGitHubCreateIssue, map[string]any{"repo": "o/r", "title": "T"}, nil,
			`Create issue "T" in o/r on GitHub`, "GitHub の o/r に Issue「T」を作成"},
		{"github add", outbox.KindGitHubAddToProject, map[string]any{"repo": "o/r", "number": 3.0}, nil,
			"Add o/r#3 to the project on GitHub", "GitHub の o/r#3 を Project に追加"},
		{"github comment", outbox.KindGitHubAddComment, map[string]any{"repo": "o/r", "number": 3.0, "body": "x"}, nil,
			"Comment → o/r#3", "コメント → o/r#3"},
		{"time", outbox.KindAddTimeEntry, map[string]any{"duration_minutes": 90.0, "entered_on": "2026-12-01"}, nil,
			"Log time 1h30m (2026-12-01)", ""},
	} {
		if got := describe(en, c.k, c.p, c.base); got != c.en {
			t.Errorf("%s (en) = %q, want %q", c.what, got, c.en)
		}
		if c.jaWas != "" {
			if got := describe(ja, c.k, c.p, c.base); got != c.jaWas {
				t.Errorf("%s (ja) = %q, want %q", c.what, got, c.jaWas)
			}
		}
	}
}

// ConflictLines and the dropped changes, one by one, in both languages.
func TestEnglishConflictAndDiscardAttack(t *testing.T) {
	en, ja := i18n.En, i18n.Ja
	op := outbox.Op{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field_name": "Pri", "display": "High", "value": "1"},
		Conflict: map[string]any{"value": "x", "display": "Low"}}
	if got := strings.Join(ConflictLines(en, op), "|"); got != "Pri: here=High / Asana=Low" {
		t.Errorf("en conflict: %q", got)
	}
	if got := strings.Join(ConflictLines(ja, op), "|"); got != "Pri: こちら=High / Asana=Low" {
		t.Errorf("ja conflict: %q", got)
	}
	for _, c := range []struct {
		d      readmodel.Discard
		en, ja string
	}{
		{readmodel.Discard{Kind: outbox.KindDeleteTask, TaskName: "T", Reason: readmodel.DiscardReasonRejected},
			`"T": Delete the task (Asana did not take it; back on the desk)`, "「T」: タスクの削除（Asana が受け付けなかったため、ローカルに戻しました）"},
		{readmodel.Discard{Kind: outbox.KindDeleteTask, TaskName: "T", Reason: readmodel.DiscardReasonResetReturned},
			`"T": Delete the task (dropped by a reset; back on the desk)`, "「T」: タスクの削除（初期化で破棄。ローカルに戻しました）"},
		{readmodel.Discard{Kind: outbox.KindDeleteTask, TaskName: "T", Reason: readmodel.DiscardReasonReset},
			`"T": Delete the task (dropped by a reset)`, "「T」: タスクの削除（初期化で破棄）"},
		{readmodel.Discard{Kind: outbox.KindDeleteTask, Reason: readmodel.DiscardReasonGitHubLoggedOut},
			`Delete the task (logged out of GitHub)`, "タスクの削除（GitHub からログアウトしました）"},
		{readmodel.Discard{Kind: outbox.KindDeleteTask, TaskName: "T", Summary: "要約 as saved", Reason: "github_item_gone"},
			`"T": 要約 as saved (the item was removed from the project)`, "「T」: 要約 as saved（Item が Project から外されていました）"},
	} {
		if got := DiscardLine(en, c.d); got != c.en {
			t.Errorf("en %+v = %q, want %q", c.d, got, c.en)
		}
		if got := DiscardLine(ja, c.d); got != c.ja {
			t.Errorf("ja %+v = %q, want %q", c.d, got, c.ja)
		}
	}
}

// DiscardGroup is the index of the heading, whatever the language, and the headings stay
// in the order the CLI prints them.
func TestDiscardGroupAttack(t *testing.T) {
	for _, c := range []struct {
		d    readmodel.Discard
		want int
	}{
		{readmodel.Discard{Reason: readmodel.DiscardReasonDeletedInAsana(i18n.Ja, "404")}, 0},
		{readmodel.Discard{Reason: readmodel.DiscardReasonDeletedInAsana(i18n.En, "404")}, 0},
		{readmodel.Discard{Kind: outbox.KindUpdateTask, Reason: "start date withdrawn", Payload: map[string]any{"start_on": "2026-12-01"}}, 3},
		{readmodel.Discard{Reason: "deleted"}, 0},
		{readmodel.Discard{Kind: outbox.KindCreateTask, Reason: readmodel.DiscardReasonRejected}, 2},
		{readmodel.Discard{Kind: outbox.KindCreateTask, Reason: readmodel.DiscardReasonResetReturned}, 2},
		{readmodel.Discard{Kind: outbox.KindAddTag, Reason: readmodel.DiscardReasonNotKept(i18n.Ja, "T")}, 5},
		{readmodel.Discard{Kind: outbox.KindCreateTask, Reason: readmodel.DiscardReasonCancelled}, 4},
		{readmodel.Discard{Kind: outbox.KindAddTag, Reason: readmodel.DiscardReasonNotKeptCancelled(i18n.En, "T")}, 5},
		{readmodel.Discard{Kind: outbox.KindSetParent, Reason: readmodel.DiscardReasonMovedCancelled(i18n.Ja, "T"),
			Payload: map[string]any{"parent": "1"}}, 3},
		{readmodel.Discard{Kind: outbox.KindUpdateTask, Reason: readmodel.DiscardReasonNotKept(i18n.En, "T"),
			Payload: map[string]any{"resource_subtype": "approval"}}, 5}, // (looks like a withdrawal)
		{readmodel.Discard{}, 0},
	} {
		if got := DiscardGroup(c.d); got != c.want {
			t.Errorf("%+v: group %d, want %d", c.d, got, c.want)
		}
		for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
			if DiscardHeading(l, c.d) != DiscardHeadings(l)[c.want] {
				t.Errorf("heading of %+v in %v", c.d, l)
			}
		}
	}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		h := DiscardHeadings(l)
		if len(h) != 6 || h[0] != DiscardNotice(l) || h[1] != DiscardChangedNotice(l) || h[2] != DiscardReturnedNotice(l) || h[3] != DiscardWithdrawnNotice(l) ||
			h[4] != DiscardCancelledNotice(l) || h[5] != DiscardNotKeptNotice(l) {
			t.Errorf("headings in %v: %q", l, h)
		}
	}
}

// GitHubFreshness: each branch in English, the same branches in Japanese as before.
func TestGitHubFreshnessAttack(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		v      readmodel.GitHubView
		en, ja string
		ok     bool
	}{
		{readmodel.GitHubView{SyncedAt: now.Add(-3 * time.Minute)}, "GitHub · 3 minutes ago", "GitHub · 3 分前", true},
		{readmodel.GitHubView{LoginProblem: true}, "Log in to GitHub (asagao auth login --provider github)", "GitHub にログインしてください (asagao auth login --provider github)", false},
		{readmodel.GitHubView{}, "Not fetched from GitHub yet", "GitHub からまだ取っていません", false},
		{readmodel.GitHubView{SyncedAt: now.Add(-time.Hour), Error: "x", AskedAt: now}, "Cannot reach GitHub · as of 1 hour ago", "GitHub につながりません · 1 時間前の情報", false},
	} {
		for l, want := range map[i18n.Lang]string{i18n.En: c.en, i18n.Ja: c.ja} {
			got, ok := GitHubFreshness(l, c.v, time.Time{}, now)
			if got != want || ok != c.ok {
				t.Errorf("%v %+v = %q %v, want %q %v", l, c.v, got, ok, want, c.ok)
			}
		}
	}
}

// wrapText wraps an error in TestErrBriefForbiddenAttack. Pairs are made only in package
// variables (archtest TestTextsAreMadeInPackageVars).
var wrapText = i18n.New("%s: %w", "%s: %w")

// ErrBriefForbidden is one message in two languages and still an error that can be
// compared and wrapped.
func TestErrBriefForbiddenAttack(t *testing.T) {
	if got := i18n.Message(i18n.En, ErrBriefForbidden); got != BriefForbiddenMessage(i18n.En) || i18n.HasJapanese(got) {
		t.Errorf("en: %q", got)
	}
	if got := i18n.Message(i18n.Ja, ErrBriefForbidden); got != BriefForbiddenMessage(i18n.Ja) || !i18n.HasJapanese(got) {
		t.Errorf("ja: %q", got)
	}
	wrapped := i18n.Errorf(wrapText, "x", ErrBriefForbidden)
	if !errors.Is(wrapped, ErrBriefForbidden) {
		t.Error("errors.Is lost it")
	}
	if got := i18n.Message(i18n.En, wrapped); got != "x: "+BriefForbiddenMessage(i18n.En) {
		t.Errorf("wrapped en: %q", got)
	}
}
