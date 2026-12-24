package outbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// v1Checker checks a signature as the approval key does (HMAC-SHA256, hex).
type v1Checker []byte

func (k v1Checker) Verify(message []byte, signature string) (bool, error) {
	m := hmac.New(sha256.New, k)
	m.Write(message)
	return hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(signature)), nil
}

func (k v1Checker) Revoked(string) (bool, error) { return false, nil }

// The signatures of the first stage (v1), made of the bytes signed then and written here as
// they were, still check, whether the operation has no approval kind (as it had then) or
// the publish_pr the store reads it as (#340).
func TestV1SignaturesStillCheck(t *testing.T) {
	ops, err := NewApproval(approval(actor.UserTUI))
	if err != nil {
		t.Fatal(err)
	}
	key := v1Checker("a key of the test")
	for i, then := range []string{basePushMsg, baseCreateMsg} {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(then))
		sig := hex.EncodeToString(m.Sum(nil))
		for _, kind := range []ApprovalKind{"", ApprovalPublish} {
			o := ops[i]
			o.ApprovalKind, o.Signature = kind, sig
			if got := string(SignedMessage(o)); got != then {
				t.Errorf("%s of kind %q: the message changed:\n%s", o.Kind, kind, got)
			}
			if o.Digest != baseDigest {
				t.Errorf("%s: digest %s", o.Kind, o.Digest)
			}
			if _, err := Verify(o, key); err != nil {
				t.Errorf("%s of kind %q: %v", o.Kind, kind, err)
			}
		}
		// Another kind does not take the signature.
		o := ops[i]
		o.ApprovalKind, o.Signature = ApprovalRespond, sig
		if _, err := Verify(o, key); err == nil {
			t.Errorf("%s: v1's signature checked as respond_pr's", o.Kind)
		}
	}
}
