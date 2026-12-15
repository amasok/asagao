package store

import "github.com/amasok/asagao/internal/i18n"

// The errors of local-only data (desk_*.go), of the backups and of the copy made before a
// migration, in both languages (Issue #184).
var (
	tTaskPendingDelete    = i18n.New("このタスクは削除を送るのを待っています。ローカルのものは置けません: %w", "this task is waiting for its delete to be sent; nothing local can be put on it: %w")
	tSectionPendingDelete = i18n.New("このセクションは削除を送るのを待っています。ローカルのものは置けません: %w", "this section is waiting for its delete to be sent; nothing local can be put in it: %w")
	tProjectTasksFull     = i18n.New("このプロジェクトのローカルのタスクは %d 件までです: %w", "up to %d local tasks can be in this project: %w")
	tAnchorSubtasksFull   = i18n.New("ローカルのサブタスクは 1 つの Asana のタスクに %d 件までです: %w", "up to %d local subtasks can be under one Asana task: %w")
	tThreadFull           = i18n.New("この会話は %d 件までです。古い発言を消してください: %w", "this thread holds up to %d comments; delete old ones: %w")
	tPlacedCommentsFull   = i18n.New("ローカルの会話の発言は全部で %d 件までです。古い会話を消してください: %w", "local threads hold up to %d comments in all; delete old threads: %w")
	tDeleteNotKept        = i18n.New("消すものを書き残せなかったため、消していません: %w", "nothing was deleted because what it deletes could not be written down: %w")
	tReturnedUnderAsana   = i18n.New("%s（親は Asana: %s）", "%s (parent in Asana: %s)")

	tBackupNotRegular = i18n.New("バックアップのファイル %s がふつうのファイルではありません (シンボリックリンクなど)。どけてからやり直してください", "the backup file %s is not a regular file (a symbolic link or the like); move it away and try again")
	tBackupDirUnset   = i18n.New("バックアップ先 (backups) が決まっていません", "the place for backups (backups) is not set")
	tBackupReplaced   = i18n.New("バックアップのファイル %s が書く間に差し替えられました", "the backup file %s was replaced while it was written")

	tMigrateLocked       = i18n.New("別の asagao がストアの移行を %s 以上続けています。終わってからやり直してください", "another asagao has been migrating the store for more than %s; try again when it is done")
	tMigrateUnknownKept  = i18n.New("ローカルのデータの有無を確かめられませんでした (%s)", "whether there is local data could not be checked (%s)")
	tMigrateNoCopy       = i18n.New("ストアを新しい版に移行する前の写しを %s に残せなかったため、移行をやめました (%s があり、同期し直しても戻りません): %w。空きを作ってからやり直すか、写しを残さずに移行するなら %s=1 を付けて起動してください", "the migration of the store was stopped because a copy could not be made in %s first (it holds %s, which a sync does not bring back): %w. Free some space and try again, or start with %s=1 to migrate without a copy")
	tMigrateNoCopyNotice = i18n.New("ストアを新しい版に移行する前の写しを %s に残せませんでした (%v)。同期し直せば戻るキャッシュ (Asana・GitHub) だけなので、写しなしで移行しました", "a copy of the store could not be made in %s before its migration (%v); it holds only the cache (Asana, GitHub), which a sync brings back, so it was migrated without a copy")
	tNotAFolder          = i18n.New("%s がフォルダではありません (シンボリックリンクなど)", "%s is not a folder (a symbolic link or the like)")
	tAlreadyThere        = i18n.New("%s がすでにあります", "%s already exists")

	// What only this computer has (irreplaceable), joined as a list.
	tKeptDesk    = i18n.New("ローカルだけのデータ", "local-only data")
	tKeptManual  = i18n.New("手で結んだ・外した PR の結び付け", "pull requests linked or unlinked by hand")
	tKeptOutbox  = i18n.New("未送信の変更", "unsent changes")
	tKeptListTwo = i18n.New("%sと%s", "%s and %s")
	tKeptListAll = i18n.New("%s・%sと%s", "%s, %s and %s")
)
