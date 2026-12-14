package webauthn

import (
	"encoding/hex"

	"github.com/amasok/asagao/internal/i18n"
)

// KeyLabel is how a key is named on the screens: its id's first 8 hex digits.
func KeyLabel(id []byte) string {
	s := hex.EncodeToString(id)
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}

// knownAuthenticators are the AAGUIDs of a few passkey providers. An AAGUID is the
// authenticator's own word (the attestation is "none"): the name is shown as said, not as
// checked.
var knownAuthenticators = map[string]i18n.Text{
	"fbfc3007154e4ecc8c0b6e020557d7bd": tICloudKeychain,
	"adce000235bcc60a648b0b25f1f05503": tChromeOnMac,
	"ea9b8d664d011d213ce4b6b48cb575d4": tGooglePasswords,
	"bada5566a7aa401fbd9645619a55120d": tOnePassword,
	"d548826e79b4db40a3d811116f7e8349": tBitwarden,
	"08987058cadc4b81b6e130de50dcbe96": tWindowsHello,
}

// AuthenticatorName is the name of the authenticator aaguid says it is ("" when unknown),
// in i18n.Default().
func AuthenticatorName(aaguid []byte) string {
	return AuthenticatorNameIn(i18n.Default(), aaguid)
}

// AuthenticatorNameIn is AuthenticatorName in l.
func AuthenticatorNameIn(l i18n.Lang, aaguid []byte) string {
	t, ok := knownAuthenticators[hex.EncodeToString(aaguid)]
	if !ok {
		return ""
	}
	return t.In(l)
}
