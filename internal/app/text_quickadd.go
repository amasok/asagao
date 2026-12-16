package app

import "github.com/amasok/asagao/internal/i18n"

// The words of quick add (what was read, and why a token was not), in both languages
// (Issue #184).
var (
	tQuickNoUser      = i18n.New("一致するユーザーがいません", "no user matches")
	tQuickNoTag       = i18n.New("そのタグはありません（新しいタグは作りません）", "no such tag (a new tag is not made)")
	tQuickOneAssignee = i18n.New("担当は 1 人だけ指定できます", "only one assignee can be given")
	tQuickNotDate     = i18n.New("日付として読めません", "not a date")
	tQuickOneDue      = i18n.New("期日は 1 つだけ指定できます", "only one due date can be given")
	tQuickNotType     = i18n.New("種類として読めません（使えるもの: %s）", "not a task type (one of: %s)")
	tQuickOneType     = i18n.New("種類は 1 つだけ指定できます", "only one type can be given")
	tQuickNoMe        = i18n.New("自分のユーザー情報がありません（先に sync してください）", "who you are is not known yet (sync first)")
	tQuickUsersMatch  = i18n.New("%d 人に一致します: %s", "%d users match: %s")
	tQuickTagsMatch   = i18n.New("%d 個のタグに一致します", "%d tags match")

	tQuickMe       = i18n.New("自分", "me")
	tQuickAssignee = i18n.New("担当: %s", "assignee: %s")
	tQuickDue      = i18n.New("期日: %s", "due: %s")
	tQuickTags     = i18n.New("タグ: %s", "tags: %s")
	tQuickType     = i18n.New("種類: %s", "type: %s")
	tQuickUnread   = i18n.New("「%s」は読めませんでした（%s）。名前に残しました", "\"%s\" was not read (%s), so it stays in the name")
	tQuickMidDue   = i18n.New("名前の途中の due: は読みません（末尾に書いてください）", "a due: in the middle of the name is not read (put it at the end)")
	tQuickSep      = i18n.New("。", "; ")
	tQuickSummary  = i18n.New("（%s）", " (%s)")
)
