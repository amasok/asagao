package webauthn

import (
	"encoding/hex"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The errors of the identity check and the providers' names are pairs (Issue #46).
func TestTextsInEnglish(t *testing.T) {
	for _, err := range []error{ErrInput, ErrChallenge, ErrClientData, ErrRPID, ErrFlags,
		ErrUnknownCredential, ErrSignature, ErrSignCount, ErrKey} {
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
	icloud, _ := hex.DecodeString("fbfc3007154e4ecc8c0b6e020557d7bd")
	if got := AuthenticatorNameIn(i18n.En, icloud); got != "iCloud Keychain" {
		t.Errorf("English name = %q", got)
	}
	if got := AuthenticatorName(icloud); got != "iCloud キーチェーン" {
		t.Errorf("Japanese name = %q", got)
	}
	if got := AuthenticatorNameIn(i18n.En, make([]byte, 16)); got != "" {
		t.Errorf("unknown = %q", got)
	}
}
