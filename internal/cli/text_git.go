package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of the git commands (git.go) (#184, design 3 章).

// git scan.
var (
	tGitNoRefs        = i18n.New("タスクの参照はありませんでした", "No task references")
	tGitNote          = i18n.New("注意: %s", "note: %s")
	tGitQueued        = i18n.New("（outbox に積みました。次の sync で送ります）", "(queued in the outbox; the next sync sends it)")
	tGitAccount       = i18n.New("（まだ送っていません）\n%s", "(not sent yet)\n%s")
	tGitLater         = i18n.New("（すぐには送れなかったため、次の sync で送ります）", "(could not send it right away; the next sync sends it)")
	tGitBusy          = i18n.New("（別の asagao が同期中です。取り込むだけの同期なら送られないので、少し後の sync で送ります）", "(another asagao is syncing; if that sync only pulls it does not send this change, so a sync in a moment sends it)")
	tGitOffline       = i18n.New("（オフラインのため未送信。次の sync で送ります: %s）", "(not sent, as it is offline; the next sync sends it: %s)")
	tGitUnsent        = i18n.New("（送信できなかった変更があります。`asagao outbox list` で確認してください）", "(some changes could not be sent; see `asagao outbox list`)")
	tGitSent          = i18n.New("（Asana に送信しました）", "(sent to Asana)")
	tGitAwaitingDone  = i18n.New("コミットの変更", "The commits' changes")
	tGitCustomIDs     = i18n.New("Asana でタスクの ID（%s）を引けませんでした。前に見つけたものだけを使います（%s）", "could not look up the task IDs (%s) in Asana; only the ones found before are used (%s)")
	tGitRefetch       = i18n.New("Asana からタスクを取り直せませんでした。キャッシュの内容で判断します（%s）", "could not fetch the tasks from Asana again; the local store decides (%s)")
	tGitRefetchSome   = i18n.New("Asana から取り直せなかったタスクがあります。キャッシュの内容で判断します: %s（%s）", "some tasks could not be fetched from Asana again; the local store decides: %s (%s)")
	tGitNoRefsCommit  = i18n.New("  タスクの参照はありません", "  no task references")
	tGitNoCustomID    = i18n.New("  見つかりません: %s（Asana にその ID のタスクがないか、Asana に届きませんでした）", "  not found: %s (Asana has no task with that ID, or Asana could not be reached)")
	tGitNotInStore    = i18n.New("  見つかりません: %s（キャッシュにありません。`asagao sync` のあとでもう一度）", "  not found: %s (not in the local store; try again after `asagao sync`)")
	tGitAlready       = i18n.New("  処理済み: %s（このコミットのコメントがあります）", "  done already: %s (it has this commit's comment)")
	tGitCompleted     = i18n.New("  完了にしてコメント: %s", "  completed with a comment: %s")
	tGitCommented     = i18n.New("  コメント: %s", "  commented: %s")
	tGitHookComment   = i18n.New("`asagao git install-hook` が入れた post-commit hook です。\n# コミットメッセージの #<タスクID> でタスクにコメントし、fixes #<タスクID> で完了にします。\n# 外すには `asagao git uninstall-hook`。", "the post-commit hook `asagao git install-hook` installed.\n# #<task ID> in a commit message comments on the task, and fixes #<task ID> completes it.\n# `asagao git uninstall-hook` removes it.")
	tGitHookUpdated   = i18n.New("post-commit hook は入っています（%s を更新しました）", "The post-commit hook is installed (updated %s)")
	tGitHookCalls     = i18n.New("post-commit hook は %s から asagao を呼んでいます。変更はありません", "The post-commit hook at %s calls asagao already; nothing changed")
	tGitHookExistsAdd = i18n.New("post-commit hook がすでにあるため、上書きしません: %s\nコミットのたびに asagao を呼ぶには、その hook に次の 1 行を足してください:\n  %s", "a post-commit hook is there already, so it is not overwritten: %s\nto call asagao at each commit, add this line to that hook:\n  %s")
	tGitHookExists    = i18n.New("post-commit hook がすでにあるため、上書きしません: %s", "a post-commit hook is there already, so it is not overwritten: %s")
	tGitHookInstalled = i18n.New("post-commit hook を入れました: %s", "Installed the post-commit hook: %s")
	tGitHookNone      = i18n.New("post-commit hook は入っていません", "No post-commit hook is installed")
	tGitHookChanged   = i18n.New("post-commit hook は asagao が入れたものではない（または書き換えられている）ため、消しません: %s\nasagao を呼ばないようにするには、その中の次の行を消してください:\n  %s", "the post-commit hook is not the one asagao installed (or it was changed), so it is not removed: %s\nto stop calling asagao, remove this line from it:\n  %s")
	tGitHookNotOurs   = i18n.New("post-commit hook は asagao が入れたものではないため、消しません: %s", "the post-commit hook is not the one asagao installed, so it is not removed: %s")
	tGitHookRemoved   = i18n.New("post-commit hook を外しました: %s", "Removed the post-commit hook: %s")
)
