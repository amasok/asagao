package webauthn

import "github.com/amasok/asagao/internal/i18n"

// The errors of the identity check and the names of the passkey providers in both
// languages (Issue #46).
var (
	tInput             = i18n.New("本人確認の応答の形が違います", "the identity check's response is not of its form")
	tChallenge         = i18n.New("本人確認の challenge が、この承認のものではありません", "the identity check's challenge is not of this approval")
	tClientData        = i18n.New("本人確認の応答の種類か origin が、この画面のものではありません", "the identity check's response type or origin is not of this page")
	tRPID              = i18n.New("本人確認の応答が localhost のものではありません", "the identity check's response is not of localhost")
	tFlags             = i18n.New("本人確認で、利用者の確かめ (指紋など) がされていません", "the identity check did not verify the user (with a fingerprint, for one)")
	tUnknownCredential = i18n.New("登録されていない鍵です", "the key is not registered")
	tSignature         = i18n.New("本人確認の署名が合いません", "the identity check's signature does not match")
	tSignCount         = i18n.New("鍵の署名の回数が戻っています。鍵が写された疑いがあるので承認しません", "the key's signature count went back; the key may have been copied, so it does not approve")
	tKey               = i18n.New("使えない鍵です (P-256 の ECDSA か、2048 ビット以上の RSA だけ)", "the key cannot be used (only ECDSA on P-256 or RSA of 2048 bits or more)")

	tICloudKeychain  = i18n.New("iCloud キーチェーン", "iCloud Keychain")
	tChromeOnMac     = i18n.New("Chrome on Mac", "Chrome on Mac")
	tGooglePasswords = i18n.New("Google パスワードマネージャー", "Google Password Manager")
	tOnePassword     = i18n.New("1Password", "1Password")
	tBitwarden       = i18n.New("Bitwarden", "Bitwarden")
	tWindowsHello    = i18n.New("Windows Hello", "Windows Hello")
)
