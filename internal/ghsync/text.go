package ghsync

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The warnings of GitHub's sync and send, and the reasons it keeps with its changes, in
// both languages (Issue #184). The warnings are readmodel.Warning values, written in the
// language of whoever shows them; what is kept (last_error, the sync's last error) is
// written in i18n.Default(), the language of the moment it is written.
var (
	tPlain = i18n.New("%s", "%s")

	// the sync
	tAccountChanged  = i18n.New("GitHub のアカウントが変わったので、GitHub のキャッシュを消して取り直しました", "the GitHub account changed, so GitHub's cache was cleared and fetched again")
	tPRBudget        = i18n.New("PR への要求が 1 回の同期の PR の分 (%d 本。残りは Projects に使います) に達したので、残りは次の同期で取ります", "the requests for PRs reached their share of one sync (%d; the rest is for Projects), so the rest is fetched at the next sync")
	tBudget          = i18n.New("GitHub への要求が 1 回の同期の上限 (%d 本) に達したので、残りは次の同期で取ります", "the requests to GitHub reached the limit of one sync (%d), so the rest is fetched at the next sync")
	tRepoNotFound    = i18n.New("リポジトリ %s が見つかりません (名前か、トークンの権限を確かめてください)", "repository %s is not found (check its name, or the token's permissions)")
	tRepoPages       = i18n.New("%s: 1 回の同期で取るのは %d 件までなので、それより前の PR は取りませんでした", "%s: one sync fetches up to %d PRs, so the older ones were not fetched")
	tSearchPages     = i18n.New("自分が関わる PR は 1 回の同期で %d 件まで取ります。続きは次の同期で取ります", "one sync fetches up to %d of the PRs you are involved in; the rest comes at the next sync")
	tPaused          = i18n.New("GitHub の上限のため %s まで休みます", "paused until %s for GitHub's rate limit")
	tTokenRefused    = i18n.New("GitHub がトークンを受け付けません (asagao auth login --provider github でログインし直してください)", "GitHub refuses the token (log in again with asagao auth login --provider github)")
	tLoginChanged    = i18n.New("GitHub のログインが変わったので、この回は取りませんでした (次の同期で取ります)", "the GitHub login changed, so nothing was fetched this time (the next sync fetches it)")
	tSyncCanceled    = i18n.New("GitHub の同期を取り消しました", "GitHub's sync was canceled")
	tSyncFailed      = i18n.New("GitHub の同期に失敗しました: %s", "GitHub's sync failed: %s")
	tNoProjectScope  = i18n.New("トークンに Projects を読む権限がありません (docs/github.md の「Projects」)", "the token may not read Projects (docs/github.md, \"Projects\")")
	tNoProjectScopeG = i18n.New("トークンに Projects を読む権限がありません (docs/github.md の「Projects」)。gh auth refresh -s read:project で足せます", "the token may not read Projects (docs/github.md, \"Projects\"); gh auth refresh -s read:project adds it")
	tProjectSSO      = i18n.New("Project %s の組織の SSO で、トークンを許可してください (GitHub のトークンの設定の Configure SSO)", "allow the token in the SSO of Project %s's organization (Configure SSO in GitHub's token settings)")
	tProjectNotFound = i18n.New("Project %s が見つかりません (owner と番号か、トークンの権限を確かめてください)", "Project %s is not found (check its owner and number, or the token's permissions)")
	tProjectItems    = i18n.New("Project %s の Item を取れませんでした (次の同期で取り直します): %s", "the items of Project %s could not be fetched (fetched again at the next sync): %s")
	tProjectsFailed  = i18n.New("GitHub の Project を取れませんでした: %s", "GitHub's Projects could not be fetched: %s")
	tItemsDropped    = i18n.New("Project %s: 形の合わない Item %d 件を捨てました", "Project %s: items of an unexpected shape were dropped (%d)")
	tItemsCut        = i18n.New("%s は Item が %d を超えるので、先頭の %d だけを取りました", "%s has more than %d items, so only the first %d were fetched")

	// the send
	tPushFailed       = i18n.New("GitHub に変更を送れませんでした: %s", "the changes could not be sent to GitHub: %s")
	tNoWriteProject   = i18n.New("この Project を変える権利がありません (読み取りだけです)", "you may not change this Project (read only)")
	tSAML             = i18n.New("組織の SAML SSO がこのトークンを許可していません (GitHub でトークンの SSO を許可してください)", "the organization's SAML SSO does not allow this token (allow the token's SSO on GitHub)")
	tNotFoundBy       = i18n.New("GitHub が見つけられませんでした: %s", "GitHub did not find it: %s")
	tRefusedBy        = i18n.New("GitHub が受け付けませんでした: %s", "GitHub refused it: %s")
	tNoAnswer         = i18n.New("GitHub から応答がありませんでした (次の送信で確かめます)", "GitHub did not answer (checked at the next send)")
	tSameMark         = i18n.New("同じ印のものが %d つありました: %s (いちばん古い %s を送ったものとしました。ほかは GitHub で消してください)", "%d have the same mark: %s (the oldest, %s, is taken as the one sent; delete the others on GitHub)")
	tNameSeparator    = i18n.New("・", ", ")
	tNoIssueRight     = i18n.New("リポジトリ %s に Issue を作る権利がありません", "you may not create issues in repository %s")
	tNoIssues         = i18n.New("リポジトリ %s は Issue を受け付けていません", "repository %s does not take issues")
	tCommentLook      = i18n.New("%s へのコメントが届いたか確かめられませんでした (%s)。次の同期で確かめ直します", "whether the comment on %s was made could not be checked (%s); the next sync checks again")
	tCommentUnsure    = i18n.New("GitHub にコメントが届いたか自動で確かめられませんでした (そのあとのコメントが多すぎて探しきれません)。GitHub で確認して、届いていれば破棄し、届いていなければ破棄してから書き直してください", "whether the comment reached GitHub could not be checked automatically (too many comments after it to look through). Check on GitHub: discard it if it did, or discard it and write it again if it did not")
	tNoCommentScope   = i18n.New("トークンにコメントを書く権限がありません (repo。公開のリポジトリだけなら public_repo)", "the token may not write comments (it needs repo, or public_repo for public repositories only)")
	tNoCommentScopeGH = i18n.New("トークンにコメントを書く権限 (repo) がありません。gh auth refresh -s repo で足せます", "the token may not write comments (it needs repo); gh auth refresh -s repo adds it")
	tNoIssueRightHere = i18n.New("このリポジトリに Issue を作る権利がありません", "you may not create issues in this repository")
)

// warn is a warning of t and args (readmodel.NewWarning).
func warn(t i18n.Text, args ...any) readmodel.Warning { return readmodel.NewWarning(t, args...) }

// joined is names joined in the language of the warning they are put in (an error only so
// that it is written in that language).
type joined []string

func (j joined) Error() string               { return j.Localize(i18n.Default()) }
func (j joined) Localize(l i18n.Lang) string { return strings.Join(j, tNameSeparator.In(l)) }

// kept is t with args in i18n.Default(): what is kept with a change or the sync's state.
func kept(t i18n.Text, args ...any) string { return t.F(i18n.Default(), args...) }
