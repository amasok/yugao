package outbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// hmacChecker is a Checker with a key of its own, as the host's approval key: a signature
// holds only for the bytes it was made of (#158).
type hmacChecker struct{ key []byte }

func (c hmacChecker) sign(msg []byte) string {
	h := hmac.New(sha256.New, c.key)
	h.Write(msg)
	return hex.EncodeToString(h.Sum(nil))
}

func (c hmacChecker) Verify(msg []byte, sig string) (bool, error) {
	return hmac.Equal([]byte(sig), []byte(c.sign(msg))), nil
}

func (hmacChecker) Revoked(string) (bool, error) { return false, nil }

// signedKinds are an operation of every signed message (v1: publish_pr's push and create;
// v2: the other approvals' and publish_pr's review request), with every field the message
// holds set.
func signedKinds() map[string]Op {
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	base := Op{ID: "op_1", ChangeID: "chg_1", ApprovalID: "apv_1", Seq: 1, Target: "thr_1",
		Marker: "abcdefghijABCDEFGHIJ01", Digest: "d1", ApprovedBy: actor.UserTUI, ApprovedAt: at,
		Viewer: Viewer{ID: "U_me", Login: "me"}}
	with := func(f func(o *Op)) Op {
		o := base
		f(&o)
		return o
	}
	return map[string]Op{
		"v1 push": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Target = ApprovalPublish, KindPush, ""
			o.Push = &PushPayload{PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x", OID: "bbb"}
		}),
		"v1 create": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Target, o.Seq = ApprovalPublish, KindCreatePR, "", 2
			o.Create = &CreatePayload{PushURL: "https://github.com/octo/hello.git", Owner: "octo", Name: "hello", Base: "main", Title: "t"}
		}),
		"v2 publish request": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Seq = ApprovalPublish, KindRequest, 3
			o.Request = &RequestPayload{Owner: "octo", Name: "hello", Users: []Reviewer{{ID: "U_a", Login: "alice"}}}
		}),
		"v2 respond": with(func(o *Op) {
			o.ApprovalKind, o.Kind = ApprovalRespond, KindReply
			o.Respond = &RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", Body: "b"}
		}),
		"v2 merge": with(func(o *Op) {
			o.ApprovalKind, o.Kind = ApprovalMerge, KindMerge
			o.Merge = &MergePayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", Branch: "feat/x", HeadOID: "bbb"}
		}),
		"v2 publish stack": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Target = ApprovalPublishStack, KindPublishStack, ""
			o.PublishStack = &PublishStackPayload{Owner: "octo", Name: "hello", Layers: []PublishLayer{{ChangeID: "chg_1", Head: "feat/x"}}}
		}),
		"v2 review": with(func(o *Op) {
			o.ApprovalKind, o.Kind = ApprovalReview, KindReply
			o.Review = &ReviewPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", HeadOID: "bbb"}
		}),
		"v2 edit": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Target = ApprovalEdit, KindUpdatePR, ""
			o.Edit = &EditPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", SetBody: true, AfterBody: "b"}
		}),
		"v2 artifact": with(func(o *Op) {
			o.ApprovalKind, o.Kind, o.Target = ApprovalArtifact, KindPutArtifact, ""
			o.Artifact = &ArtifactPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", ViewerDBID: 7,
				ArtifactName: "report", Type: "generic", AfterBody: "b", CommitOID: "bbb", ProposedBy: "agent:cli"}
		}),
	}
}

// Each field the signature covers, changed alone after the approval was signed, makes
// Verify refuse it with ErrBadSignature: taking a field out of SignedMessage (signedV1 or
// signedV2) lets that field be written from elsewhere and still be sent (#158).
func TestAttackEveryFieldOfTheSignature(t *testing.T) {
	t.Parallel()
	c := hmacChecker{key: []byte("the host's key")}
	fields := map[string]func(o *Op){
		"ID":           func(o *Op) { o.ID = "op_x" },
		"ApprovalID":   func(o *Op) { o.ApprovalID = "apv_x" },
		"ChangeID":     func(o *Op) { o.ChangeID = "chg_x" },
		"Seq":          func(o *Op) { o.Seq += 10 },
		"Marker":       func(o *Op) { o.Marker = "ZZZZZZZZZZZZZZZZZZZZZZ" },
		"ApprovedBy":   func(o *Op) { o.ApprovedBy = actor.UserWeb },
		"ApprovedAt":   func(o *Op) { o.ApprovedAt = o.ApprovedAt.Add(time.Nanosecond) },
		"Digest":       func(o *Op) { o.Digest = "d2" },
		"Viewer.ID":    func(o *Op) { o.Viewer.ID = "U_x" },
		"Viewer.Login": func(o *Op) { o.Viewer.Login = "x" },
		// The kind, to one whose payload is the same field (so that only the kind differs).
		"Kind": func(o *Op) {
			switch o.Kind {
			case KindPush:
				o.Kind = KindResolve // v1 still, its payload still Push
			case KindCreatePR:
				o.Kind = KindPush
				o.Push = &PushPayload{}
			case KindRequest:
				o.Kind = KindMerge // v1 then: the respond case is the one that changes the kind alone in v2
			case KindReply:
				o.Kind = KindComment
			default:
				o.Kind = KindReply
			}
		},
		"payload": func(o *Op) {
			switch {
			case o.Push != nil:
				p := *o.Push
				p.OID = "ccc"
				o.Push = &p
			case o.Create != nil:
				p := *o.Create
				p.Title = "other"
				o.Create = &p
			case o.Request != nil:
				o.Request = &RequestPayload{Owner: "octo", Name: "hello", Users: []Reviewer{{ID: "U_b", Login: "bob"}}}
			case o.Respond != nil:
				p := *o.Respond
				p.Body = "other"
				o.Respond = &p
			case o.Merge != nil:
				p := *o.Merge
				p.HeadOID = "ccc"
				o.Merge = &p
			case o.Review != nil:
				p := *o.Review
				p.HeadOID = "ccc"
				o.Review = &p
			case o.Edit != nil:
				p := *o.Edit
				p.AfterBody = "other"
				o.Edit = &p
			case o.Artifact != nil:
				p := *o.Artifact
				p.AfterBody = "other"
				o.Artifact = &p
			case o.PublishStack != nil:
				p := *o.PublishStack
				p.Layers = []PublishLayer{{ChangeID: "chg_1", Head: "feat/x", Title: "other"}}
				o.PublishStack = &p
			}
		},
	}
	for kind, o := range signedKinds() {
		o.Signature = c.sign(SignedMessage(o))
		if _, err := Verify(o, c); err != nil {
			t.Fatalf("%s: the signed operation is refused: %v", kind, err)
		}
		cases := fields
		if o.ApprovalKind != ApprovalPublish || o.Kind == KindRequest {
			// v2 also covers the thread and the approval's kind.
			cases = map[string]func(o *Op){
				"Target": func(o *Op) { o.Target = "thr_x" },
				// A kind the switch of signedV2 does not know: the payload is still Respond's,
				// so that only the kind differs where it is respond_pr.
				"ApprovalKind": func(o *Op) { o.ApprovalKind = "other_pr" },
			}
			for k, f := range fields {
				cases[k] = f
			}
		}
		for name, f := range cases {
			x := o
			f(&x)
			if _, err := Verify(x, c); !errors.Is(err, ErrBadSignature) {
				t.Errorf("%s: %s changed: Verify = %v, want ErrBadSignature", kind, name, err)
			}
		}
	}
}
