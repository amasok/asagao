package tokenstore

import "github.com/amasok/asagao/internal/i18n"

// The errors of the token stores, in both languages (Issue #184).
var (
	tLinkNotDir       = i18n.New("トークンの保存先 %s のリンク先がフォルダではありません", "the token store %s points to something that is not a folder")
	tNotDir           = i18n.New("トークンの保存先 %s がフォルダではありません", "the token store %s is not a folder")
	tFileNotRegular   = i18n.New("トークンのファイル %s が通常のファイルではありません (%v)", "the token file %s is not a regular file (%v)")
	tLinkNotRegular   = i18n.New("トークンのファイル %s のリンク先が通常のファイルではありません (%v)", "the token file %s points to something that is not a regular file (%v)")
	tFileTooLarge     = i18n.New("トークンのファイル %s が大きすぎるので読みません (64 KiB まで)", "the token file %s is too large to read (at most 64 KiB)")
	tSubjectFile      = i18n.New("トークンのファイル %s", "the token file %s")
	tSubjectDir       = i18n.New("トークンのフォルダ %s", "the token folder %s")
	tSubjectLinkFile  = i18n.New("トークンの保存先 %s はシンボリックリンクで、リンク先のファイル %s", "the file %[2]s that the token store %[1]s (a symbolic link) points to")
	tSubjectLinkDir   = i18n.New("トークンの保存先 %s はシンボリックリンクで、リンク先のフォルダ %s", "the folder %[2]s that the token store %[1]s (a symbolic link) points to")
	tOwnerUnknown     = i18n.New("%s の持ち主を確かめられません", "the owner of %s cannot be checked")
	tNotOwner         = i18n.New("%s の持ち主が自分ではありません", "%s is not yours")
	tOthersWrite      = i18n.New("%s にほかの人も書き込めます (%v)。ほかの人が書き込めないようにしてください: %s", "others can write to %s (%v); make it so that they cannot: %s")
	tFixChmod         = i18n.New("chmod go-w で、グループとほかの人の書き込みを外す", "take away the group's and others' write permission with chmod go-w")
	tLegacyUnreadable = i18n.New("旧名 %s で保存したログインを読めません: %w", "the login saved under the old name %s cannot be read: %w")
)
