package format

import (
	"cmp"
	"slices"

	"github.com/amasok/asagao/internal/i18n"
)

// How an approval's screen (the TUI's and asagao web's) names and orders the items of an
// entry's payload.

// PayloadLabel is the label of item k of an entry's payload in l: the field's (FieldLabel),
// else what the item is ("" for one not known: the screen shows its key).
func PayloadLabel(l i18n.Lang, k string) string {
	if s := FieldLabel(l, k); s != "" {
		return s
	}
	if t, ok := payloadLabels[k]; ok {
		return t.In(l)
	}
	return ""
}

// RichNotesLabel is the label of a rich description shown beside a plain one that says
// something else: the rich one is what is sent.
func RichNotesLabel(l i18n.Lang) string { return tPayloadRichNotes.In(l) }

// SentHTMLLabel is the label of the HTML of a text shown as it is sent, under the text: the
// text does not say all of it.
func SentHTMLLabel(l i18n.Lang) string { return tPayloadSentHTML.In(l) }

// payloadOrder is the order the items of a payload are listed in; those not here follow.
var payloadOrder = []string{"name", "title", "parent", "project", "section", "due_on", "due_at", "start_on", "assignee", "completed", "notes", "html_notes"}

// ComparePayloadKeys orders the keys of a payload as a screen lists them.
func ComparePayloadKeys(a, b string) int {
	rank := func(k string) int {
		if i := slices.Index(payloadOrder, k); i >= 0 {
			return i
		}
		return len(payloadOrder)
	}
	return cmp.Or(rank(a)-rank(b), cmp.Compare(a, b))
}

var (
	tPayloadRichNotes  = i18n.New("説明 (書式付き。送るのはこちら)", "Description (rich text; this one is sent)")
	tPayloadSentHTML   = i18n.New("⚠ 送る HTML (上の文に出ないものを含みます)", "⚠ The HTML sent (it has more than the text above shows)")
	tPayloadSection2   = i18n.New("セクションの名前", "section name")
	tPayloadParent2    = i18n.New("親タスクの名前", "parent task name")
	tPayloadProject2   = i18n.New("プロジェクトの名前", "project name")
	tPayloadDep2       = i18n.New("前提のタスクの名前", "prerequisite name")
	tPayloadRichText   = i18n.New("本文 (書式付き)", "body (rich text)")
	tPayloadTitle      = i18n.New("題", "title")
	tPayloadBody       = i18n.New("本文", "body")
	tPayloadRepo       = i18n.New("リポジトリ", "repository")
	tPayloadOwner      = i18n.New("責任者", "owner")
	tPayloadColor      = i18n.New("色", "color")
	tPayloadStatus     = i18n.New("状況", "status")
	tPayloadBefore     = i18n.New("この前に", "before")
	tPayloadAfter      = i18n.New("この後に", "after")
	tPayloadMinutes    = i18n.New("時間 (分)", "minutes")
	tPayloadEnteredOn  = i18n.New("日付", "date")
	tPayloadProject    = i18n.New("プロジェクト", "project")
	tPayloadSection    = i18n.New("セクション", "section")
	tPayloadParent     = i18n.New("親タスク", "parent task")
	tPayloadDependency = i18n.New("前提のタスク", "prerequisite")
	tPayloadWorkspace  = i18n.New("ワークスペース", "workspace")
	tPayloadStory      = i18n.New("コメントの番号", "comment gid")

	payloadLabels = map[string]i18n.Text{
		"title": tPayloadTitle, "text": tPayloadBody, "html_text": tPayloadRichText, "body": tPayloadBody,
		"html_notes": tFieldNotes, "repo": tPayloadRepo, "owner": tPayloadOwner,
		"color": tPayloadColor, "status_type": tPayloadStatus, "before": tPayloadBefore, "after": tPayloadAfter,
		"insert_before": tPayloadBefore, "insert_after": tPayloadAfter,
		"duration_minutes": tPayloadMinutes, "entered_on": tPayloadEnteredOn,
		"project": tPayloadProject, "section": tPayloadSection, "parent": tPayloadParent, "dependency": tPayloadDependency,
		"section_name": tPayloadSection2, "parent_name": tPayloadParent2, "project_name": tPayloadProject2, "dependency_name": tPayloadDep2,
		"workspace": tPayloadWorkspace, "story": tPayloadStory, "story_gid": tPayloadStory,
	}
)
