package mcpserver

import "github.com/amasok/asagao/internal/i18n"

// The notes and errors of the tools' results, in the language of the server (Server.Lang)
// (#184, design 3 章・5 章). The tools' descriptions, the instructions and the prompts stay
// in English (design 10 章 5); the values of the structured results do not change.

// GitHub: the fetches, sends and writes of an hour, and an item's details.
var (
	tGitHubWritesHour  = i18n.New("1 時間に GitHub に書ける回数 (%d) を超えました。あとでやり直してください", "over the GitHub writes of an hour (%d); try again later")
	tGitHubSendsHour   = i18n.New("1 時間に GitHub に送れる回数 (%d) を超えました。あとでやり直してください", "over the sends to GitHub of an hour (%d); try again later")
	tGitHubFetchesHour = i18n.New("1 時間に取れる回数を超えたので、キャッシュの情報です", "over the fetches of an hour, so this is the cache")
	tGitHubOfflineNote = i18n.New("GitHub につながらないので、キャッシュの情報です", "GitHub cannot be reached, so this is the cache")
	tGitHubAsOf        = i18n.New("GitHub につながらないので %sの情報です", "GitHub cannot be reached, so this is from %s")
	tGitHubNoDetails   = i18n.New("詳細 (本文・コメント) はまだ取っていません", "the details (body, comments) are not fetched yet")
	tGitHubBodyMore    = i18n.New("…(続きは GitHub で)", "…(the rest on GitHub)")
	tGitHubOldComments = i18n.New("古いコメントを省きました (GitHub で見てください)", "older comments were left out (see GitHub)")
	tPullReviewsMore   = i18n.New("ほか %d 件は省きました (GitHub で見てください)", "%d more were left out (see GitHub)")
	tPullReviewsPulls  = i18n.New("PR は頭の %d 件だけです (全部で %d 件)", "only the first %d pull requests (of %d)")
	tPullReviewsArgs   = i18n.New("task か pull_request のどちらか 1 つを指定してください", "give exactly one of task or pull_request")
	tPullReviewsTask   = i18n.New("task はタスクの gid (数字、ローカルのタスクは desk:…) で指定してください", "task is a task's gid (digits, or desk:… for a local-only task)")
	tPullLinksMore     = i18n.New("大きいので頭の %d 組だけです (全部で %d 組)。全部は out でファイルに書き出すか、repos で絞ってください", "too large: only the first %d pairs (of %d); write them all to a file with out, or narrow them with repos")
	tPullLinksRepos    = i18n.New("repos は owner/name の形で、%d 個までです", "repos are owner/name, at most %d")
	tLinkCalls         = i18n.New("1 時間に結べる回数を超えました (link_pull_request と unlink_pull_request は合わせて 1 時間に 60 回までです)", "over the links of an hour (link_pull_request and unlink_pull_request make up to 60 an hour together)")
)

// Projects, templates, sections and time entries.
var (
	tCannotConnect    = i18n.New("Asana に接続できないため%s: %w", "Asana cannot be reached, so %s: %w")
	tCannotCreate     = i18n.New("作れません", "it cannot be created")
	tCannotChange     = i18n.New("変更できません", "it cannot be changed")
	tCannotFetch      = i18n.New("取れません", "they cannot be fetched")
	tCannotDuplicate  = i18n.New("複製できません", "it cannot be duplicated")
	tGiveUser         = i18n.New("ユーザーを指定してください", "give a user")
	tSectionNameColor = i18n.New("name か color を指定してください", "give name or color")
	tTimeDurationDate = i18n.New("duration か date を指定してください", "give duration or date")
	tResetMenu        = i18n.New("キャッシュを初期化", "Reset local data")
)
