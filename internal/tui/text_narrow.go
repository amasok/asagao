package tui

import "github.com/amasok/asagao/internal/i18n"

// The list's narrowings by tags, custom fields and assignees, several at once (narrow.go,
// Issue #240).
var (
	tNarrowClear          = i18n.New("絞り込みを外す", "Clear this filter")
	tNarrowPickerKeys     = i18n.New("enter/space 付け外し", "enter/space toggle") // (then tPickerEsc)
	tTagMatchRow          = i18n.New("一致: %s ⇄ %s", "Match: %s ⇄ %s")
	tTagMatchAny          = i18n.New("いずれか", "any")
	tTagMatchAll          = i18n.New("すべて", "all")
	tTagMatchHint         = i18n.New("(enter で切り替え)", "(enter to switch)")
	tTagFilterTitleN      = i18n.New("タグで絞り込む (%d つ・%s)", "Filter by tag (%d, %s)")
	tFieldFilterTitleN    = i18n.New("カスタムフィールドで絞り込む (%d つ)", "Filter by a custom field (%d)")
	tAssigneeFilterTitle  = i18n.New("担当者で絞り込む", "Filter by assignee")
	tAssigneeFilterTitleN = i18n.New("担当者で絞り込む (%d 人)", "Filter by assignee (%d)")
	tAssigneeFilterSelf   = i18n.New("自分", "me")
	tAssigneeFilterMine   = i18n.New("マイタスクでは担当者で絞れません", "My Tasks cannot be filtered by assignee")
	tAssigneeFilterNone   = i18n.New("担当者で絞り込める人がいません", "No one to filter by")
	tAssigneeFilterError  = i18n.New("人の一覧を読めません: %s", "Cannot read the people: %s")
	tActAssigneeFilter    = i18n.New("担当者で絞り込む", "Filter by assignee")
	tEmptyAssignee        = i18n.New("担当者で絞り込んでいます (%s で変更)", "Narrowed by an assignee (%s to change)")
	tEmptyNoTagsHere      = i18n.New("この一覧のタスクは担当者・タグを持たないため、その絞り込みでは何も出ません", "The tasks of this list have no assignee or tag: filtering by them shows nothing")
)
