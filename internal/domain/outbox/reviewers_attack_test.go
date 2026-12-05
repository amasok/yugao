package outbox

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Values the code of 722b9e3 (before the review requests) gave for the same inputs: an
// approval that picks no reviewer is the bytes it was (design.md 4.1, 4.2, 4.3).
const (
	baseDigest    = "e9d30221b1f9830fc4a1f36b0431979aebd7cb30974d3115bb91d3213f97fe99"
	basePushMsg   = "[\"yugao-approval-v1\",\"op_1\",\"apv_1\",\"chg_1\",1,\"push_branch\",\"\",\"user:tui\",1796378400000000000,\"e9d30221b1f9830fc4a1f36b0431979aebd7cb30974d3115bb91d3213f97fe99\",\"U_me\",\"me\",{\"push_url\":\"https://github.com/octo/hello.git\",\"remote\":\"origin\",\"branch\":\"feat/x\",\"oid\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"push_runs\":\"\"}]"
	baseCreateMsg = "[\"yugao-approval-v1\",\"op_2\",\"apv_1\",\"chg_1\",2,\"create_pr\",\"abcdefghijABCDEFGHIJ01\",\"user:tui\",1796378400000000000,\"e9d30221b1f9830fc4a1f36b0431979aebd7cb30974d3115bb91d3213f97fe99\",\"U_me\",\"me\",{\"push_url\":\"https://github.com/octo/hello.git\",\"owner\":\"octo\",\"name\":\"hello\",\"repo_id\":\"R_1\",\"base\":\"main\",\"base_oid\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"head\":\"feat/x\",\"head_oid\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"title\":\"題\",\"body\":\"本文\",\"draft\":false,\"push_runs\":\"\"}]"

	baseRespondJSON    = `{"owner":"octo","name":"hello","number":1,"pr_node_id":"PR_1","push_url":"https://github.com/octo/hello.git","remote":"origin","branch":"feat/x","head_oid":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","github_oid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","push":true,"push_runs":"runs","reviewers":[{"id":"U_a","login":"alice"},{"id":"U_b","login":"bob"}]}`
	baseRespondDigest  = "50a37885a7fe31548b18733006f914eafd59afbc0e968c078ec929f158537aed"
	baseRespondReqMsg  = "[\"yugao-approval-v2\",\"respond_pr\",\"op_r\",\"apv_1\",\"chg_1\",2,\"request_reviews\",\"\",\"\",\"user:tui\",1796378400000000000,\"50a37885a7fe31548b18733006f914eafd59afbc0e968c078ec929f158537aed\",\"U_me\",\"me\",{\"owner\":\"octo\",\"name\":\"hello\",\"number\":1,\"pr_node_id\":\"PR_1\",\"push_url\":\"https://github.com/octo/hello.git\",\"remote\":\"origin\",\"branch\":\"feat/x\",\"head_oid\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"github_oid\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"push\":true,\"push_runs\":\"runs\",\"reviewers\":[{\"id\":\"U_a\",\"login\":\"alice\"},{\"id\":\"U_b\",\"login\":\"bob\"}]}]"
	baseRespondPushMsg = "[\"yugao-approval-v2\",\"respond_pr\",\"op_p\",\"apv_1\",\"chg_1\",1,\"push_branch\",\"\",\"\",\"user:tui\",1796378400000000000,\"bbce1b87fc66084e824294d074b2beb15a11d9fc71ab3ec406334e00c990ca7f\",\"U_me\",\"me\",{\"owner\":\"octo\",\"name\":\"hello\",\"number\":1,\"pr_node_id\":\"PR_1\",\"push_url\":\"https://github.com/octo/hello.git\",\"remote\":\"origin\",\"branch\":\"feat/x\",\"head_oid\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"github_oid\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"push\":true,\"push_runs\":\"runs\"}]"
)

func withReviewers(a Approval, users []Reviewer, teams []TeamReviewer) Approval {
	a.RequestID, a.Users, a.Teams = "op_3", users, teams
	return a
}

func TestAttackApprovalWithoutReviewersIsTheOldBytes(t *testing.T) {
	ops, err := NewApproval(approval(actor.UserTUI))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 {
		t.Fatalf("%d operations", len(ops))
	}
	if ops[0].Digest != baseDigest || ops[1].Digest != baseDigest {
		t.Errorf("digests = %s, %s", ops[0].Digest, ops[1].Digest)
	}
	if got := string(SignedMessage(ops[0])); got != basePushMsg {
		t.Errorf("push message changed:\n%s", got)
	}
	if got := string(SignedMessage(ops[1])); got != baseCreateMsg {
		t.Errorf("create message changed:\n%s", got)
	}
	// A request id given with no reviewer picked changes nothing either.
	a := approval(actor.UserTUI)
	a.RequestID = "op_3"
	ops, err = NewApproval(a)
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops = %d, %v", len(ops), err)
	}
}

// Picking reviewers does not change the push's and the create's digest and message.
func TestAttackPushAndCreateStayV1WithReviewers(t *testing.T) {
	ops, err := NewApproval(withReviewers(approval(actor.UserTUI), []Reviewer{{ID: "U_a", Login: "alice"}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 3 || ops[2].Kind != KindRequest || ops[2].Seq != 3 {
		t.Fatalf("ops = %+v", ops)
	}
	if ops[0].Digest != baseDigest || ops[1].Digest != baseDigest {
		t.Errorf("the push's and the create's digest changed: %s %s", ops[0].Digest, ops[1].Digest)
	}
	if string(SignedMessage(ops[0])) != basePushMsg || string(SignedMessage(ops[1])) != baseCreateMsg {
		t.Error("the push's or the create's message changed")
	}
	if ops[2].Digest == baseDigest || !strings.HasPrefix(string(SignedMessage(ops[2])), `["yugao-approval-v2","publish_pr","op_3"`) {
		t.Errorf("the request's message = %s", SignedMessage(ops[2]))
	}
}

func TestAttackRespondWithoutTeamsIsTheOldBytes(t *testing.T) {
	p := whole()
	p.Reviewers = []Reviewer{{ID: "U_a", Login: "alice"}, {ID: "U_b", Login: "bob"}}
	b, err := json.Marshal(p)
	if err != nil || string(b) != baseRespondJSON {
		t.Errorf("json = %s, %v", b, err)
	}
	if d := RespondDigest(KindRequest, p, "U_me"); d != baseRespondDigest {
		t.Errorf("digest = %s", d)
	}
	ops, err := NewRespondApproval(respondApproval(RespondOp{Kind: KindRequest, ID: "op_r", Reviewers: p.Reviewers}))
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops = %d, %v", len(ops), err)
	}
	if got := string(SignedMessage(ops[0])); got != baseRespondPushMsg {
		t.Errorf("push message changed:\n%s", got)
	}
	if got := string(SignedMessage(ops[1])); got != baseRespondReqMsg {
		t.Errorf("request message changed:\n%s", got)
	}
	if ops[1].Digest != baseRespondDigest {
		t.Errorf("digest = %s", ops[1].Digest)
	}
	// With a team the digest and the payload differ.
	p.Teams = []TeamReviewer{{ID: "T_1", Slug: "octo/core"}}
	if RespondDigest(KindRequest, p, "U_me") == baseRespondDigest {
		t.Error("the team is not in the digest")
	}
	b, _ = json.Marshal(p)
	if !strings.Contains(string(b), `"teams":[{"id":"T_1","slug":"octo/core"}]`) {
		t.Errorf("json = %s", b)
	}
	// A team alone (no user) is a request too.
	ops, err = NewRespondApproval(respondApproval(RespondOp{Kind: KindRequest, ID: "op_r", Teams: p.Teams}))
	if err != nil || len(ops) != 2 || ops[1].Respond.Teams[0].ID != "T_1" {
		t.Fatalf("teams only: %v %+v", err, ops)
	}
}

// The review request of publish_pr is v2 whether the approval kind is "" or publish_pr.
func TestAttackRequestSignedAsV2WhateverTheKind(t *testing.T) {
	ops, err := NewApproval(withReviewers(approval(actor.UserTUI), []Reviewer{{ID: "U_a", Login: "alice"}}, []TeamReviewer{{ID: "T_1", Slug: "octo/core"}}))
	if err != nil {
		t.Fatal(err)
	}
	o := ops[2]
	a, b := o, o
	a.ApprovalKind, b.ApprovalKind = "", ApprovalPublish
	if string(SignedMessage(a)) != string(SignedMessage(b)) {
		t.Error("the approval kind \"\" and publish_pr sign differently")
	}
	if !strings.Contains(string(SignedMessage(a)), `"publish_pr"`) || !strings.Contains(string(SignedMessage(a)), `"teams"`) {
		t.Errorf("message = %s", SignedMessage(a))
	}
	// Every part of the request is in the message.
	for name, f := range map[string]func(*Op){
		"user id":   func(o *Op) { r := *o.Request; r.Users = []Reviewer{{ID: "U_x", Login: "alice"}}; o.Request = &r },
		"user name": func(o *Op) { r := *o.Request; r.Users = []Reviewer{{ID: "U_a", Login: "mallory"}}; o.Request = &r },
		"team id":   func(o *Op) { r := *o.Request; r.Teams = []TeamReviewer{{ID: "T_x", Slug: "octo/core"}}; o.Request = &r },
		"team":      func(o *Op) { r := *o.Request; r.Teams = nil; o.Request = &r },
		"owner":     func(o *Op) { r := *o.Request; r.Owner = "evil"; o.Request = &r },
		"viewer":    func(o *Op) { o.Viewer.ID = "U_x" },
		"seq":       func(o *Op) { o.Seq = 9 },
	} {
		x := o
		f(&x)
		if string(SignedMessage(x)) == string(SignedMessage(o)) {
			t.Errorf("%s: not in the signed message", name)
		}
	}
	if !KindOf(ApprovalPublish, KindRequest) || !KindOf("", KindRequest) || KindOf(ApprovalMerge, KindRequest) {
		t.Error("KindOf")
	}
}

func req(users []Reviewer, teams []TeamReviewer) RequestPayload {
	return RequestPayload{Owner: "octo", Name: "hello", Users: users, Teams: teams}
}

func TestAttackRequestDigest(t *testing.T) {
	u := []Reviewer{{ID: "U_b", Login: "Bob"}, {ID: "U_a", Login: "alice"}}
	tm := []TeamReviewer{{ID: "T_2", Slug: "octo/zeta"}, {ID: "T_1", Slug: "octo/Core"}}
	mk := func(us []Reviewer, ts []TeamReviewer) string {
		ops, err := NewApproval(withReviewers(approval(actor.UserTUI), us, ts))
		if err != nil {
			t.Fatal(err)
		}
		return ops[2].Digest
	}
	base := mk(u, tm)
	if got := mk([]Reviewer{u[1], u[0]}, []TeamReviewer{tm[1], tm[0]}); got != base {
		t.Error("the order changes the digest")
	}
	lower := mk([]Reviewer{{ID: "U_b", Login: "bob"}, {ID: "U_a", Login: "ALICE"}}, []TeamReviewer{{ID: "T_2", Slug: "OCTO/ZETA"}, {ID: "T_1", Slug: "octo/core"}})
	if lower != base {
		t.Error("the case changes the digest")
	}
	for name, d := range map[string]string{
		"user id":          mk([]Reviewer{{ID: "U_c", Login: "Bob"}, u[1]}, tm),
		"user name":        mk([]Reviewer{{ID: "U_b", Login: "bobby"}, u[1]}, tm),
		"team id":          mk(u, []TeamReviewer{{ID: "T_9", Slug: "octo/zeta"}, tm[1]}),
		"team name":        mk(u, []TeamReviewer{{ID: "T_2", Slug: "octo/other"}, tm[1]}),
		"fewer":            mk(u[:1], tm),
		"a team as a user": mk(append(append([]Reviewer(nil), u...), Reviewer{ID: "T_1", Login: "core"}), tm[:1]),
	} {
		if d == base {
			t.Errorf("%s: the digest does not change", name)
		}
	}
	// The viewer, the repository.
	p := req(u, nil)
	if RequestDigest(p, "U_me") == RequestDigest(p, "U_other") {
		t.Error("the viewer is not in the digest")
	}
	q := p
	q.Name = "other"
	if RequestDigest(p, "U_me") == RequestDigest(q, "U_me") {
		t.Error("the repository is not in the digest")
	}
	q = p
	q.Owner = "OCTO"
	if RequestDigest(p, "U_me") != RequestDigest(q, "U_me") {
		t.Error("the owner's case changes the digest")
	}
	// A user and a team of the same text do not give the same digest.
	if RequestDigest(req([]Reviewer{{ID: "X_1", Login: "a"}}, nil), "v") == RequestDigest(req(nil, []TeamReviewer{{ID: "X_1", Slug: "a"}}), "v") {
		t.Error("user and team collide")
	}
}

func TestAttackCheckReviewers(t *testing.T) {
	many := func(users, teams int) ([]Reviewer, []TeamReviewer) {
		var us []Reviewer
		var ts []TeamReviewer
		for i := 0; i < users; i++ {
			us = append(us, Reviewer{ID: fmt.Sprintf("U_%d", i), Login: fmt.Sprintf("user%d", i)})
		}
		for i := 0; i < teams; i++ {
			ts = append(ts, TeamReviewer{ID: fmt.Sprintf("T_%d", i), Slug: fmt.Sprintf("octo/team%d", i)})
		}
		return us, ts
	}
	if _, _, err := CheckReviewers(nil, nil); err == nil {
		t.Error("0 accepted")
	}
	if us, ts := many(30, 20); true {
		if _, _, err := CheckReviewers(us, ts); err != nil {
			t.Errorf("50 refused: %v", err)
		}
	}
	if us, ts := many(30, 21); true {
		if _, _, err := CheckReviewers(us, ts); err == nil {
			t.Error("51 accepted")
		}
	}
	if us, ts := many(51, 0); true {
		if _, _, err := CheckReviewers(us, ts); err == nil {
			t.Error("51 users accepted")
		}
	}
	long := strings.Repeat("a", 100)
	bad := map[string]struct {
		u []Reviewer
		t []TeamReviewer
	}{
		"empty id":        {u: []Reviewer{{ID: "", Login: "a"}}},
		"id with a space": {u: []Reviewer{{ID: "U 1", Login: "a"}}},
		"id with newline": {u: []Reviewer{{ID: "U_1\n", Login: "a"}}},
		"long id":         {u: []Reviewer{{ID: long + "a", Login: "a"}}},
		"login with at":   {u: []Reviewer{{ID: "U_1", Login: "@a"}}},
		"login dash":      {u: []Reviewer{{ID: "U_1", Login: "-a"}}},
		"login control":   {u: []Reviewer{{ID: "U_1", Login: "a\x1b[31m"}}},
		"login 40":        {u: []Reviewer{{ID: "U_1", Login: strings.Repeat("a", 40)}}},
		"login bot":       {u: []Reviewer{{ID: "U_1", Login: "dependabot[bot]"}}},
		"login empty":     {u: []Reviewer{{ID: "U_1", Login: ""}}},
		"login wide":      {u: []Reviewer{{ID: "U_1", Login: "ａ"}}},
		"team no org":     {t: []TeamReviewer{{ID: "T_1", Slug: "core"}}},
		"team 3 parts":    {t: []TeamReviewer{{ID: "T_1", Slug: "a/b/c"}}},
		"team empty slug": {t: []TeamReviewer{{ID: "T_1", Slug: "octo/"}}},
		"team at":         {t: []TeamReviewer{{ID: "T_1", Slug: "@octo/core"}}},
		"team space":      {t: []TeamReviewer{{ID: "T_1", Slug: "octo/co re"}}},
		"team bad id":     {t: []TeamReviewer{{ID: "T 1", Slug: "octo/core"}}},
		"same id":         {u: []Reviewer{{ID: "U_1", Login: "a"}, {ID: "U_1", Login: "b"}}},
		"same name":       {u: []Reviewer{{ID: "U_1", Login: "a"}, {ID: "U_2", Login: "A"}}},
		"same id across":  {u: []Reviewer{{ID: "X_1", Login: "a"}}, t: []TeamReviewer{{ID: "X_1", Slug: "octo/a"}}},
		"same team name":  {t: []TeamReviewer{{ID: "T_1", Slug: "octo/a"}, {ID: "T_2", Slug: "OCTO/A"}}},
	}
	for name, c := range bad {
		if _, _, err := CheckReviewers(c.u, c.t); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A refused name shows quoted and cut, with no control character.
	_, _, err := CheckReviewers([]Reviewer{{ID: "U_1", Login: "a\x1b[2J\x07" + strings.Repeat("z", 200)}}, nil)
	if err == nil || strings.ContainsAny(err.Error(), "\x1b\x07") || len(err.Error()) > 300 {
		t.Errorf("error = %q", err)
	}
	// The input is not changed.
	in := []Reviewer{{ID: "U_2", Login: "b"}, {ID: "U_1", Login: "a"}}
	us, _, err := CheckReviewers(in, nil)
	if err != nil || us[0].Login != "a" || in[0].Login != "b" {
		t.Errorf("sorted = %+v, input = %+v, %v", us, in, err)
	}
}

func TestAttackNewApprovalRequestID(t *testing.T) {
	us := []Reviewer{{ID: "U_a", Login: "alice"}}
	for name, id := range map[string]string{"none": "", "the push's": "op_1", "the create's": "op_2"} {
		a := approval(actor.UserTUI)
		a.RequestID, a.Users = id, us
		if _, err := NewApproval(a); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	a := approval(actor.UserTUI)
	a.RequestID, a.Users = "op_3", []Reviewer{{ID: "U_a", Login: "bad name"}}
	if _, err := NewApproval(a); err == nil {
		t.Error("a bad reviewer accepted")
	}
	// Only the user.
	a = withReviewers(approval(actor.AgentMCP("x")), us, nil)
	if _, err := NewApproval(a); err == nil {
		t.Error("an agent approved")
	}
	// The sorted payload is what is signed: the same choice in two orders is the same message.
	a1 := withReviewers(approval(actor.UserTUI), []Reviewer{{ID: "U_b", Login: "bob"}, us[0]}, nil)
	a2 := withReviewers(approval(actor.UserTUI), []Reviewer{us[0], {ID: "U_b", Login: "bob"}}, nil)
	o1, _ := NewApproval(a1)
	o2, _ := NewApproval(a2)
	if string(SignedMessage(o1[2])) != string(SignedMessage(o2[2])) {
		t.Error("the order changes the signed message")
	}
}

func TestAttackRespondRequestChecks(t *testing.T) {
	bad := RespondOp{Kind: KindRequest, ID: "op_r", Reviewers: []Reviewer{{ID: "U_a", Login: "a"}, {ID: "U_a", Login: "b"}}}
	if _, err := NewRespondApproval(respondApproval(bad)); err == nil {
		t.Error("a repeated id accepted")
	}
	if _, err := NewRespondApproval(respondApproval(RespondOp{Kind: KindRequest, ID: "op_r"})); err == nil {
		t.Error("an empty request accepted")
	}
	if got := RespondChanges(KindRequest, RespondPayload{}, RespondPayload{Teams: []TeamReviewer{{ID: "T_1", Slug: "o/c"}}}); len(got) == 0 {
		t.Error("a team added is no change")
	}
}

func TestAttackRequestNames(t *testing.T) {
	ops, err := NewApproval(withReviewers(approval(actor.UserTUI), []Reviewer{{ID: "U_a", Login: "Alice"}}, []TeamReviewer{{ID: "T_1", Slug: "octo/Core"}}))
	if err != nil {
		t.Fatal(err)
	}
	got := RequestNames(ops[2])
	if len(got) != 2 || got[0] != "alice" || got[1] != "octo/core" {
		t.Errorf("names = %v", got)
	}
	if RequestNames(ops[1]) != nil {
		t.Error("the create has names")
	}
	r, _ := NewRespondApproval(respondApproval(RespondOp{Kind: KindRequest, ID: "op_r", Reviewers: []Reviewer{{ID: "U_a", Login: "Alice"}}}))
	if got := RequestNames(r[1]); len(got) != 1 || got[0] != "alice" {
		t.Errorf("respond names = %v", got)
	}
}
