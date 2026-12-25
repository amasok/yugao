package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

func mergePayload() MergePayload {
	return MergePayload{Owner: "octo", Name: "hello", Number: 12, PRNodeID: "PR_12", Branch: "feat/x",
		HeadOID: strings.Repeat("a", 40), BaseBranch: "main", BaseRepo: "octo/hello", Method: MethodSquash}
}

// The fingerprint of a merge has the head and the base, the branch and the repository, and
// the method (design.md 6.2); GitHub's names are compared without case.
func TestMergeDigest(t *testing.T) {
	p := mergePayload()
	d := MergeDigest(p, "U_me")
	for name, edit := range map[string]func(*MergePayload){
		"head":      func(p *MergePayload) { p.HeadOID = strings.Repeat("b", 40) },
		"branch":    func(p *MergePayload) { p.Branch = "feat/y" },
		"base":      func(p *MergePayload) { p.BaseBranch = "release" },
		"base repo": func(p *MergePayload) { p.BaseRepo = "fork/hello" },
		"method":    func(p *MergePayload) { p.Method = MethodRebase },
		"number":    func(p *MergePayload) { p.Number = 13 },
		"node":      func(p *MergePayload) { p.PRNodeID = "PR_13" },
		"repo":      func(p *MergePayload) { p.Name = "world" },
	} {
		q := p
		edit(&q)
		if MergeDigest(q, "U_me") == d {
			t.Errorf("%s: the fingerprint did not change", name)
		}
		if len(MergeChanges(p, q)) == 0 {
			t.Errorf("%s: no change in words", name)
		}
	}
	if MergeDigest(p, "U_other") == d {
		t.Error("the viewer is not in the fingerprint")
	}
	q := p
	q.Owner, q.BaseRepo = "OCTO", "Octo/Hello"
	if MergeDigest(q, "U_me") != d {
		t.Error("the case of GitHub's names changed the fingerprint")
	}
}

func TestNewMergeApproval(t *testing.T) {
	at := time.Unix(100, 0)
	a := MergeApproval{ChangeID: "ch_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: at,
		Viewer: Viewer{ID: "U_me", Login: "me"}, Merge: mergePayload()}
	ops, err := NewMergeApproval(a)
	if err != nil {
		t.Fatal(err)
	}
	o := ops[0]
	if len(ops) != 1 || o.Kind != KindMerge || o.ApprovalKind != ApprovalMerge || o.Seq != 1 || o.State != Pending ||
		o.Merge == nil || o.Digest != MergeDigest(a.Merge, "U_me") {
		t.Fatalf("ops = %+v", ops)
	}
	// The signature covers the payload.
	before := string(SignedMessage(o))
	o.Merge.Method = MethodMerge
	if string(SignedMessage(o)) == before {
		t.Error("the signed message does not cover the merge's payload")
	}
	if SafeToResend(KindMerge) {
		t.Error("a merge is sent again without a look")
	}
	a.By = actor.AgentMCP("x")
	if _, err := NewMergeApproval(a); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent approved: %v", err)
	}
	a.By = actor.UserTUI
	a.Merge.Method = "FAST_FORWARD"
	if _, err := NewMergeApproval(a); !errors.Is(err, ErrBadMethod) {
		t.Errorf("a bad method: %v", err)
	}
}

// What the read again says before a merge is sent (design.md 6.6 の 1).
func TestMergeCheck(t *testing.T) {
	p := mergePayload()
	open := PRState{Found: true, NodeID: "PR_12", State: "OPEN", HeadOID: p.HeadOID, BaseBranch: "main", BaseRepo: "octo/hello"}
	for _, tc := range []struct {
		name    string
		edit    func(*PRState)
		decided bool
		outcome Outcome
		msg     string
	}{
		{name: "open, as approved", edit: func(*PRState) {}},
		{name: "base repo case", edit: func(s *PRState) { s.BaseRepo = "Octo/Hello" }},
		{name: "merged at the head", edit: func(s *PRState) { s.State = "MERGED" }, decided: true, outcome: Sent},
		{name: "merged at another head", edit: func(s *PRState) { s.State, s.HeadOID = "MERGED", strings.Repeat("c", 40) },
			decided: true, outcome: Sent, msg: "承認したものと違う head (ccccccc)"},
		{name: "merged, branch gone", edit: func(s *PRState) { s.State, s.BaseBranch = "MERGED", "" }, decided: true, outcome: Sent},
		{name: "closed", edit: func(s *PRState) { s.State = "CLOSED" }, decided: true, outcome: Refused, msg: "閉じられています"},
		{name: "head moved", edit: func(s *PRState) { s.HeadOID = strings.Repeat("d", 40) }, decided: true, outcome: Moved, msg: "head / base"},
		// GitHub changed the base (#367): thrown away with its approval, not held.
		{name: "base moved", edit: func(s *PRState) { s.BaseBranch = "release" }, decided: true, outcome: BaseMoved, msg: "base が変わりました"},
		{name: "base and head moved", edit: func(s *PRState) { s.BaseBranch, s.HeadOID = "release", strings.Repeat("d", 40) },
			decided: true, outcome: BaseMoved, msg: "base が変わりました"},
		{name: "merged into another base", edit: func(s *PRState) { s.State, s.BaseBranch = "MERGED", "release" }, decided: true, outcome: Sent},
		{name: "closed, base moved", edit: func(s *PRState) { s.State, s.BaseBranch = "CLOSED", "release" }, decided: true, outcome: Refused,
			msg: "閉じられています"},
		{name: "base repo moved", edit: func(s *PRState) { s.BaseRepo = "fork/hello" }, decided: true, outcome: Moved, msg: "head / base"},
		{name: "not found", edit: func(s *PRState) { s.Found = false }, decided: true, outcome: Moved, msg: "ありません"},
		{name: "another node", edit: func(s *PRState) { s.NodeID = "PR_99" }, decided: true, outcome: Moved, msg: "ありません"},
		{name: "a state not known", edit: func(s *PRState) { s.State = "UNKNOWN" }, decided: true, outcome: Refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := open
			tc.edit(&s)
			r, decided := MergeCheck(p, s)
			if decided != tc.decided {
				t.Fatalf("decided = %v (%+v)", decided, r)
			}
			if !decided {
				return
			}
			if r.Outcome != tc.outcome || !strings.Contains(r.Message+r.Result.Warning, tc.msg) {
				t.Errorf("report = %+v", r)
			}
		})
	}
}
