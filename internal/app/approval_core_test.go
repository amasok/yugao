package app

import (
	"errors"
	"slices"
	"testing"
	"time"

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

// opTx is a transaction that takes operations only: each is told to wrote, and fails with err.
type opTx struct {
	Tx
	wrote func(outbox.Op)
	err   error
}

func (t opTx) UpdateOp(o outbox.Op) error {
	t.wrote(o)
	return t.err
}

// discardOp revokes before it writes: the revocation is there though the store's write
// fails, and nothing is written when the revocation fails.
func TestDiscardOpRevokesFirst(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	bad := errors.New("bad")
	push := outbox.Op{ID: "op-1", ApprovalID: "ap-1", Seq: 1, Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalPublish, State: outbox.Held}
	merge := outbox.Op{ID: "op-2", ApprovalID: "ap-2", Seq: 1, Kind: outbox.KindMerge, ApprovalKind: outbox.ApprovalMerge, State: outbox.Failed}
	sending := push
	sending.State = outbox.Sending
	for name, tc := range map[string]struct {
		op          outbox.Op
		keepCleanup bool
		revokeErr   error
		writeErr    error
		want        []string
		err         error
	}{
		"publish":                {op: push, want: []string{"ap-1", "discarded"}},
		"merge":                  {op: merge, want: []string{outbox.RevokeCleanupID("ap-2"), "ap-2", "discarded"}},
		"merge, cleanup kept":    {op: merge, keepCleanup: true, want: []string{"ap-2", "discarded"}},
		"the write fails":        {op: push, writeErr: bad, want: []string{"ap-1", "discarded"}, err: bad},
		"the revocation fails":   {op: push, revokeErr: bad, want: []string{"ap-1"}, err: bad},
		"one that is being sent": {op: sending, want: []string{"ap-1"}, err: outbox.ErrSending},
	} {
		var did []string
		tx := opTx{wrote: func(o outbox.Op) { did = append(did, string(o.State)) }, err: tc.writeErr}
		o, err := discardOp(tx, tc.op, tc.keepCleanup, func(id string) error {
			did = append(did, id)
			return tc.revokeErr
		}, at)
		if !errors.Is(err, tc.err) || !slices.Equal(did, tc.want) {
			t.Errorf("%s: did %q, %v; want %q, %v", name, did, err, tc.want, tc.err)
		}
		if tc.err == nil && (o.State != outbox.Discarded || !o.UpdatedAt.Equal(at)) {
			t.Errorf("%s: gave %+v", name, o)
		}
	}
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
