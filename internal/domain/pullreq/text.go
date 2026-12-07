package pullreq

import "github.com/amasok/asagao/internal/i18n"

// The words of a pull request's mark and details, in both languages (Issue #184).
var (
	tStatusDraft    = i18n.New("下書き", "Draft")
	tStatusChanges  = i18n.New("要修正", "Changes")
	tStatusApproved = i18n.New("承認済", "Approved")
	tStatusInReview = i18n.New("レビュー中", "In review")
	tStatusOpen     = i18n.New("オープン", "Open")
	tStatusMerged   = i18n.New("マージ済", "Merged")
	tStatusClosed   = i18n.New("クローズ", "Closed")

	tBadgeExternal = i18n.New(" 外", " ext")
	tBadgeCIFailed = i18n.New(" CI失敗", " CI failed")

	tStateDraft  = i18n.New("下書き", "Draft")
	tStateOpen   = i18n.New("オープン", "Open")
	tStateMerged = i18n.New("マージ済み", "Merged")
	tStateClosed = i18n.New("クローズ", "Closed")

	tReviewApproved  = i18n.New("承認", "Approved")
	tReviewChanges   = i18n.New("変更の依頼", "Changes requested")
	tReviewCommented = i18n.New("コメント", "Commented")
	tReviewDismissed = i18n.New("取り下げ", "Dismissed")
	tReviewRequested = i18n.New("依頼中", "Requested")

	tCISuccess = i18n.New("CI 成功", "CI passed")
	tCIFailure = i18n.New("CI 失敗", "CI failed")
	tCIPending = i18n.New("CI 実行中", "CI running")

	tAgoNow     = i18n.New("たった今", "just now")
	tAgoMinutes = i18n.NewN("%d 分前", "%d minute ago", "%d minutes ago")
	tAgoHours   = i18n.NewN("%d 時間前", "%d hour ago", "%d hours ago")
	tAgoDays    = i18n.NewN("%d 日前", "%d day ago", "%d days ago")
)
