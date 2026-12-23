package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of GitHub's Projects (ghprojects.go), the changes of their items' fields
// (ghwrite.go) and the pull requests linked to tasks (pulls.go) (#184, design 3 章).

// GitHub's Projects: the sidebar, the list and an item's detail (ghprojects.go).
var (
	// tGitHubReadOnly is said for a key that would change a thing of GitHub.
	tGitHubReadOnly = i18n.New("GitHub のものは読み取りだけです (o でブラウザで開けます)", "GitHub's things are read only (o opens them in the browser)")
	// tGitHubListAndBoardOnly is said when a GitHub Project is switched past its board.
	tGitHubListAndBoardOnly = i18n.New("GitHub の Project ではリストとボードだけです", "A GitHub Project has only the list and the board")
	// tGitHubFiltersRefused is said for the filters an item cannot have.
	tGitHubFiltersRefused = i18n.New("GitHub の Item には、タグとカスタムフィールドの絞り込みが効きません", "GitHub's items cannot be filtered by tags or custom fields")
	// tGitHubNoGrouping is the chooser's entry for items not grouped.
	tGitHubNoGrouping = i18n.New("分けない", "No grouping")
	tGitHubGroupedBy  = i18n.New("%s で分ける", "by %s")

	tGitHubNotFound      = i18n.New("見つかりません", "not found")
	tGitHubNeedsSSO      = i18n.New("SSO の許可が要ります", "SSO needed")
	tGitHubNoScope       = i18n.New("権限がありません", "no access")
	tGitHubNotFetched    = i18n.New("まだ取っていません", "not fetched yet")
	tGitHubGuideNotFound = i18n.New("owner/番号が合っているか、トークンでこの Project を見られるかを確かめてください (docs/github.md の「Projects」)",
		"Check owner/number, and that the token sees this Project (docs/en/github.md)")
	tGitHubGuideSSO = i18n.New("組織の SSO で、トークンにこの組織を許可してください (docs/github.md の「Projects」)",
		"Allow this organization for the token with its SSO (docs/en/github.md)")
	tGitHubGuideScope = i18n.New("トークンに Projects を読む権限 (read:project) がありません (docs/github.md の「Projects」)",
		"The token cannot read Projects: needs read:project (docs/en/github.md)")
	tGitHubGuideLater = i18n.New("次の同期で取ります (r で今すぐ同期)", "Fetched at the next sync (r syncs now)")

	// The filters an item cannot have, listed in tGitHubUnapplied (joined by tGitHubListSep).
	tGitHubFilterTag      = i18n.New("タグ", "tags")
	tGitHubFilterField    = i18n.New("カスタムフィールド", "custom fields")
	tGitHubFilterSection  = i18n.New("セクション", "sections")
	tGitHubFilterAssignee = i18n.New("担当", "assignee")
	tGitHubFilterParent   = i18n.New("親タスク", "parent task")
	tGitHubListSep        = i18n.New("・", ", ")
	tGitHubUnapplied      = i18n.New("GitHub の Item には%sの絞り込みが効かないので出していません", "Not shown: GitHub's items cannot be filtered by %s")
	tGitHubHidden         = i18n.NewN("見る権利の無い Item %d 件", "%d item you cannot see", "%d items you cannot see")

	tGitHubDraft    = i18n.New("下書き", "Draft")
	tGitHubOutsider = i18n.New("外", "ext")
	// tDaySpan is an iteration's days: "12/01〜12/14".
	tDaySpan = i18n.New("%s〜%s", "%s-%s")

	tGitHubFetching     = i18n.New("GitHub から取っています…", "Fetching from GitHub...")
	tGitHubUnreached    = i18n.New("GitHub につながりません", "GitHub not reached")
	tGitHubUnreachedAgo = i18n.New("GitHub につながりません · %sの情報", "GitHub not reached · as of %s")

	tGitHubBack         = i18n.New("← backspace で戻る", "← backspace: back")
	tGitHubItem         = i18n.New("%s GitHub の Item", "%s GitHub item")
	tGitHubItemCan      = i18n.New(" — フィールドを変えられます (ほかは o で GitHub を開く)", " — its fields can be changed (o opens GitHub)")
	tGitHubItemNoRight  = i18n.New(" — 読み取りだけです (この Project を変える権利がありません。o で GitHub を開く)", " — read only (no right to change it; o opens GitHub)")
	tGitHubItemRead     = i18n.New(" — 読み取りだけです (変えるときは o で GitHub を開く)", " — read only (o opens GitHub to change it)")
	tGitHubAuthor       = i18n.New("作った人 @%s", "by @%s")
	tGitHubAssignees    = i18n.New("担当", "Assignees")
	tGitHubLabels       = i18n.New("ラベル", "Labels")
	tGitHubPull         = i18n.New("プルリクエスト", "Pull request")
	tGitHubPullReviews  = i18n.New("  レビューは `asagao pr show` か、タスクの詳細で", "  Reviews: `asagao pr show`, or a task's detail")
	tGitHubLinkedPulls  = i18n.New("つながっている PR", "Linked PRs")
	tGitHubBody         = i18n.New("本文", "Body")
	tGitHubBodyLater    = i18n.New("  (本文とコメントは、開いたときに GitHub から取ります)", "  (the body and comments are fetched from GitHub when opened)")
	tGitHubNoBody       = i18n.New("  (本文はありません)", "  (no body)")
	tGitHubComments     = i18n.New("コメント (%d)", "Comments (%d)")
	tGitHubMoreComments = i18n.NewN("  ほか %d 件 (GitHub で見てください)", "  %d more (see it on GitHub)", "  %d more (see them on GitHub)")
)

// The changes of the items' fields (ghwrite.go). The counted texts take the count of items
// first (counted, setBulk).
var (
	tGitHubBulkMax           = i18n.New("GitHub の Item は %d 件までです", "Up to %d GitHub items at a time")
	tGitHubBulkProjects      = i18n.New("印の付いた Item が 1 つの Project にそろっていません", "The marked items are not all in one Project")
	tGitHubNoFields          = i18n.New("この Project には変えられるフィールドがありません", "This Project has no field that can be changed")
	tGitHubEditFields        = i18n.New("フィールドを編集（%s）", "Edit fields (%s)")
	tGitHubEditMarked        = i18n.NewN("フィールドを編集 (印 %d 件)", "Edit fields (%d marked)", "Edit fields (%d marked)")
	tGitHubBulkNote          = i18n.NewN("%s %s の Item %d 件", "%s %s: %d item", "%s %s: %d items")
	tGitHubAsanaSkipped      = i18n.NewN("（Asana の %d 件は飛ばします）", " (%d Asana task skipped)", " (%d Asana tasks skipped)")
	tGitHubDatePlaceholder   = i18n.New("2026-12-01 / 明日 / +3d（空欄で消す）", "2026-12-01 / tomorrow / +3d (empty clears)")
	tGitHubNumberPlaceholder = i18n.New("数値（空欄で消す）", "A number (empty clears)")
	tGitHubTextPlaceholder   = i18n.New("テキスト 1 行（空欄で消す）", "One line of text (empty clears)")
	tGitHubChoose            = i18n.New("%s を選ぶ", "Choose %s")
	tGitHubChooseMarked      = i18n.NewN("%d 件の%s", "%d item: %s", "%d items: %s")
	tGitHubCurrent           = i18n.New("いま", "current")
	tGitHubDone              = i18n.New("終わった", "done")
	tGitHubClear             = i18n.New("  値を消す", "  Clear the value")
	tGitHubChooserKeys       = i18n.New("enter 決める · esc やめる", "enter choose · esc cancel")
	tGitHubAskClear          = i18n.NewN("%d 件の %s を消します", "Clear %[2]s of %[1]d item", "Clear %[2]s of %[1]d items")
	tGitHubAskSet            = i18n.NewN("%d 件の %s を %s にします", "Set %[2]s of %[1]d item to %[3]s", "Set %[2]s of %[1]d items to %[3]s")
	tGitHubAskSend           = i18n.NewN("。GitHub に %d 件の変更を送ります (約 %d 秒)", ". Sends %d change to GitHub (about %d s)", ". Sends %d changes to GitHub (about %d s)")
	// tGitHubSaidCount is before what was asked of several items: "12 件の Status を…".
	tGitHubSaidCount   = i18n.NewN("%d 件の ", "%d item: ", "%d items: ")
	tGitHubSaidEmpty   = i18n.New("%s はもう空です", "%s is empty already")
	tGitHubSaidAlready = i18n.New("%s はもう %s です", "%s is %s already")
	tGitHubSaidCleared = i18n.New("%s を消しました", "Cleared %s")
	tGitHubSaidSet     = i18n.New("%s を %s にしました", "Set %s to %s")
	tGitHubSaidComment = i18n.New("%s にコメントしました", "Commented on %s")
	tGitHubCanTalk     = i18n.New("。%s でコメントを書けます", "; %s comments on it")
	tGitHubSending     = i18n.New("GitHub に送ります", "sending to GitHub")
	tGitHubSendLater   = i18n.New("次の同期で GitHub に送ります", "sent to GitHub at the next sync")
)

// The pull requests linked to tasks (pulls.go).
var (
	tGitHubLoginAgain  = i18n.New("GitHub にログインし直してください (%s)", "Log in to GitHub again (%s)")
	tPullLink          = i18n.New("＋ PR を結び付ける", "+ Link a PR")
	tPullsHead         = i18n.New("プルリクエスト (%d)", "Pull requests (%d)")
	tPullsRemovedByAI  = i18n.New("  AI が外した結び付け (%d)", "  Links removed by AI (%d)")
	tPullFetching      = i18n.New("PR を取っています (次の同期で出ます)", "Fetching the PR (shown after the next sync)")
	tPullMissing       = i18n.New("見つかりません (GitHub で消えたか、見る権利がありません)", "Not found (deleted on GitHub, or no right to see it)")
	tPullLinkedByAI    = i18n.New("(AI が結んだ)", "(linked by AI)")
	tPullOutsider      = i18n.New("外の人の PR (@%s)", "An outsider's PR (@%s)")
	tPullReviews       = i18n.New("レビュー  ", "Reviews  ")
	tPullUnresolved    = i18n.New("未解決のコメント %s", "Unresolved comments %s")
	tPullReadReviews   = i18n.New(" (Enter → レビューを読む)", " (Enter: read the reviews)")
	tPullMoreThreads   = i18n.New("ほか %d 件 (Enter → レビューを読む)", "%d more (Enter: read the reviews)")
	tPullReplies       = i18n.NewN(" (返事 %d)", " (%d reply)", " (%d replies)")
	tPullBeingFetched  = i18n.New("取っている PR", "PR being fetched")
	tPullUnlink        = i18n.New("結び付けを外す", "Unlink")
	tPullRead          = i18n.New("レビューを読む", "Read the reviews")
	tPullOpen          = i18n.New("ブラウザで開く", "Open in the browser")
	tPullFetchAgain    = i18n.New("レビューを取り直す", "Fetch the reviews again")
	tPullNotFetched    = i18n.New("取っていない PR", "PR not fetched")
	tPullRelinkHint    = i18n.New("結び直す · %s が外した", "link again · removed by %s")
	tPullRelinkTitle   = i18n.New("AI が外した結び付け (選ぶと結び直します)", "Links removed by AI (choose one to link it again)")
	tPullUnlinked      = i18n.New("PR の結び付けを外しました", "Unlinked the PR")
	tPullRelinked      = i18n.New("PR を結び直しました", "Linked the PR again")
	tPullLinked        = i18n.New("PR を結び付けました (%s#%d)", "Linked the PR (%s#%d)")
	tPullLinking       = i18n.New("PR を結び付けています…", "Linking the PR...")
	tPullCannotFetch   = i18n.New("GitHub につながらないので取り直せません", "GitHub is not reached: cannot fetch again")
	tPullFetchingAgain = i18n.New("レビューを取り直しています…", "Fetching the reviews again...")
	tPullReviewsTitle  = i18n.New("%s のレビュー", "Reviews of %s")
	tPullReviewsKeys   = i18n.New("j/k スクロール  esc 閉じる", "j/k scroll  esc close")
	tPullFetchFailed   = i18n.New("レビューを取り直せませんでした: %s", "Could not fetch the reviews again: %s")
	tPullFetched       = i18n.New("レビューを取り直しました", "Fetched the reviews again")
)
