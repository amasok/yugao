package outbox

import (
	"fmt"

	"github.com/amasok/yugao/internal/i18n"
)

// ErrRevoked is why an operation of an approval that was discarded or done is held when
// it is found to be sent again.
var ErrRevoked = i18n.Errorf(tRevoked)

// Checker checks an approval's signature with the key only the host has, and whether it
// was revoked (app.Signer, approvalkey).
type Checker interface {
	Verify(msg []byte, sig string) (bool, error)
	Revoked(id string) (bool, error)
}

// Verified is an operation whose signature was checked and that was not revoked: what the
// methods of app.RemoteSender that read or write GitHub take (ADR 0100, design.md 7.5). Only
// Verify makes one; its operation is unexported, so neither a conversion nor a composite
// literal outside this package makes one that holds an operation, and the zero value holds
// none (Op panics on it).
type Verified struct {
	op *Op
}

// Verify checks o's signature with c, then that neither its approval nor o itself (RevokeID)
// was revoked, and gives o verified. ErrBadSignature: the signature does not match;
// ErrRevoked: revoked; any other error is c's, as it came.
func Verify(o Op, c Checker) (Verified, error) {
	o = o.clone() // what is checked is what is held, whatever the caller does with its own
	ok, err := c.Verify(SignedMessage(o), o.Signature)
	if err != nil {
		return Verified{}, err
	}
	if !ok {
		return Verified{}, ErrBadSignature
	}
	// Both the approval and the operation itself (design.md 5.2 of request-reviewers: the
	// push and the create of an approval with a review request are revoked once the pull
	// request is made, the approval when the request is through).
	for _, id := range []string{o.ApprovalID, RevokeID(o.ApprovalID, o.Seq)} {
		revoked, err := c.Revoked(id)
		if err != nil {
			return Verified{}, err
		}
		if revoked {
			return Verified{}, ErrRevoked
		}
	}
	return Verified{op: &o}, nil
}

// Op is the verified operation, copied with its payloads and all that is in them (clone):
// what is written through it changes nothing of what was checked. It panics on the zero
// Verified: one that Verify did not make is a mistake in the code, never something to send.
func (v Verified) Op() Op {
	if v.op == nil {
		panic("outbox: an operation that was not verified")
	}
	return v.op.clone()
}

// PushPayload is what a verified push sends: the payload of the push of an approval to
// publish, or the one made from an approval to respond's (false: not a push, or without
// its payload).
func (v Verified) PushPayload() (PushPayload, bool) {
	o := v.Op()
	if o.Kind != KindPush {
		return PushPayload{}, false
	}
	if o.ApprovalKind == ApprovalRespond {
		if o.Respond == nil {
			return PushPayload{}, false
		}
		return o.Respond.PushPayload(), true
	}
	if o.Push == nil {
		return PushPayload{}, false
	}
	return *o.Push, true
}

// RevokeID is what revokes operation seq of approval approvalID alone (Checker.Revoked).
func RevokeID(approvalID string, seq int) string { return fmt.Sprintf("%s#%d", approvalID, seq) }
