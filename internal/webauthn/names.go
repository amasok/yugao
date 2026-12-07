package webauthn

import "encoding/hex"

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
var knownAuthenticators = map[string]string{
	"fbfc3007154e4ecc8c0b6e020557d7bd": "iCloud キーチェーン",
	"adce000235bcc60a648b0b25f1f05503": "Chrome on Mac",
	"ea9b8d664d011d213ce4b6b48cb575d4": "Google パスワードマネージャー",
	"bada5566a7aa401fbd9645619a55120d": "1Password",
	"d548826e79b4db40a3d811116f7e8349": "Bitwarden",
	"08987058cadc4b81b6e130de50dcbe96": "Windows Hello",
}

// AuthenticatorName is the name of the authenticator aaguid says it is ("" when unknown).
func AuthenticatorName(aaguid []byte) string {
	return knownAuthenticators[hex.EncodeToString(aaguid)]
}
