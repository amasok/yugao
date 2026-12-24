package outbox

import (
	"bytes"
	"errors"
	"testing"
)

// checker is a Checker with a table: the signature it takes, the ids revoked, and an error
// to give. It records what it was asked.
type checker struct {
	sig     string
	revoked map[string]bool
	err     error
	revErr  error
	msgs    [][]byte
	asked   []string
}

func (c *checker) Verify(msg []byte, sig string) (bool, error) {
	c.msgs = append(c.msgs, msg)
	if c.err != nil {
		return false, c.err
	}
	return sig == c.sig, nil
}

func (c *checker) Revoked(id string) (bool, error) {
	c.asked = append(c.asked, id)
	if c.revErr != nil {
		return false, c.revErr
	}
	return c.revoked[id], nil
}

func signedPush() Op {
	return Op{ID: "op-1", ApprovalID: "ap-1", ChangeID: "ch-1", Seq: 1, Kind: KindPush, ApprovalKind: ApprovalPublish,
		Push:      &PushPayload{PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feature", OID: "abc"},
		Signature: "good"}
}

func TestVerifyGivesTheCheckedOperation(t *testing.T) {
	o := signedPush()
	c := &checker{sig: "good"}
	v, err := Verify(o, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.msgs) != 1 || !bytes.Equal(c.msgs[0], SignedMessage(o)) {
		t.Errorf("checked %q, want the signed message", c.msgs)
	}
	if want := []string{"ap-1", "ap-1#1"}; len(c.asked) != 2 || c.asked[0] != want[0] || c.asked[1] != want[1] {
		t.Errorf("revocations asked %v, want %v", c.asked, want)
	}
	if got := v.Op(); got.ID != o.ID || !bytes.Equal(SignedMessage(got), SignedMessage(o)) {
		t.Errorf("Op = %+v, want %+v", got, o)
	}
	// Changing the caller's copy after the check does not change what was checked.
	o.ID, o.Kind = "op-2", KindCreatePR
	if got := v.Op(); got.ID != "op-1" || got.Kind != KindPush {
		t.Errorf("Op after the caller's change = %+v", got)
	}
	// Nor does writing through its payload, or changing the copy Op gave.
	o.Push.OID = "evil"
	got := v.Op()
	got.ApprovalID, got.Push.Branch = "ap-other", "main"
	if p, _ := v.PushPayload(); v.Op().ApprovalID != "ap-1" || p != *signedPush().Push {
		t.Errorf("Op gives the verified operation itself, not a copy: it pushes %+v", p)
	}
}

func TestVerifyRefuses(t *testing.T) {
	boom := errors.New("key unreadable")
	for name, tc := range map[string]struct {
		c    *checker
		want error
	}{
		"bad signature":      {&checker{sig: "other"}, ErrBadSignature},
		"checker error":      {&checker{sig: "good", err: boom}, boom},
		"approval revoked":   {&checker{sig: "good", revoked: map[string]bool{"ap-1": true}}, ErrRevoked},
		"operation revoked":  {&checker{sig: "good", revoked: map[string]bool{"ap-1#1": true}}, ErrRevoked},
		"revocation unknown": {&checker{sig: "good", revErr: boom}, boom},
	} {
		t.Run(name, func(t *testing.T) {
			v, err := Verify(signedPush(), tc.c)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if v != (Verified{}) {
				t.Error("a refused operation is verified")
			}
		})
	}
}

// A signature checked against another operation's message does not verify this one.
func TestVerifyChecksThisOperationsMessage(t *testing.T) {
	o := signedPush()
	other := o
	other.Push = &PushPayload{PushURL: "https://evil.example/x.git", Branch: "feature", OID: "abc"}
	c := &checker{sig: "good"}
	if _, err := Verify(other, c); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(c.msgs[0], SignedMessage(o)) {
		t.Error("the message checked is not the operation's own")
	}
}

func TestZeroVerifiedPanics(t *testing.T) {
	for name, f := range map[string]func(Verified){
		"Op":          func(v Verified) { v.Op() },
		"PushPayload": func(v Verified) { v.PushPayload() },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("the zero Verified gave an operation")
				}
			}()
			f(Verified{})
		})
	}
}

func TestVerifiedPushPayload(t *testing.T) {
	c := &checker{sig: "good"}
	verify := func(o Op) Verified {
		t.Helper()
		v, err := Verify(o, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	pub := signedPush()
	if p, ok := verify(pub).PushPayload(); !ok || p != *pub.Push {
		t.Errorf("publish push = %+v, %v", p, ok)
	}
	rp := RespondPayload{PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "fix", HeadOID: "def"}
	resp := Op{ID: "op-r", ApprovalID: "ap-r", Kind: KindPush, ApprovalKind: ApprovalRespond, Respond: &rp,
		Push: &PushPayload{PushURL: "https://evil.example/x.git"}, Signature: "good"}
	if p, ok := verify(resp).PushPayload(); !ok || p != rp.PushPayload() {
		t.Errorf("respond push = %+v, %v (the respond payload's, not Push)", p, ok)
	}
	for name, o := range map[string]Op{
		"not a push":          {ID: "c", Kind: KindCreatePR, Create: &CreatePayload{}, Signature: "good"},
		"publish without":     {ID: "p", Kind: KindPush, ApprovalKind: ApprovalPublish, Signature: "good"},
		"respond without":     {ID: "r", Kind: KindPush, ApprovalKind: ApprovalRespond, Signature: "good"},
		"legacy kind without": {ID: "l", Kind: KindPush, Signature: "good"},
	} {
		if _, ok := verify(o).PushPayload(); ok {
			t.Errorf("%s: a push payload", name)
		}
	}
}
