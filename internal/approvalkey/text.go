package approvalkey

import "github.com/amasok/asagao/internal/i18n"

// The errors of the approval key and of the list of the revoked approvals, in both
// languages.
var (
	tKeyWhat     = i18n.New("承認の鍵", "the approval key")
	tRevokedWhat = i18n.New("承認の取り消しの一覧", "the list of the revoked approvals")

	tNoKey          = i18n.New("承認の鍵がありません", "there is no approval key")
	tKeyNotMade     = i18n.New("承認の鍵を作れません: %w", "cannot make the approval key: %w")
	tBadID          = i18n.New("承認の ID の形ではありません", "not of the form of an approval ID")
	tTooLarge       = i18n.New("%s (%s) が大きすぎます", "%s (%s) is too large")
	tSwapped        = i18n.New("%s (%s) が読む間にすり替わったので使いません", "%s (%s) was swapped while it was read, so it is not used")
	tKeySize        = i18n.New("承認の鍵 (%s) の大きさが 32 バイトではないので使いません", "the approval key (%s) is not 32 bytes long, so it is not used")
	tNoHardLink     = i18n.New("%w (承認の鍵のフォルダのファイルシステムがハードリンクを作れないかもしれません)", "%w (the file system of the approval key's folder may not make hard links)")
	tDirSymlink     = i18n.New("%sのフォルダ (%s) がシンボリックリンクなので使いません", "the folder of %s (%s) is a symbolic link, so it is not used")
	tDirNotDir      = i18n.New("%sのフォルダ (%s) がフォルダではないので使いません", "the folder of %s (%s) is not a folder, so it is not used")
	tDirNotMine     = i18n.New("%sのフォルダ (%s) の持ち主が今の利用者ではないので使いません", "the folder of %s (%s) is not owned by the current user, so it is not used")
	tDirWritable    = i18n.New("%sのフォルダ (%s) をほかの利用者が書けるので使いません", "the folder of %s (%s) can be written by other users, so it is not used")
	tFileSymlink    = i18n.New("%s (%s) がシンボリックリンクなので使いません", "%s (%s) is a symbolic link, so it is not used")
	tFileNotRegular = i18n.New("%s (%s) が普通のファイルではないので使いません", "%s (%s) is not a regular file, so it is not used")
	tFileNotMine    = i18n.New("%s (%s) の持ち主が今の利用者ではないので使いません", "%s (%s) is not owned by the current user, so it is not used")
	tFilePerm       = i18n.New("%s (%s) の権限が 0600 ではないので使いません", "the permissions of %s (%s) are not 0600, so it is not used")
	tLockBusy       = i18n.New("承認の取り消しの一覧を、ほかのプロセスが使っています", "another process is using the list of the revoked approvals")
)

// The errors of the file of the passkeys (web-credentials.json, Issue #247).
var (
	tWebCredsWhat      = i18n.New("passkey のファイル", "the file of the passkeys")
	tWebCredsBusy      = i18n.New("passkey のファイルを、ほかのプロセスが使っています", "another process is using the file of the passkeys")
	tWebCredsSignature = i18n.New("passkey のファイルの署名が合わないので使いません。TUI の space w で登録し直してください", "the signature of the file of the passkeys does not match, so it is not used; register again with space w in the TUI")
	tWebCredsBroken    = i18n.New("passkey のファイルを読めないので使いません。TUI の space w で登録し直してください", "the file of the passkeys cannot be read, so it is not used; register again with space w in the TUI")
	tWebCredGone       = i18n.New("この passkey は登録から消されています", "this passkey was removed from the registered ones")
	tWebCredExists     = i18n.New("この passkey はもう登録されています", "this passkey is registered already")
	tTooManyWebCreds   = i18n.New("passkey は %d 個までです。使わない鍵を消してください", "up to %d passkeys; remove the ones not used")
	tBadCredential     = i18n.New("登録できない passkey です", "this passkey cannot be registered")
	tWebCredsIn        = i18n.New("%s (%s): %w", "%s (%s): %w")
)
