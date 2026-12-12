package ghsync

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// trustAll takes every signature and revokes nothing: the tests hand Sender operations
// themselves, as app.Publish does once it verified them.
type trustAll struct{}

func (trustAll) Verify([]byte, string) (bool, error) { return true, nil }
func (trustAll) Revoked(string) (bool, error)        { return false, nil }

// vf is o verified by trustAll.
func vf(t testing.TB, o outbox.Op) outbox.Verified {
	t.Helper()
	v, err := outbox.Verify(o, trustAll{})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Push sends only a push's payload: a verified operation that is not one, or has none, is
// refused before git is asked anything.
func TestPushNeedsAPushPayload(t *testing.T) {
	s, _ := sender(t)
	for name, o := range map[string]outbox.Op{
		"a create":         createOp(),
		"publish, no push": {ID: "p", Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalPublish},
		"respond, no push": {ID: "r", Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalRespond},
	} {
		if r := s.Push(ctx, vf(t, o)); r.Outcome != outbox.Refused || r.Message != say(tNoPush) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
