package tui

import "github.com/amasok/asagao/internal/i18n"

// The words of changing an approval before approving it (approval_edit.go, Issue #294 段 3).
var (
	tApvEditAsk = i18n.New("書き換える行の番号 (%s): %s", "number of the change to change (%s): %s")
	tApvExclAsk = i18n.New("外す行の番号 (%s): %s", "number of the change to take out (%s): %s")
	tApvNoEdit  = i18n.New("書き換えられる変更がありません (外す x はできます)", "no change here can be changed (x takes one out)")
	tApvNoExcl  = i18n.New("外せる変更がありません", "no change here can be taken out")
	tApvOneOnly = i18n.New("書き換え・外すは 1 件ずつです (space で選んだのを外してください)",
		"change or take out one approval at a time (unmark those chosen with space)")

	tApvEditHead    = i18n.New("[%d] %s %s の書き換え", "Changing [%d] %s %s")
	tApvEditChanged = i18n.NewN("✎ %d か所を変えました", "✎ %d field changed", "✎ %d fields changed")
	tApvEditKeys    = i18n.New("enter 書き換える   E エディタでまとめて   d 送らない   u この欄を戻す   + 足す   s 保存   esc やめる",
		"enter change   E all in the editor   d do not send   u put this field back   + add   s save   esc cancel")
	tApvEditInput = i18n.New("enter 決める   esc やめる", "enter set   esc cancel")
	tApvEditLines = i18n.NewN("(%d 行)", "(%d line)", "(%d lines)")
	tApvEditSaved = i18n.New("書き換えました。中身を確かめてから a で承認してください",
		"Changed. Look at what it holds again before approving it with a")
	tApvEditNone     = i18n.New("何も変えていません", "nothing was changed")
	tApvEditCanceled = i18n.New("書き換えをやめました", "The change was cancelled")
	tApvEditSaving   = i18n.New("保存しています…", "Saving…")
	tApvEditKept     = i18n.New("ファイルを残しました。直してから E で開き直してください: %s",
		"The file was kept; fix it and open it again with E: %s")

	tApvExcludeMore = i18n.New("%s を外すと、%s も外れます。%d 行を外しますか (残るのは %d 行)? y/n",
		"taking out %s takes %s with it. Take out %d changes (%d left)? y/n")
	tApvExcludeOne = i18n.New("%s を外しますか (残るのは %d 行)? y/n", "take out %s (%d left)? y/n")
	tApvExclGroup  = i18n.New("組 %s の %s", "%[2]s of group %[1]s")
	tApvExclDep    = i18n.New("それを指す %s", "%s, which name it")
	tApvExclAnd    = i18n.New("と、", ", and ")
	tApvExcludeAll = i18n.New("全部の変更を外すことになります。この承認待ちを捨てますか? y/n",
		"that takes every change out. Discard this approval? y/n")
	tApvExcludeOutside = i18n.New("外すと、承認の外のものも消えます。先にそれを動かすか消してください:",
		"taking it out would remove what is not this approval's too; move or delete it first:")
	tApvExcluded    = i18n.NewN("%d 行を外しました。中身を確かめてから a で承認してください", "%d change taken out. Look at what is left before approving it with a", "%d changes taken out. Look at what is left before approving it with a")
	tApvExcludeKept = i18n.New("外しませんでした", "Nothing was taken out")

	tApvEditedBanner = i18n.New("✎ %s が %s に書き換えました。中身を確かめてから a で承認してください",
		"✎ changed by %s at %s. Look at what it holds before approving it with a")
	tApvEditedYou  = i18n.New("あなた", "you")
	tApvEditedWeb  = i18n.New("web のあなた", "you on the web")
	tApvEditedMark = i18n.New("✎ 書き換え", "✎ changed")
	tApvAgentValue = i18n.New("AI の値 %s: %s", "AI's %s: %s")
	tApvAgentText  = i18n.New("AI の%s との差 (v で開く/閉じる)", "the difference from AI's %s (v opens/closes)")
	tApvAgentDiff  = i18n.New("AI の%s → 書き換えた%s", "AI's %s → the %s changed")
	tApvFingerEdit = i18n.New(" (書き換えで変わりました)", " (changed by the change)")
	tApvExcludedL  = i18n.New("外した変更: %s %s %s", "Taken out: %s %s %s")

	// stage 4a (design-fields.md 5・6 章)
	tApvRestoreAsk     = i18n.New("戻す行の番号 (%s): %s", "number of the change to put back (%s): %s")
	tApvNoRestore      = i18n.New("外した変更はありません", "no change was taken out")
	tApvRestored       = i18n.NewN("%d 行を戻しました。中身を確かめてから a で承認してください", "%d change put back. Look at what it holds before approving it with a", "%d changes put back. Look at what it holds before approving it with a")
	tApvRowAdded       = i18n.NewN("%d 行を足しました。中身を確かめてから a で承認してください", "%d change added. Look at what it holds before approving it with a", "%d changes added. Look at what it holds before approving it with a")
	tApvNotRemovable   = i18n.New("%s は消せません (この変更に欠かせない欄です)", "%s cannot be removed (the change needs it)")
	tApvReselectFirst  = i18n.New("%s を選び直してから保存してください", "choose %s again before saving")
	tApvReselect       = i18n.New("選び直してください", "choose again")
	tApvNotSent        = i18n.New("✎ 送らない", "✎ not sent")
	tApvToAgent        = i18n.New("↩ AI の値に戻す", "↩ back to AI's value")
	tApvRemovedBefore  = i18n.New("(送らないことにした。u で AI の値に戻す)", "(not sent; u puts AI's value back)")
	tApvEditOnlyAdd    = i18n.New("書き換える欄はありません。+ で足せます", "no field to change; + adds one")
	tApvNoEditorFields = i18n.New("エディタで書く欄がありません", "no field is written in the editor")
	tApvAddedField     = i18n.New("＋ %s はあなたが足した欄です (AI はこの欄を変えていません)", "+ %s was added by you (AI did not change it)")
	tApvAddedMark      = i18n.New("＋", "+")
	tApvRemovedField   = i18n.New("✎ %s は送らないことにした (AI の値 %s)", "✎ %s is not sent (AI's value %s)")
	tApvAddedRow       = i18n.New("＋ あなたが足した変更", "+ added by you")
	tApvRowHead        = i18n.New("[新] %s", "[new] %s")
	tApvPickKeys       = i18n.New("enter 選ぶ   文字で絞る   esc 戻る", "enter choose   type to filter   esc back")
	tApvPickHead       = i18n.New("%s を選ぶ", "choose %s")
	tApvPlusHead       = i18n.New("足す欄・変更を選ぶ", "choose a field or a change to add")
	tApvPlusField      = i18n.New("(欄)", "(field)")
	tApvPlusRow        = i18n.New("(行)", "(change)")
	tApvPickNone       = i18n.New("(なし)", "(none)")
	tApvPickLocal      = i18n.New("[%d] %s (この承認で作る)", "[%d] %s (created by this approval)")
	tApvPickLoading    = i18n.New("読み込んでいます…", "Loading…")
	tApvPickEmpty      = i18n.New("選べるものがありません", "nothing to choose")
	tApvSaveFirst      = i18n.New("先に s で保存してから、変更を足してください", "save with s first, then add a change")
	// stage 4b: the fields of the entries that are not a task's (design-fields.md 2 章)
	tApvPlusCustomField = i18n.New("カスタムフィールド", "custom field")
	tApvFieldTitle      = i18n.New("題", "title")
	tApvFieldBody       = i18n.New("本文", "body")
	tApvFieldRepo       = i18n.New("リポジトリ", "repository")
	tApvFieldOwner      = i18n.New("責任者", "owner")
	tApvFieldColor      = i18n.New("色", "color")
	tApvFieldStatus     = i18n.New("状況", "status")
	tApvFieldBefore     = i18n.New("この前に", "before")
	tApvFieldAfter      = i18n.New("この後に", "after")
	tApvFieldMinutes    = i18n.New("時間 (分)", "minutes")
	tApvFieldEnteredOn  = i18n.New("日付", "date")
	tApvFieldLabels     = map[string]i18n.Text{
		"title": tApvFieldTitle, "body": tApvFieldBody, "repo": tApvFieldRepo, "owner": tApvFieldOwner,
		"color": tApvFieldColor, "status_type": tApvFieldStatus, "before": tApvFieldBefore, "after": tApvFieldAfter,
		"duration_minutes": tApvFieldMinutes, "entered_on": tApvFieldEnteredOn,
	}

	tApvDocTaskHead = i18n.New("# asagao: 承認待ち %s の [%d] (%s) を書き換えます。\n# 書いてある欄だけを変えられます (欄を足す・消すことはできません)。\n# 中身を変えずに閉じると、何も変えません。\n",
		"# asagao: changing [%[2]d] (%[3]s) of approval %[1]s.\n# Only the fields written here can be changed (none added or removed).\n# Close it unchanged to change nothing.\n")
	tApvDocTextHead = i18n.New("# asagao: 承認待ち %s の [%d] (%s) の本文を書き換えます。\n# この 2 行は消えます。下が本文 (Markdown) です。\n",
		"# asagao: changing the text of [%[2]d] (%[3]s) of approval %[1]s.\n# These 2 lines go. The text (Markdown) is below.\n")
	tApvDocNoStart = i18n.New("前付き (---) で始まっていません", "the file does not start with its front matter (---)")
	tApvDocNoEnd   = i18n.New("前付きの終わり (---) がありません", "the front matter has no end (---)")
	tApvDocBadLine = i18n.New("読めない行です: %s", "a line that cannot be read: %s")
	tApvDocBadKey  = i18n.New("この変更に無い欄です: %s (欄を足すことはできません)", "a field this change does not have: %s (none can be added)")
	tApvDocMissing = i18n.New("欄 %s がありません (欄を消すことはできません)", "the field %s is missing (none can be removed)")
	tApvDocNoBody  = i18n.New("この変更には説明がありません。--- の下には何も書けません", "this change has no description; nothing can be written below ---")
	tApvDocTooBig  = i18n.New("ファイルが大きすぎます (%d KiB まで)", "the file is too big (up to %d KiB)")
	tApvDocTwice   = i18n.New("欄 %s が 2 回あります", "the field %s is there twice")
	tApvDocNoLines = i18n.New("%s に改行があるので、エディタでは書き換えられません。enter で書き換えてください",
		"%s has a line break, so it cannot be changed in the editor: change it with enter")
)
