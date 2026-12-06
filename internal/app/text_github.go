package app

import "github.com/amasok/asagao/internal/i18n"

// The words of the use cases of GitHub (the fields of a Project's items, the links of pull
// requests, the connection), in both languages (Issue #184).
var (
	tGitHubNotAnItem     = i18n.New("GitHub の Project の Item (gh:PVTI_…) だけを変えられます", "only an item of a GitHub Project (gh:PVTI_…) can be changed")
	tGitHubReadOnly      = i18n.New("この Project を変える権利がありません (読み取りだけです)", "you have no right to change this Project (it is read-only)")
	tGitHubNotSynced     = i18n.New("GitHub と一度同期してから変えてください", "sync with GitHub once before changing it")
	tGitHubTooMany       = i18n.New("GitHub のフィールドは 1 回に %d 件まで、1 つの Project の中で変えられます", "up to %d of GitHub's fields can be changed at once, within one Project")
	tGitHubUnknownField  = i18n.New("その名前のフィールドがありません", "no field has that name")
	tGitHubUnknownOption = i18n.New("その値は選べません", "that value cannot be chosen")
	tGitHubBadValue      = i18n.New("その値はこのフィールドの型に合いません", "that value does not fit the type of this field")
	tGitHubFieldNotKind  = i18n.New("このフィールドは変えられません (GitHub で変えてください)", "this field cannot be changed here (change it in GitHub)")
	tGitHubPickFrom      = i18n.New("%w: %s (選べるもの: %s)", "%w: %s (one of: %s)")

	tGitHubPushBusy          = i18n.New("別の asagao が GitHub に送信中です。この変更もそちらで送られます", "another asagao is sending to GitHub; this change is sent by it too")
	tGitHubQueuedOffline     = i18n.New("積みました。GitHub につながらないため、次の同期で送ります", "queued; GitHub cannot be reached, so it is sent at the next sync")
	tGitHubQueuedOfflineHelp = i18n.New("積みました。GitHub につながらないため、次の同期で送ります (%s)", "queued; GitHub cannot be reached, so it is sent at the next sync (%s)")
	tGitHubHeldKept          = i18n.New("%s。変更は積んだままです", "%s; the change stays queued")
	tGitHubDiscarded         = i18n.New("Item が Project から外されていたため、変更は破棄されました", "the item was removed from the Project, so the change was discarded")
	tGitHubConflict          = i18n.New("GitHub で同じフィールドが変わっていたため、競合になりました (asagao outbox list で確かめます)", "the same field was changed in GitHub, so it is a conflict (see asagao outbox list)")
	tGitHubFailed            = i18n.New("GitHub が受け付けませんでした (asagao outbox list で確かめます)", "GitHub refused it (see asagao outbox list)")
	tGitHubQueued            = i18n.New("積みました。次の同期で GitHub に送ります", "queued; it is sent to GitHub at the next sync")
	tGitHubSent              = i18n.New("GitHub に送りました", "sent to GitHub")

	tItemNotKept       = i18n.New("この Item は asagao が取っていません (同期する Project は config.toml の [github] projects)", "asagao did not fetch this item (the Projects synced are [github] projects in config.toml)")
	tNotAnItem         = i18n.New("GitHub の Project の Item の id (gh:PVTI_…) を渡してください (PR のレビューは get_pull_request_reviews か asagao pr show)", "give the id of an item of a GitHub Project (gh:PVTI_…) (for the reviews of a pull request: get_pull_request_reviews or asagao pr show)")
	tProjectNotFetched = i18n.New("GitHub の Project %s はまだ取れていません (%s)。asagao sync のあとで読めます: %w", "GitHub Project %s is not fetched yet (%s); it can be read after asagao sync: %w")
	tMissingNotFound   = i18n.New("見つかりません", "not found")
	tMissingSSO        = i18n.New("組織の SSO でトークンを許可してください", "authorize the token for the organization's SSO")
	tMissingScope      = i18n.New("トークンに Projects を読む権限がありません (docs/github.md の「Projects」)", "the token may not read Projects (\"Projects\" in docs/github.md)")
	tMissingNotSynced  = i18n.New("まだ同期していません", "not synced yet")
	tNoTitle           = i18n.New("(タイトルなし)", "(no title)")

	tPullSpec               = i18n.New("PR の URL か owner/name#番号で指定してください", "give the pull request's URL or owner/name#number")
	tPullNotLinkable        = i18n.New("この PR は結べません (TUI の詳細の画面からなら結べます)", "this pull request cannot be linked here (it can be from the TUI's details)")
	tPullNotOnGitHub        = i18n.New("この PR は GitHub に見つかりません (消されたか、トークンで見られません)", "this pull request is not found in GitHub (deleted, or the token cannot see it)")
	tGitHubUnreachable      = i18n.New("GitHub につながらないので結び付けられません", "GitHub cannot be reached, so it cannot be linked")
	tGitHubNotInUse         = i18n.New("GitHub を使っていないので結び付けられません (asagao auth login --provider github でログインしてください)", "GitHub is not in use, so it cannot be linked (log in with asagao auth login --provider github)")
	tGitHubLoginMoved       = i18n.New("GitHub のログインが変わったので結び付けられませんでした (同期してからもう一度試してください)", "the GitHub login changed, so it was not linked (sync, then try again)")
	tPullFetchedLately      = i18n.New("この PR は 1 分以内に GitHub に問い合わせたばかりです。少し待ってからもう一度試してください", "GitHub was asked about this pull request less than a minute ago; wait a little and try again")
	tLinkTask               = i18n.New("結べるのは、キャッシュにある Asana のタスクだけです (タスクの gid を指定してください)", "only an Asana task in the cache can be linked (give the task's gid)")
	tPullNoLink             = i18n.New("この PR とタスクの結び付けはありません", "this pull request and the task are not linked")
	tGitHubUnreachableToken = i18n.New("%v (GitHub がトークンを受け付けません。%s)", "%v (GitHub does not accept the token; %s)")
	tGitHubUnreachableLimit = i18n.New("%v (GitHub の上限のため %s まで休みます)", "%v (resting until %s for GitHub's limit)")
	tPullNotKept            = i18n.New("この PR は asagao が取っていません。`asagao pr link` で結び付けてください", "asagao did not fetch this pull request; link it with `asagao pr link`")

	tGitHubLoginHelp     = i18n.New("asagao auth login --provider github でログインし直してください", "log in again with asagao auth login --provider github")
	tUnsupportedPlace    = i18n.New("この置き場所のサービスにはつなげません", "no service of this place can be connected to")
	tGitHubTokenRefused  = i18n.New("GitHub がトークンを受け付けません (asagao auth login --provider github でログインし直してください)", "GitHub does not accept the token (log in again with asagao auth login --provider github)")
	tGitHubNotLoggedIn   = i18n.New("GitHub にログインしていません (asagao auth login --provider github でログインします)", "not logged in to GitHub (log in with asagao auth login --provider github)")
	tGitHubCannotConnect = i18n.New("GitHub につながりません: %s", "GitHub cannot be reached: %s")
	tOffline             = i18n.New("Asana に接続できません", "Asana cannot be reached")
)
