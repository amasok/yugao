package app

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// signedOps are an approval's push and create, signed by s.
func signedOps(s *fakeSigner) []outbox.Op {
	ops := []outbox.Op{
		{ID: "op-1", ApprovalID: "ap-1", ChangeID: "ch-1", Seq: 1, Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalPublish,
			Push: &outbox.PushPayload{PushURL: "https://github.com/octo/hello.git", Branch: "feat", OID: "abc"}},
		{ID: "op-2", ApprovalID: "ap-1", ChangeID: "ch-1", Seq: 2, Kind: outbox.KindCreatePR, ApprovalKind: outbox.ApprovalPublish,
			Create: &outbox.CreatePayload{Head: "feat", Base: "main"}},
	}
	for i := range ops {
		ops[i].Signature, _ = s.Sign(outbox.SignedMessage(ops[i]))
	}
	return ops
}

// verify gives the row of the approval, verified, and refuses an approval with a row not
// signed here (even another row than the one sent), one revoked, and a row not among them.
func TestApprovalCoreVerify(t *testing.T) {
	t.Parallel()
	s := &fakeSigner{}
	core := approvalCore{signer: s}
	ops := signedOps(s)

	// o as read earlier: changed since (not what was signed); the row is what is verified.
	read := ops[1]
	read.Create = &outbox.CreatePayload{Head: "evil", Base: "main"}
	v, err := core.verify(read, ops)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Op(); got.Create.Head != "feat" {
		t.Errorf("verified %+v, want the signed row", got.Create)
	}

	forged := append([]outbox.Op(nil), ops...)
	forged[0].Push = &outbox.PushPayload{PushURL: "https://evil.example/x.git", Branch: "feat", OID: "abc"}
	if _, err := core.verify(ops[1], forged); !errors.Is(err, outbox.ErrBadSignature) {
		t.Errorf("another row forged: err = %v", err)
	}
	if _, err := core.verify(outbox.Op{ID: "op-9", ApprovalID: "ap-1"}, ops); !errors.Is(err, errNotInApproval) {
		t.Errorf("a row not in the approval: err = %v", err)
	}
	for _, id := range []string{"ap-1", "ap-1#2"} {
		r := &fakeSigner{}
		_ = r.Revoke(id)
		if _, err := (approvalCore{signer: r}).verify(ops[1], ops); !errors.Is(err, outbox.ErrRevoked) {
			t.Errorf("%s revoked: err = %v", id, err)
		}
	}
	// The push's own revocation does not stop the create.
	r := &fakeSigner{}
	_ = r.Revoke("ap-1#1")
	if _, err := (approvalCore{signer: r}).verify(ops[1], ops); err != nil {
		t.Errorf("another row revoked alone: err = %v", err)
	}
}

func TestVerifyMessage(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]string{
		outbox.ErrBadSignature:        outbox.ErrBadSignature.Error(),
		outbox.ErrRevoked:             ErrRevoked.Error(),
		errors.New("key \x1b[31mred"): "key [31mred",
	} {
		if got := verifyMessage(err); got != want {
			t.Errorf("verifyMessage(%v) = %q, want %q", err, got, want)
		}
	}
}
