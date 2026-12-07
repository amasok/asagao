package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of GitHub's Projects and their items (ghprojects.go, ghfield.go) (#184, design 3 章).

// An item in a list and its state.
var (
	tGitHubDraft       = i18n.New("下書き", "draft")
	tGitHubOutsider    = i18n.New("外", "ext")
	tGitHubOpen        = i18n.New("オープン", "open")
	tGitHubDraftState  = i18n.New("ドラフト", "draft")
	tGitHubMerged      = i18n.New("マージ済み", "merged")
	tGitHubNotPlanned  = i18n.New("クローズ（見送り）", "closed (not planned)")
	tGitHubClosed      = i18n.New("クローズ", "closed")
	tGitHubFetched     = i18n.New("（GitHub %sの情報）", "(from GitHub, %s)")
	tGitHubCacheOnly   = i18n.New("注意: GitHub から取れなかったため、キャッシュの内容です（%v）", "note: could not reach GitHub, so this is the cache (%v)")
	tGitHubNotFound    = i18n.New("見つかりません", "not found")
	tGitHubNeedsSSO    = i18n.New("SSO の許可が要ります", "needs SSO authorization")
	tGitHubNoScope     = i18n.New("権限がありません", "no permission")
	tGitHubReadOnlyN   = i18n.New("読み取りだけ・未完了 %d 件", "read-only, %d open")
	tGitHubClosedMark  = i18n.New("閉じた Project", "closed Project")
	tGitHubCanSetField = i18n.New("フィールドを変えられます（asagao task field。ほかは GitHub で）", "its fields can be changed (asagao task field; the rest on GitHub)")
	tGitHubReadOnly    = i18n.New("読み取りだけです（変えるときは GitHub で）", "read-only (change it on GitHub)")
)

// task show of an item (printGitHubItem).
var (
	tGitHubItemHead    = i18n.New("%s GitHub の Item — %s", "%s GitHub Item — %s")
	tGitHubAuthor      = i18n.New("作った人 @%s", "by @%s")
	tGitHubOutsiderTag = i18n.New("[外の人]", "[outside]")
	tGitHubAssignees   = i18n.New("担当", "Assignees")
	tGitHubLabels      = i18n.New("ラベル", "Labels")
	tGitHubLinked      = i18n.New("つながっている PR", "Linked PRs")
	tGitHubReviews     = i18n.New("レビューは asagao pr show %s で読めます", "read the reviews with asagao pr show %s")
	tGitHubNotFetched  = i18n.New("まだ取っていません", "not fetched yet")
	tGitHubBody        = i18n.New("本文（%s）", "Body (%s)")
	tGitHubComments    = i18n.New("コメント (%d)", "Comments (%d)")
	tGitHubMore        = i18n.New("ほか %d 件（GitHub で見てください）", "%d more (see GitHub)")
)

// task field on an item (ghfield.go).
var (
	tGHFieldNoOption  = i18n.New("GitHub の Project の選択肢は asagao から足せません (GitHub で足してください)", "asagao cannot add options to a GitHub Project (add them on GitHub)")
	tGHFieldNoValue   = i18n.New("値を指定してください（空にするなら --clear）", "give a value (--clear to empty it)")
	tGHFieldCount     = i18n.New("変更が %d 件になりました", "it made %d changes")
	tGHFieldCancelled = i18n.New("%s（積んでいた変更を取り消しました。GitHub の値のままです）", "%s (the queued change was cancelled; GitHub's value stays)")
	tGHFieldDraft     = i18n.New("下書き「%s」", "draft \"%s\"")
	tGHFieldCleared   = i18n.New("◇ %s の %s を消しました", "◇ cleared %[2]s of %[1]s")
	tGHFieldSet       = i18n.New("◇ %s の %s を %s にしました", "◇ set %[2]s of %[1]s to %[3]s")
	tGHFieldEmpty     = i18n.New("◇ %s の %s はもう空です", "◇ %[2]s of %[1]s is empty already")
	tGHFieldAlready   = i18n.New("◇ %s の %s はもう %s です", "◇ %[2]s of %[1]s is %[3]s already")
)

// project show of a GitHub Project (printGitHubProject).
var (
	tGitHubProjectHead = i18n.New("%s GitHub の Project — %s", "%s GitHub Project — %s")
	tGitHubWhyMissing  = i18n.New("取れない理由", "Unavailable")
	tGitHubState       = i18n.New("状態", "State")
	tGitHubIsClosed    = i18n.New("閉じています", "closed")
	tGitHubItems       = i18n.New("%d 件（未完了 %d 件）", "%d (%d open)")
	tGitHubHiddenLabel = i18n.New("見えない Item", "Hidden items")
	tGitHubHidden      = i18n.New("%d 件（見る権利がありません。GitHub で見てください）", "%d (you may not see them; see GitHub)")
	tGitHubReadItems   = i18n.New("Item は asagao task list --where github --project %s で読めます", "read the items with asagao task list --where github --project %s")
)
