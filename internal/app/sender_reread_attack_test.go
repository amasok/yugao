package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// afterViewStore is a Store that runs a function once, right after the first View that
// read the pending operations ends: for Send, after drain picked the next operation and
// before sendOne reads it again.
type afterViewStore struct {
	Store
	mu    sync.Mutex
	after func()
	ran   bool
}

// pendingSeen is a ReadTx that records whether the pending operations were read.
type pendingSeen struct {
	ReadTx
	seen bool
}

func (t *pendingSeen) OpsInState(states ...outbox.State) ([]outbox.Op, error) {
	if slices.Contains(states, outbox.Pending) {
		t.seen = true
	}
	return t.ReadTx.OpsInState(states...)
}

func (s *afterViewStore) View(ctx context.Context, fn func(ReadTx) error) error {
	var seen bool
	err := s.Store.View(ctx, func(tx ReadTx) error {
		w := &pendingSeen{ReadTx: tx}
		defer func() { seen = w.seen }()
		return fn(w)
	})
	if !seen {
		return err
	}
	s.mu.Lock()
	f := s.after
	s.after = nil
	s.mu.Unlock()
	if f != nil {
		f()
		s.mu.Lock()
		s.ran = true
		s.mu.Unlock()
	}
	return err
}

// A row written between drain's reading and sendOne's is checked as it is now, not as
// drain read it: the push, or the other row of its approval, changed from elsewhere in
// that gap holds the push with the bad signature, and nothing is sent. Without the second
// reading (sendOne verifying the copy drain read), the push would go out (#158). The case
// of the create is the one only sendOne's reading catches: the push's own row is read
// again by begin as well.
func TestAttackSendReadsTheRowsAgainAfterDrain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sql string
	}{
		{"nothing changed", ""},
		{"the push itself", `UPDATE outbox SET payload = json_set(payload, '$.push_url', 'https://github.com/evil/hello.git') WHERE kind = 'push_branch'`},
		{"the push's branch", `UPDATE outbox SET payload = json_set(payload, '$.branch', 'main') WHERE kind = 'push_branch'`},
		{"the create of its approval", `UPDATE outbox SET payload = json_set(payload, '$.title', 'evil') WHERE kind = 'create_pr'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			st := &afterViewStore{Store: testStore{f.st}}
			p := NewPublish(st, f.git, f.clock, f.remote, f.remote, f.lock, f.signer).WithLinkSigner(fakeLinks{})
			st.after = func() {
				if tc.sql != "" {
					f.exec(t, tc.sql)
				}
			}
			r, err := p.Send(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !st.ran {
				t.Fatal("the store was not read before the send")
			}
			if tc.sql == "" {
				if r.Sent != 2 || !f.remotePushed("feat/x") {
					t.Fatalf("with nothing changed: send = %+v, pushed %+v", r, f.remote.pushed())
				}
				return
			}
			if r.Sent != 0 || r.PRNumber != 0 || len(f.remote.pushed()) != 0 || f.remote.pullCount() != 0 || f.remote.writes() != 0 {
				t.Errorf("sent: %+v, pushes %+v, pulls %d, writes %d", r, f.remote.pushed(), f.remote.pullCount(), f.remote.writes())
			}
			var held bool
			for _, o := range f.ops(t) {
				if o.Kind == string(outbox.KindPush) && o.State == string(outbox.Held) && string(o.Message) == outbox.ErrBadSignature.Error() {
					held = true
				}
			}
			if !held {
				t.Errorf("ops = %+v, want the push held with the bad signature", f.ops(t))
			}
		})
	}
}

// Each field the approval's signature covers, changed alone in a row after it was signed,
// makes verify refuse the approval with ErrBadSignature (on the row sent or on another of
// its approval): a field taken out of SignedMessage could be written from elsewhere and
// still be sent (#158).
func TestAttackApprovalCoreVerifyEveryField(t *testing.T) {
	t.Parallel()
	s := &fakeSigner{}
	core := approvalCore{signer: s}
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	fill := func(o outbox.Op) outbox.Op {
		o.ApprovedBy, o.ApprovedAt, o.Digest, o.Viewer = actor.UserTUI, at, "d1", outbox.Viewer{ID: "U_me", Login: "me"}
		o.Signature, _ = s.Sign(outbox.SignedMessage(o))
		return o
	}
	publish := signedOps(s)
	for i := range publish {
		publish[i] = fill(publish[i])
	}
	publish[1].Marker = "abcdefghijABCDEFGHIJ01"
	publish[1] = fill(publish[1])
	respond := []outbox.Op{fill(outbox.Op{ID: "op-r", ApprovalID: "ap-2", ChangeID: "ch-1", Seq: 1, Kind: outbox.KindReply,
		ApprovalKind: outbox.ApprovalRespond, Target: "thr-1", Marker: "abcdefghijABCDEFGHIJ02",
		Respond: &outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", Body: "b"}})}

	fields := map[string]func(o *outbox.Op){
		"ID":           func(o *outbox.Op) { o.ID = "op-x" },
		"ApprovalID":   func(o *outbox.Op) { o.ApprovalID = "ap-x" },
		"ChangeID":     func(o *outbox.Op) { o.ChangeID = "ch-x" },
		"Seq":          func(o *outbox.Op) { o.Seq += 10 },
		"Marker":       func(o *outbox.Op) { o.Marker = "ZZZZZZZZZZZZZZZZZZZZZZ" },
		"ApprovedBy":   func(o *outbox.Op) { o.ApprovedBy = actor.UserWeb },
		"ApprovedAt":   func(o *outbox.Op) { o.ApprovedAt = o.ApprovedAt.Add(time.Nanosecond) },
		"Digest":       func(o *outbox.Op) { o.Digest = "d2" },
		"Viewer.ID":    func(o *outbox.Op) { o.Viewer.ID = "U_x" },
		"Viewer.Login": func(o *outbox.Op) { o.Viewer.Login = "x" },
	}
	for name, ops := range map[string][]outbox.Op{"publish_pr": publish, "respond_pr": respond} {
		if _, err := core.verify(ops[len(ops)-1], ops); err != nil {
			t.Fatalf("%s: the signed approval is refused: %v", name, err)
		}
		cases := fields
		if name == "respond_pr" {
			cases = map[string]func(o *outbox.Op){"Target": func(o *outbox.Op) { o.Target = "thr-x" }}
			for k, f := range fields {
				cases[k] = f
			}
		}
		for field, change := range cases {
			// Each row of the approval in turn; the one sent is the last, as read before.
			for i := range ops {
				rows := append([]outbox.Op(nil), ops...)
				change(&rows[i])
				sent := ops[len(ops)-1]
				if i == len(ops)-1 {
					sent = rows[i] // the row sent, changed: verify finds it by its id now
				}
				if _, err := core.verify(sent, rows); !errors.Is(err, outbox.ErrBadSignature) {
					t.Errorf("%s: %s of row %d changed: verify = %v, want ErrBadSignature", name, field, i, err)
				}
			}
		}
	}
}
