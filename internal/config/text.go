package config

import "github.com/amasok/asagao/internal/i18n"

// The errors of the settings' [agent] and of moving the old folders, and the words written
// into the files config makes, in both languages (Issue #184). What is written into a file
// is in i18n.Default(), the language of the moment it is written.
var (
	tConfigTooLarge   = i18n.New("設定ファイル %s が大きすぎるので読みません (1 MiB まで)", "the settings file %s is too large to read (at most 1 MiB)")
	tConfigNotRegular = i18n.New("設定ファイル %s が普通のファイルではないので読みません", "the settings file %s is not a regular file, so it is not read")

	tAgentBoth          = i18n.New("agent: command と exchange_dir は、どちらか 1 つにしてください", "agent: give only one of command and exchange_dir")
	tExchangeNUL        = i18n.New("agent.exchange_dir: NUL を含められません", "agent.exchange_dir: it cannot have NUL")
	tExchangeNotAbs     = i18n.New("agent.exchange_dir: %q は絶対パスか ~/ で始まるパスにしてください", "agent.exchange_dir: make %q an absolute path or a path starting with ~/")
	tTimeoutNotDuration = i18n.New("agent.timeout: %q は時間ではありません (例: \"5m\")", "agent.timeout: %q is not a duration (such as \"5m\")")
	tTimeoutRange       = i18n.New("agent.timeout: %s は %s〜%s にしてください", "agent.timeout: make %s between %s and %s")
	// (%s at the start: which command, agent.command or explain.command)
	tCommandEmpty     = i18n.New("%s: 空です (コマンドと引数を配列で書いてください)", "%s: it is empty (write the command and its arguments as an array)")
	tCommandNUL       = i18n.New("%s: 引数に NUL を含められません", "%s: an argument cannot have NUL")
	tCommandNameEmpty = i18n.New("%s: 先頭 (動かすコマンド) が空です", "%s: the first word (the command run) is empty")
	tCommandNamePath  = i18n.New("%s: 先頭の %q は、名前だけ (PATH から探す) か絶対パスにしてください", "%s: make the first word %q a bare name (looked up in PATH) or an absolute path")
	tSbxTTY           = i18n.New("agent.command: sbx exec に -t は使えません (答えに端末の制御が混ざるため)", "agent.command: sbx exec cannot take -t (terminal controls would get into the answer)")
	tSbxNoInteractive = i18n.New("agent.command: sbx exec には -i が要ります (標準入力を中に渡すため)", "agent.command: sbx exec needs -i (to pass the standard input in)")
	tAgentRefused     = i18n.New("設定ファイル (またはその置き場所) をほかの人が書けるので [agent] command を使いません", "others can write the settings file (or where it is), so [agent] command is not used")

	tExplainNotArray = i18n.New(`explain.command: 配列で書いてください (例: ["my-explain", "open", "{gid}"])`, `explain.command: write it as an array (such as ["my-explain", "open", "{gid}"])`)
	tExplainNoGID    = i18n.New("explain.command: 引数のどこかに {gid} を書いてください", "explain.command: write {gid} somewhere in the arguments")
	tExplainGIDFirst = i18n.New("explain.command: 先頭 (動かすコマンド) に {gid} は書けません", "explain.command: {gid} cannot be in the first word (the command run)")
	tExplainTooLong  = i18n.New("explain.command: 長すぎます (%d 個まで、1 つ %d バイトまで)", "explain.command: it is too long (at most %d words, each at most %d bytes)")
	tExplainRefused  = i18n.New("設定ファイル (またはその置き場所) をほかの人が書けるので [explain] command を使いません", "others can write the settings file (or where it is), so [explain] command is not used")

	tMigrateNewUnchecked = i18n.New("%s を確かめられないため、旧フォルダ %s は移していません: %w", "%s could not be checked, so the old folder %s was not moved: %w")
	tMigrateOldUnchecked = i18n.New("旧フォルダ %s を確かめられないため、%s に移していません: %w", "the old folder %s could not be checked, so it was not moved to %s: %w")
	tMigrateRenameFailed = i18n.New("旧フォルダ %s を %s に移せませんでした（そのまま残しています）: %w", "the old folder %s could not be moved to %s (it is left as it is): %w")
	tMigrateLinkFailed   = i18n.New("旧フォルダ %s を %s に移しましたが、元の場所にリンクを作れませんでした（古い %s を動かすと、別のデータを使います）: %w", "the old folder %s was moved to %s, but no link could be made in its place (an old %s would use other data): %w")
	tMigrateLinkNotDir   = i18n.New("旧フォルダ %s のリンク先がフォルダではないため、%s に移していません", "the old folder %s points to something that is not a folder, so it was not moved to %s")
	tMigrateLinkCopy     = i18n.New("旧フォルダ %s はリンクです。%s から同じ場所 (%s) へのリンクを作れませんでした: %w", "the old folder %s is a link; no link to the same place (%[3]s) could be made from %[2]s: %[4]w")
	tMigrateNotDir       = i18n.New("旧フォルダの場所 %s がフォルダではないため、%s に移していません（そのまま残しています）", "the place of the old folder %s is not a folder, so it was not moved to %s (it is left as it is)")

	tSearchesHeader = i18n.New(`# asagao の保存した検索 (asagao searches save / rm が書き換えます。コメントは残りません)
# 条件の名前は asagao search / asagao task list のフラグと同じです (due_before = "+7d" など)。

`, `# asagao's saved searches (asagao searches save / rm rewrite this file; comments are not kept)
# The names of the conditions are the flags of asagao search / asagao task list (due_before = "+7d" and so on).

`)

	tViewsHeader = i18n.New(`# asagao のプロジェクトのビュー (TUI のタブ・asagao views save / rename / rm が書き換えます。コメントは残りません)
# タグ・項目・担当者は gid で書きます (手で書くときは名前も使えます)。

`, `# asagao's project views (the TUI's tabs and asagao views save / rename / rm rewrite this file; comments are not kept)
# Tags, custom fields and assignees are written as gids (by hand, names work too).

`)
)
