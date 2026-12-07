package gitrepo

import "github.com/amasok/asagao/internal/i18n"

// The errors of running git, in both languages (Issue #184).
var (
	tTooLarge   = i18n.New("git の出力が大きすぎます", "git's output is too large")
	tTimedOut   = i18n.New("git %s: %s で打ち切りました", "git %s: stopped after %s")
	tBadRev     = i18n.New("コミットの指定が正しくありません: %q", "not a valid commit: %q")
	tRevMissing = i18n.New("コミットが見つかりません: %q", "commit not found: %q")
	tNoReflog   = i18n.New("HEAD の reflog がないため（core.logAllRefUpdates）、新しいコミットか amend・rebase かを見分けられません。"+
		"このコミットは読みませんでした。読むには `asagao git scan HEAD` を実行してください",
		"HEAD has no reflog (core.logAllRefUpdates), so a new commit cannot be told from an amend or a rebase. "+
			"This commit was not read; to read it, run `asagao git scan HEAD`")
)
